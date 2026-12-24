package pages_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/wiebe-xyz/funnelbarn/internal/features/pages"
)

func TestKey(t *testing.T) {
	for raw, want := range map[string]string{
		"https://example.com":                        "example.com/",
		"https://www.Example.com/":                   "example.com/",
		"https://example.com/pricing/":               "example.com/pricing",
		"https://example.com/pricing?plan=pro#terms": "example.com/pricing",
		"http://example.com:80/a":                    "example.com/a",
		"https://example.com:443/a":                  "example.com/a",
		"http://localhost:5173/a":                    "localhost:5173/a",
		"https://app.example.com/#/users/1?tab=2":    "app.example.com/#/users/1",
		"https://example.com/app/#!/inbox":           "example.com/app/#!/inbox",
		"https://example.com/#/":                     "example.com/#",
		"https://example.com/Docs/A%20b":             "example.com/Docs/A b",
	} {
		got, ok := pages.Key(raw)
		assert.True(t, ok, raw)
		assert.Equal(t, want, got, raw)
	}
}

func TestKeyRejectsWhatIsNotAWebPage(t *testing.T) {
	for _, raw := range []string{"", "/relative", "about:blank", "file:///tmp/x", "app://screen/home", "http://[::1"} {
		_, ok := pages.Key(raw)
		assert.False(t, ok, raw)
	}
}

func TestKeyIsBounded(t *testing.T) {
	got, ok := pages.Key("https://example.com/" + strings.Repeat("é", 2000))
	assert.True(t, ok)
	assert.LessOrEqual(t, len(got), 1000)
	assert.True(t, strings.HasSuffix(got, "é"))
}
