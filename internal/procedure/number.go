package procedure

import (
	"encoding/json"
	"strconv"
	"strings"
)

// JCS preserves the structure of each object and array. Compare numbers at the
// same position to detect changes to exact decimal values.
func changedNumber(original, canonical any) json.Number {
	switch value := original.(type) {
	case json.Number:
		other := canonical.(json.Number)
		if value != other {
			before, beforeOK := decimalValue(value)
			after, afterOK := decimalValue(other)
			if !beforeOK || !afterOK || before != after {
				return value
			}
		}
	case map[string]any:
		other := canonical.(map[string]any)
		for key, item := range value {
			if changed := changedNumber(item, other[key]); changed != "" {
				return changed
			}
		}
	case []any:
		other := canonical.([]any)
		for index, item := range value {
			if changed := changedNumber(item, other[index]); changed != "" {
				return changed
			}
		}
	}
	return ""
}

type decimal struct {
	digits   string
	exponent int64
	negative bool
}

// A nonzero decimal is an integer coefficient without leading or trailing
// zeros multiplied by a power of ten. Normalization never expands the exponent.
func decimalValue(number json.Number) (decimal, bool) {
	text := number.String()
	mantissa, exponent, hasExponent := strings.Cut(strings.ToLower(text), "e")
	negative := strings.HasPrefix(mantissa, "-")
	whole, fraction, _ := strings.Cut(strings.TrimPrefix(mantissa, "-"), ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return decimal{}, true
	}

	var power int64
	if hasExponent {
		var err error
		// An exponent beyond int32 cannot be offset by a manifest's digits.
		power, err = strconv.ParseInt(exponent, 10, 32)
		if err != nil {
			return decimal{}, false
		}
	}
	significant := strings.TrimRight(digits, "0")
	power += int64(len(digits) - len(significant) - len(fraction))
	return decimal{digits: significant, exponent: power, negative: negative}, true
}
