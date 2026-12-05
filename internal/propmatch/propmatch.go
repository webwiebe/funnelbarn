// Package propmatch builds the SQL that compares an event property, stored as
// JSON, with a filter value that is always a string.
package propmatch

// Equals returns a condition that holds when the property key in the JSON
// column equals value, and its args. SQLite reads a JSON bool back as 1 or 0,
// so a true bool matches "true" and "1" and a false bool "false" and "0".
// Everything else compares as text. A missing property never matches. column is
// interpolated into the SQL and must be a literal.
func Equals(column, key, value string) (string, []any) {
	path := "'$.' || ?"
	clause := "CASE json_type(" + column + ", " + path + ")" +
		" WHEN 'true' THEN ? IN ('1', 'true')" +
		" WHEN 'false' THEN ? IN ('0', 'false')" +
		" ELSE CAST(json_extract(" + column + ", " + path + ") AS TEXT) = ? END"
	return clause, []any{key, value, value, key, value}
}
