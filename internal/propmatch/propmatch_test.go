package propmatch

import (
	"strings"
	"testing"
)

// The behaviour against SQLite is covered by the repository and A/B test stores.
func TestEqualsBindsOneArgPerPlaceholder(t *testing.T) {
	clause, args := Equals("e.properties", "pro", "true")
	if got := strings.Count(clause, "?"); got != len(args) {
		t.Fatalf("%d placeholders, %d args", got, len(args))
	}
}
