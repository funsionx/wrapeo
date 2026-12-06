package procedure

import "testing"

func TestCredentialOperationIsBoundToOneSafeEndpoint(t *testing.T) {
	for _, url := range []string{"http://api.example.com/data", "https://user@api.example.com/data", "https://api.example.com/data?credential=literal", "https://127.0.0.1/data"} {
		p := Package{Manifest: []byte(`{"format_version":1,"slug":"test","description":"Example","runtime":"node26-esm","input_schema":true,"output_schema":true,"operations":[{"name":"account","url":"` + url + `","secret":"$ACCOUNT_TOKEN","fields":["count"]}]}`), Source: "export const run = () => true;"}
		if _, _, err := p.Validate(); err == nil {
			t.Errorf("accepted %q", url)
		}
	}
}
