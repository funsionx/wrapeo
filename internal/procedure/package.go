package procedure

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gowebpki/jcs"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const (
	ManifestFile     = "wrapeo.json"
	SourceFile       = "main.mjs"
	MaxBodyBytes     = 8 << 20
	MaxSourceBytes   = 1 << 20
	maxManifestBytes = 1 << 20
	RuntimeNode      = "node26-esm"
	RuntimeCoreHTTP  = "core-http-v1"
)

var (
	slugPattern      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	envPattern       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	versionIDPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

type Package struct {
	Manifest json.RawMessage `json:"manifest"`
	Source   string          `json:"source"`
}

type Execution struct {
	Runtime     string   `json:"runtime"`
	Connection  string   `json:"connection"`
	RequiredEnv []string `json:"required_env"`
}

func ParseExecution(manifest json.RawMessage) (Execution, error) {
	var settings struct {
		Runtime     string          `json:"runtime"`
		Connection  json.RawMessage `json:"connection"`
		RequiredEnv []string        `json:"required_env"`
	}
	if err := jsonv2.Unmarshal(manifest, &settings); err != nil {
		return Execution{}, err
	}
	execution := Execution{Runtime: settings.Runtime, RequiredEnv: settings.RequiredEnv}
	if settings.Runtime == RuntimeCoreHTTP {
		if err := json.Unmarshal(settings.Connection, &execution.Connection); err != nil {
			return Execution{}, err
		}
	}
	return execution, nil
}

type Publication struct {
	Package
	ParentVersionID *string `json:"parent_version_id,omitempty"`
}

type Activation struct {
	VersionID         string `json:"version_id"`
	ExpectedVersionID string `json:"expected_version_id"`
}

type Version struct {
	VersionID     string `json:"version_id"`
	ContentDigest string `json:"content_digest"`
}

type Export struct {
	Version
	Package
}

func (e Export) Validate(slug string) error {
	if !ValidVersionID(e.VersionID) {
		return fmt.Errorf("version_id must be a UUID")
	}
	manifestSlug, digest, err := e.Package.validate(false)
	if err != nil {
		return err
	}
	if manifestSlug != slug {
		return fmt.Errorf("manifest slug must match the requested slug")
	}
	if digest != e.ContentDigest {
		return fmt.Errorf("content_digest does not match the package")
	}
	return nil
}

func ValidSlug(slug string) bool {
	return len(slug) <= 63 && slugPattern.MatchString(slug)
}

func ValidVersionID(id string) bool {
	return versionIDPattern.MatchString(id)
}

// Validate returns the manifest slug and the digest of the portable package.
func (p Package) Validate() (slug, digest string, err error) {
	return p.validate(true)
}

func (p Package) validate(publishing bool) (slug, digest string, err error) {
	manifest, err := canonicalizeManifest(p.Manifest)
	if err != nil {
		return "", "", err
	}
	if manifest.changedNumber != "" {
		return "", "", fmt.Errorf("%s number %.64s changes value during RFC 8785 canonicalization", ManifestFile, manifest.changedNumber)
	}
	if p.Source == "" || len(p.Source) > MaxSourceBytes || !utf8.ValidString(p.Source) || strings.ContainsRune(p.Source, 0) {
		return "", "", fmt.Errorf("%s must be nonempty UTF-8 text of at most 1 MiB without NUL", SourceFile)
	}

	fields := manifest.fields
	slug, _ = fields["slug"].(string)
	if !ValidSlug(slug) {
		return "", "", fmt.Errorf("slug must be 1–63 lowercase letters or digits separated by single hyphens")
	}
	description, _ := fields["description"].(string)
	if strings.TrimSpace(description) == "" {
		return "", "", fmt.Errorf("description must be a nonempty string")
	}
	formatVersion, _ := fields["format_version"].(json.Number)
	if version, err := formatVersion.Float64(); err != nil || version != 1 {
		return "", "", fmt.Errorf("format_version must be 1")
	}
	switch fields["runtime"] {
	case RuntimeNode:
	case RuntimeCoreHTTP:
		name, _ := fields["connection"].(string)
		if !ValidSlug(name) {
			return "", "", fmt.Errorf("core-http-v1 requires a connection name")
		}
	default:
		return "", "", fmt.Errorf("runtime must be node26-esm or core-http-v1")
	}
	if env, exists := fields["required_env"]; exists {
		if fields["runtime"] == RuntimeCoreHTTP {
			return "", "", fmt.Errorf("core-http-v1 does not accept required_env")
		}
		if err := validateEnv(env, publishing); err != nil {
			return "", "", err
		}
	}
	if publishing {
		operations, err := ParseOperations(p.Manifest)
		if err != nil {
			return "", "", err
		}
		if len(operations) != 0 && (fields["runtime"] != RuntimeNode || fields["required_env"] != nil) {
			return "", "", fmt.Errorf("operations require node26-esm without required_env")
		}
	}
	for _, name := range []string{"input_schema", "output_schema"} {
		if err := validateSchema(fields[name]); err != nil {
			return "", "", fmt.Errorf("%s: %w", name, err)
		}
	}

	hash := sha256.New()
	for _, part := range [][]byte{manifest.canonical, []byte(p.Source)} {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(part)))
		hash.Write(length[:])
		hash.Write(part)
	}
	return slug, hex.EncodeToString(hash.Sum(nil)), nil
}

