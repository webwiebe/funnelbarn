// Package pages derives per-page insight from stored events (specs/014).
package pages

import (
	"net/url"
	"strings"
)

// maxKeyLen bounds a page key, so a generated URL cannot bloat the indexes.
const maxKeyLen = 1000

// Key returns the page a URL belongs to: host and path, without "www.", query
// string, fragment or trailing slash. A hash route ("#/..." or "#!/...") is the
// path of a single-page site, so it stays. The host never contains a slash, so
// the path of a key starts at its first one. ok is false for a URL that is not
// a web page.
func Key(raw string) (key string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", false
	}
	path := u.Path
	if route, _, _ := strings.Cut(u.Fragment, "?"); strings.HasPrefix(route, "/") || strings.HasPrefix(route, "!/") {
		path = strings.TrimSuffix(path, "/") + "/#" + route
	}
	path = strings.TrimRight(path, "/")
	if path == "" {
		path = "/"
	}
	key = hostOf(u) + path
	if len(key) > maxKeyLen {
		key = strings.ToValidUTF8(key[:maxKeyLen], "")
	}
	return key, true
}

func hostOf(u *url.URL) string {
	host := strings.ToLower(u.Host)
	if p := u.Port(); (u.Scheme == "http" && p == "80") || (u.Scheme == "https" && p == "443") {
		host = strings.TrimSuffix(host, ":"+p)
	}
	return strings.TrimPrefix(host, "www.")
}
