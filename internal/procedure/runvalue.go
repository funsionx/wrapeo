package procedure

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gowebpki/jcs"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// CanonicalRunValue keeps a single exact JSON value usable in both Node and
// PostgreSQL. Canonical form also keeps SQL's expanded numbers off the wire.
func CanonicalRunValue(value json.RawMessage, limit int) (json.RawMessage, error) {
	if len(value) > limit {
		return nil, fmt.Errorf("JSON value exceeds %d bytes", limit)
	}
	if !utf8.Valid(value) || !json.Valid(value) {
		return nil, fmt.Errorf("expected one valid UTF-8 JSON value")
	}
	canonical, err := jcs.Transform(value)
	if err != nil {
		return nil, fmt.Errorf("JSON value cannot be stored in canonical form")
	}
	if len(canonical) > limit {
		return nil, fmt.Errorf("canonical JSON value exceeds %d bytes", limit)
	}
	normalized, err := jsonschema.UnmarshalJSON(bytes.NewReader(canonical))
	if err != nil {
		return nil, err
	}
	if containsNUL(normalized) {
		return nil, fmt.Errorf("JSON value contains a NUL character")
	}
	if !bytes.Equal(value, canonical) {
		original, err := jsonschema.UnmarshalJSON(bytes.NewReader(value))
		if err != nil {
			return nil, err
		}
		if changedNumber(original, normalized) != "" {
			return nil, fmt.Errorf("a JSON number changes value during canonicalization")
		}
	}
	return canonical, nil
}

func ValidateRunValue(manifest json.RawMessage, field string, canonical json.RawMessage) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(manifest, &fields); err != nil {
		return err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(fields[field]))
	if err != nil {
		return err
	}
	schema, err := compileSchema(doc)
	if err != nil {
		return err
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(canonical))
	if err != nil {
		return err
	}
	if err := schema.Validate(instance); err != nil {
		return fmt.Errorf("value does not satisfy %s", field)
	}
	return nil
}

func containsNUL(value any) bool {
	switch value := value.(type) {
	case string:
		return strings.ContainsRune(value, 0)
	case []any:
		for _, item := range value {
			if containsNUL(item) {
				return true
			}
		}
	case map[string]any:
		for key, item := range value {
			if strings.ContainsRune(key, 0) || containsNUL(item) {
				return true
			}
		}
	}
	return false
}
