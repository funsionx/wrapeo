package runner

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"wrapeo/internal/procedure"
	"wrapeo/internal/runlog"
)

func TestExecuteJSONOutput(t *testing.T) {
	version, err := exec.Command("node", "--version").Output()
	if err != nil || !strings.HasPrefix(string(version), "v26.") {
		t.Skip("Node.js 26 is needed for the execution test")
	}
	for _, tc := range []struct {
		name, expression, output string
	}{
		{name: "NaN", expression: "NaN"},
		{name: "nested infinities", expression: "({value: [Infinity, -Infinity]})"},
		{name: "undefined", expression: "undefined"},
		{name: "undefined field", expression: "({value: undefined})"},
		{name: "sparse array", expression: "[1, , 3]"},
		{name: "boxed infinity", expression: "new Number(Infinity)"},
		{name: "function field", expression: "({value() {}})"},
		{name: "symbol element", expression: "[Symbol()]"},
		{name: "map entries", expression: "new Map([['value', 5]])"},
		{name: "invalid JSON projection", expression: "({toJSON() { return [undefined] }})"},
		{name: "null", expression: "null", output: "null"},
		{name: "valid JSON", expression: "({value: [null, 1, 'ok', false]})", output: `{"value":[null,1,"ok",false]}`},
		{name: "date projection", expression: "new Date(0)", output: `"1970-01-01T00:00:00.000Z"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pkg := procedure.Package{
				Manifest: json.RawMessage(`{"output_schema":true}`),
				Source:   "export function run() { return " + tc.expression + " }",
			}
			result := Execute(t.Context(), pkg, json.RawMessage("null"), nil)
			if tc.output != "" {
				if result.Status != runlog.Succeeded || string(result.Output) != tc.output {
					t.Fatalf("result = %+v, want output %s", result, tc.output)
				}
			} else if result.Status != runlog.Failed || result.Error == nil || result.Error.Code != "invalid_output" || len(result.Output) != 0 {
				t.Fatalf("result = %+v, want failed invalid_output without output", result)
			}
		})
	}
}
