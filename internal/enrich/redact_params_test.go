package enrich

import (
	"encoding/json"
	"strings"
	"testing"
)

// Every name on the exact list is redacted in an address and in a JSON
// document. The JSON path first looks for cheap byte markers, so a name added
// to the list without a marker would pass through recordings unredacted.
func TestEveryExactParamIsRedactedInAddressesAndJSON(t *testing.T) {
	for name := range exactSensitiveParams {
		for _, address := range []string{
			"https://x.example.com/p?" + name + "=s3cretvalue",
			"https://x.example.com/p?a=1&" + name + "=s3cretvalue",
			"https://x.example.com/p#" + name + "=s3cretvalue",
		} {
			if got := RedactURL(address); strings.Contains(got, "s3cretvalue") {
				t.Errorf("RedactURL(%q) = %q", address, got)
			}
			// json.Marshal writes "&" as \u0026; a browser writes it as is.
			escaped, err := json.Marshal(map[string]string{"href": address})
			if err != nil {
				t.Fatal(err)
			}
			for _, doc := range [][]byte{escaped, []byte(`{"href":"` + address + `"}`)} {
				got, changed, err := RedactURLsInJSON(doc)
				if err != nil || !changed || strings.Contains(string(got), "s3cretvalue") {
					t.Errorf("RedactURLsInJSON(%s) = %s, changed %v, err %v", doc, got, changed, err)
				}
			}
		}
	}
}

// Parameters that only start or end like a listed name keep their value.
func TestLookalikeParamsKeepTheirValue(t *testing.T) {
	for _, address := range []string{
		"/p?tab=2", "/p?sort=asc&target=x", "/p?author=ann", "/p?monkey=1",
		"/p?design=a", "/p?zipcode=1234", "/p#t",
	} {
		if got := RedactURL(address); got != address {
			t.Errorf("RedactURL(%q) = %q, want it unchanged", address, got)
		}
	}
}
