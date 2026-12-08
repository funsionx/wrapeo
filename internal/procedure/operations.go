package procedure

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

type Operation struct {
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Secret string   `json:"secret"`
	Query  []string `json:"query,omitempty"`
	Fields []string `json:"fields"`
}

var operationName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)
var secretName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]{0,63}$`)

func ParseOperations(manifest json.RawMessage) ([]Operation, error) {
	var envelope struct {
		Operations json.RawMessage `json:"operations"`
	}
	if err := jsonv2.Unmarshal(manifest, &envelope); err != nil {
		return nil, err
	}
	if len(envelope.Operations) == 0 {
		return nil, nil
	}
	var operations []Operation
	if err := jsonv2.Unmarshal(envelope.Operations, &operations, jsonv2.RejectUnknownMembers(true)); err != nil || len(operations) < 1 || len(operations) > 16 {
		return nil, fmt.Errorf("operations must contain 1 to 16 HTTP operation declarations")
	}
	seen := make(map[string]bool)
	for _, op := range operations {
		if !operationName.MatchString(op.Name) || seen[op.Name] || !strings.HasPrefix(op.Secret, "$") || !secretName.MatchString(op.Secret[1:]) {
			return nil, fmt.Errorf("each operation must have a distinct name and a reference such as $SOME_TOKEN")
		}
		seen[op.Name] = true
		target, err := url.Parse(op.URL)
		if err != nil || len(op.URL) > 2048 || target.Scheme != "https" || target.User != nil ||
			target.Hostname() == "" || target.Port() != "" || target.Opaque != "" || target.RawQuery != "" ||
			strings.ContainsAny(op.URL, "?#") || strings.Contains(target.EscapedPath(), "$") {
			return nil, fmt.Errorf("operation URL must be a fixed HTTPS endpoint without credentials, port, query, or fragment")
		}
		if _, err := netip.ParseAddr(target.Hostname()); err == nil || !strings.Contains(target.Hostname(), ".") {
			return nil, fmt.Errorf("operation URL must use a DNS host name")
		}
		if !validOperationFields(op.Fields, 1) || !validOperationFields(op.Query, 0) {
			return nil, fmt.Errorf("operation query and output fields must be distinct names, with at least one output field")
		}
	}
	return operations, nil
}

func validOperationFields(names []string, min int) bool {
	if len(names) < min || len(names) > 32 {
		return false
	}
	seen := make(map[string]bool)
	for _, name := range names {
		if !operationName.MatchString(name) || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func RequiredSecrets(operations []Operation) []string {
	seen := make(map[string]bool)
	var names []string
	for _, op := range operations {
		name := strings.TrimPrefix(op.Secret, "$")
		if !seen[name] {
			names = append(names, name)
			seen[name] = true
		}
	}
	return names
}

// SecretBinding changes when a version changes the operations allowed to use a value.
func SecretBinding(operations []Operation, name string) string {
	relevant := make([]Operation, 0, len(operations))
	for _, op := range operations {
		if op.Secret == "$"+name {
			relevant = append(relevant, op)
		}
	}
	slices.SortFunc(relevant, func(a, b Operation) int { return strings.Compare(a.Name, b.Name) })
	data, _ := json.Marshal(relevant)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