// ManifestForExport keeps JSONB's number expansion off the wire. Older
// manifests that would lose precision keep their original stored values.
func ManifestForExport(stored json.RawMessage) (json.RawMessage, error) {
	manifest, err := canonicalizeManifest(stored)
	if err != nil {
		return nil, err
	}
	if manifest.changedNumber != "" {
		return stored, nil
	}
	return manifest.canonical, nil
}

type canonicalManifest struct {
	canonical     json.RawMessage
	fields        map[string]any
	changedNumber json.Number
}

func canonicalizeManifest(manifest json.RawMessage) (canonicalManifest, error) {
	if !json.Valid(manifest) {
		return canonicalManifest{}, fmt.Errorf("%s must be valid JSON", ManifestFile)
	}
	canonical, err := jcs.Transform(manifest)
	if err != nil {
		return canonicalManifest{}, fmt.Errorf("canonicalize %s: %w", ManifestFile, err)
	}
	if len(canonical) > maxManifestBytes {
		return canonicalManifest{}, fmt.Errorf("%s exceeds 1 MiB after canonicalization", ManifestFile)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(manifest))
	if err != nil {
		return canonicalManifest{}, err
	}
	fields, ok := doc.(map[string]any)
	if !ok {
		return canonicalManifest{}, fmt.Errorf("%s must be a JSON object", ManifestFile)
	}
	normalized, err := jsonschema.UnmarshalJSON(bytes.NewReader(canonical))
	if err != nil {
		return canonicalManifest{}, err
	}
	return canonicalManifest{canonical: canonical, fields: fields, changedNumber: changedNumber(fields, normalized)}, nil
}

func validateEnv(value any, publishing bool) error {
	items, ok := value.([]any)
	if !ok {
		return fmt.Errorf("required_env must be an array of environment variable names")
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		name, _ := item.(string)
		if !envPattern.MatchString(name) || seen[name] {
			return fmt.Errorf("required_env must contain unique environment variable names")
		}
		if reservedRunEnv(name, publishing) {
			return fmt.Errorf("required_env includes a reserved variable %s", name)
		}
		seen[name] = true
	}
	return nil
}

func ReservedRunEnv(name string) bool {
	return reservedRunEnv(name, true)
}

func reservedRunEnv(name string, strict bool) bool {
	if strict {
		name = strings.ToUpper(name)
		if strings.HasPrefix(name, "OTEL_EXPORTER_OTLP_") || strings.HasPrefix(name, "WRAPEO_ANALYTICS_") {
			return true
		}
	}
	switch name {
	case "WRAPEO_TOKEN", "WRAPEO_DATABASE_URL", "WRAPEO_POSTGRES_PASSWORD":
		return true
	case "WRAPEO_CANDIDATE_TOKEN", "WRAPEO_AGENT_ADMIN_TOKEN", "WRAPEO_EMBEDDING_API_KEY", "WRAPEO_CONNECTIONS_FILE", "WRAPEO_RUNNER_TOKEN", "WRAPEO_RUNNER_TOKEN_FILE", "WRAPEO_SECRET_KEY_FILE", "PGPASSWORD", "POSTGRES_PASSWORD":
		// Legacy exports remain readable. The current publish and run paths
		// both reject the full list.
		return strict
	default:
		return false
	}
}

func validateSchema(doc any) error {
	_, err := compileSchema(doc)
	return err
}

func compileSchema(doc any) (*jsonschema.Schema, error) {
	switch doc.(type) {
	case map[string]any, bool:
	default:
		return nil, fmt.Errorf("must be a JSON Schema object or boolean")
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(packageSchemasOnly{})
	const resource = "https://wrapeo.invalid/schema"
	if err := compiler.AddResource(resource, doc); err != nil {
		return nil, err
	}
	return compiler.Compile(resource)
}

type packageSchemasOnly struct{}

func (packageSchemasOnly) Load(string) (any, error) {
	return nil, fmt.Errorf("schema references must resolve within the package schema")
}
