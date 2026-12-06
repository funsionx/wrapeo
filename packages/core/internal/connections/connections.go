package connections

import (
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

const maxTokenBytes = 4096

var bearer = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)
var field = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)
var errInvalidInput = errors.New("connection input must be an object with approved scalar query fields")
var errInvalidResponse = errors.New("provider response does not match the approved output")

type Catalog map[string]Operation

type Operation struct {
	Name      string   `json:"name"`
	VersionID string   `json:"version_id"`
	URL       string   `json:"url"`
	TokenFile string   `json:"token_file"`
	Query     []string `json:"query"`
	Output    []string `json:"output"`
}

type Invocation struct {
	operation Operation
	address   string
}

func Load(path string) (Catalog, error) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("could not open WRAPEO_CONNECTIONS_FILE")
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, runlog.MaxValueBytes+1))
	var operations []Operation
	if err != nil || len(data) > runlog.MaxValueBytes ||
		jsonv2.Unmarshal(data, &operations, jsonv2.RejectUnknownMembers(true)) != nil || operations == nil {
		return nil, errors.New("WRAPEO_CONNECTIONS_FILE must contain a JSON array of operations up to 1 MiB")
	}
	catalog := make(Catalog, len(operations))
	for _, entry := range operations {
		id := strings.ToLower(entry.VersionID)
		if _, exists := catalog[id]; exists || !entry.valid() {
			return nil, errors.New("invalid or duplicate operation in WRAPEO_CONNECTIONS_FILE")
		}
		catalog[id] = entry
	}
	return catalog, nil
}

func (o Operation) valid() bool {
	destination, err := url.Parse(o.URL)
	return err == nil && destination.Hostname() != "" && destination.User == nil &&
		!destination.ForceQuery && destination.RawQuery == "" && !strings.Contains(o.URL, "#") &&
		(destination.Scheme == "https" ||
			(destination.Scheme == "http" && net.ParseIP(destination.Hostname()).IsLoopback())) &&
		procedure.ValidSlug(o.Name) && procedure.ValidVersionID(o.VersionID) && filepath.IsAbs(o.TokenFile) &&
		validFields(o.Query) && len(o.Output) > 0 && validFields(o.Output)
}

func validFields(fields []string) bool {
	if len(fields) > 32 {
		return false
	}
	for i, value := range fields {
		if !field.MatchString(value) || slices.Contains(fields[:i], value) {
			return false
		}
	}
	return true
}

func (c Catalog) Lookup(version, name string) (Operation, bool) {
	entry, found := c[strings.ToLower(version)]
	return entry, found && entry.Name == name
}

func (o Operation) Prepare(input json.RawMessage) (Invocation, error) {
	var args map[string]json.RawMessage
	if jsonv2.Unmarshal(input, &args) != nil || args == nil {
		return Invocation{}, errInvalidInput
	}
	values := make(url.Values, len(args))
	for key, raw := range args {
		value, ok := scalar(raw)
		if !ok || !slices.Contains(o.Query, key) || len(value) > 512 {
			return Invocation{}, errInvalidInput
		}
		values.Set(key, value)
	}
	destination, _ := url.Parse(o.URL)
	destination.RawQuery = values.Encode()
	address := destination.String()
	if len(address) > 4096 {
		return Invocation{}, errInvalidInput
	}
	return Invocation{operation: o, address: address}, nil
}

var client = func() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}()

func (i Invocation) Execute(ctx context.Context) (json.RawMessage, error) {
	token, err := readToken(i.operation.TokenFile)
	if err != nil {
		return nil, err
	}
	// Input can supply query fields. Prevent a configured token from appearing in the URL.
	unescaped, err := url.QueryUnescape(i.address)
	if err != nil || strings.Contains(unescaped, token) {
		return nil, errInvalidInput
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, i.address, nil)
	if err != nil {
		return nil, errors.New("could not prepare provider request")
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		return nil, errors.New("provider request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errors.New("provider rejected the request")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, runlog.MaxValueBytes+1))
	var fields map[string]json.RawMessage
	if err != nil || len(body) > runlog.MaxValueBytes || jsonv2.Unmarshal(body, &fields) != nil {
		return nil, errInvalidResponse
	}
	selected := make(map[string]json.RawMessage, len(i.operation.Output))
	for _, key := range i.operation.Output {
		raw := fields[key]
		value, ok := scalar(raw)
		if !ok || strings.Contains(value, token) || strings.Contains(key, token) {
			return nil, errInvalidResponse
		}
		selected[key] = raw
	}
	projected, err := json.Marshal(selected)
	if err != nil {
		return nil, errInvalidResponse
	}
	output, err := procedure.CanonicalRunValue(projected, runlog.MaxValueBytes)
	if err != nil || strings.Contains(string(output), token) {
		return nil, errInvalidResponse
	}
	return output, nil
}

func scalar(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || raw[0] == '[' || raw[0] == '{' || string(raw) == "null" {
		return "", false
	}
	if raw[0] != '"' {
		return string(raw), true
	}
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return "", false
	}
	return value, true
}

func readToken(path string) (string, error) {
	failure := errors.New("connection credential is unavailable")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", failure
	}
	file, err := os.Open(path)
	if err != nil {
		return "", failure
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTokenBytes+1))
	value := strings.TrimSpace(string(data))
	if err != nil || len(data) > maxTokenBytes || !bearer.MatchString(value) {
		return "", failure
	}
	return value, nil
}
