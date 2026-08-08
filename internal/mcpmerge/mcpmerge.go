// Package mcpmerge provides surgical single-key editors for the JSON and TOML
// config files that coding agents use to declare MCP servers. The build brief
// (and equipr principle 5) makes it a hard requirement that a merge never touch
// a key the tool doesn't own: every byte outside the edited JSON value or TOML
// table must survive byte-for-byte. That rules out unmarshal-modify-marshal
// round-trips (which reorder keys and can reformat human-edited files), so the
// JSON editor uses tidwall/sjson text edits and the TOML editor is hand-rolled.
//
// This package is intentionally format-primitive. It does not know which agent
// a file belongs to; the agent package maps each target to a path + root key
// and serializes MCP entries into the shapes this editor consumes.
package mcpmerge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tidwall/sjson"
)

// EscapeJSONPath escapes one key so it is safe as a single sjson path segment.
// sjson treats '.' and ':' specially (dot separates path levels, colon forces
// a numeric object key); MCP server names may legally contain either.
func EscapeJSONPath(key string) string {
	return strings.NewReplacer(
		"\\", "\\\\",
		".", "\\.",
		":", "\\:",
	).Replace(key)
}

// SetJSON sets the raw JSON value at path in raw (a JSON document) and returns
// the merged document. path uses sjson dot-notation; see EscapeJSONPath for
// escaping a literal key. Every byte outside the edited value is preserved.
// An empty or whitespace-only document is treated as "{}".
func SetJSON(raw []byte, path string, value []byte) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	if !json.Valid(value) {
		return nil, fmt.Errorf("mcpmerge: value for %q is not valid JSON: %s", path, value)
	}
	out, err := sjson.SetRawBytes(raw, path, value)
	if err != nil {
		return nil, fmt.Errorf("mcpmerge: set %q: %w", path, err)
	}
	return out, nil
}

// DeleteJSON removes the JSON value at path from raw and returns the resulting
// document. Deleting a path that is not present is a no-op (the document is
// returned unchanged). Every byte outside the removed value is preserved.
func DeleteJSON(raw []byte, path string) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return []byte("{}"), nil
	}
	out, err := sjson.DeleteBytes(raw, path)
	if err != nil {
		return nil, fmt.Errorf("mcpmerge: delete %q: %w", path, err)
	}
	return out, nil
}

// SetTOMLTable sets the table declared by header (e.g. "[mcp_servers.foo]") to
// body, returning the merged TOML document. body is the table's contents
// without a trailing header or newline.
//
// If the header already exists, only the lines belonging to that table are
// replaced (from the header line up to the next "[...]" header or EOF);
// everything outside that range is preserved byte-for-byte. If the header does
// not exist, the table is appended at the end of the document. TOML comments
// outside the touched table are preserved. CRLF line endings in untouched
// lines are preserved.
func SetTOMLTable(raw []byte, header, body string) ([]byte, error) {
	lines := strings.Split(string(raw), "\n")
	headerTrim := strings.TrimSpace(header)

	idx := -1
	for i, ln := range lines {
		if trimEq(ln) == headerTrim {
			idx = i
			break
		}
	}

	block := header + "\n" + body

	if idx == -1 {
		// Header absent: append the table at the end.
		var b strings.Builder
		if nonBlank(lines) {
			b.WriteString(strings.TrimRight(string(raw), "\n"))
			b.WriteString("\n\n")
		}
		b.WriteString(block)
		b.WriteString("\n")
		return []byte(b.String()), nil
	}

	// Header present: find the end boundary (next header line or EOF).
	end := len(lines)
	for i := idx + 1; i < len(lines); i++ {
		if isHeaderLine(trimEq(lines[i])) {
			end = i
			break
		}
	}

	// Preserve any trailing blank lines that separated this table from the
	// next header, so replacing a table body doesn't eat the spacing after it.
	keepStart := end
	for i := end - 1; i > idx && strings.TrimSpace(lines[i]) == ""; i-- {
		keepStart = i
	}

	var b strings.Builder
	b.WriteString(strings.Join(lines[:idx], "\n"))
	if idx > 0 {
		b.WriteString("\n")
	}
	b.WriteString(block)
	b.WriteString("\n")
	b.WriteString(strings.Join(lines[keepStart:], "\n"))
	return []byte(b.String()), nil
}

// trimEq trims surrounding space and a trailing carriage return from a line,
// so CRLF and indented documents compare cleanly.
func trimEq(s string) string {
	return strings.TrimSpace(strings.TrimSuffix(s, "\r"))
}

// isHeaderLine reports whether a trimmed line is a TOML table header, i.e. a
// line that begins and ends with brackets (both "a" = [a] and "b" = [[b]]).
func isHeaderLine(ts string) bool {
	if !strings.HasPrefix(ts, "[") || !strings.HasSuffix(ts, "]") {
		return false
	}
	// A value line never starts a line with "[", so any such line is a header
	// boundary for our purposes.
	return true
}

func nonBlank(lines []string) bool {
	for _, ln := range lines {
		if strings.TrimSpace(ln) != "" {
			return true
		}
	}
	return false
}

// DeleteTOMLTable removes the table declared by header (e.g. "[mcp_servers.foo]")
// from raw, preserving every byte outside that table. If the header is absent the
// document is returned unchanged. Blank lines immediately surrounding the table
// are absorbed so deleting a table does not leave a dangling blank separator; a
// document that becomes entirely blank is returned as an empty (zero-byte) doc.
func DeleteTOMLTable(raw []byte, header string) ([]byte, error) {
	doc := string(raw)
	lines := strings.Split(doc, "\n")
	headerTrim := strings.TrimSpace(header)

	idx := -1
	for i, ln := range lines {
		if trimEq(ln) == headerTrim {
			idx = i
			break
		}
	}
	if idx == -1 {
		return raw, nil // table absent: nothing to delete
	}

	// start: absorb any blank lines immediately preceding the header.
	start := idx
	for start > 0 && strings.TrimSpace(lines[start-1]) == "" {
		start--
	}

	// end: first header line after idx, or EOF.
	end := len(lines)
	for i := idx + 1; i < len(lines); i++ {
		if isHeaderLine(trimEq(lines[i])) {
			end = i
			break
		}
	}
	// absorb blank lines between the table body and the next header (or EOF).
	for end-1 > idx && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}

	remaining := make([]string, 0, len(lines)-(end-start))
	remaining = append(remaining, lines[:start]...)
	remaining = append(remaining, lines[end:]...)
	out := strings.Join(remaining, "\n")

	// Preserve a trailing newline when the original document had one and the
	// removed table sat at the very end.
	if strings.HasSuffix(doc, "\n") && !strings.HasSuffix(out, "\n") && strings.TrimSpace(out) != "" {
		out += "\n"
	}
	if strings.TrimSpace(out) == "" {
		return []byte{}, nil
	}
	return []byte(out), nil
}

// TomlQuote wraps s in a TOML basic (double-quoted) string, escaping the
// characters TOML reserves in that form.
func TomlQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
