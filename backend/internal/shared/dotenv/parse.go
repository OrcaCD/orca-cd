package dotenv

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/OrcaCD/orca-cd/internal/shared/envrules"
)

func trimExportPrefix(s string) string {
	const prefix = "export"
	if !strings.HasPrefix(s, prefix) || len(s) <= len(prefix) {
		return s
	}
	i := len(prefix)
	for i < len(s) && isRegexpSpace(s[i]) {
		i++
	}
	if i == len(prefix) {
		return s
	}
	return s[i:]
}

func isRegexpSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

// Parse reads the text of a dotenv file. It never fails: lines it does not
// understand are kept as they are.
func Parse(text string) *Doc {
	doc := &Doc{}
	if strings.HasPrefix(text, byteOrderMark) {
		doc.bom = true
		text = text[len(byteOrderMark):]
	}
	doc.crlf = strings.Contains(text, "\r\n")
	if text == "" {
		return doc
	}

	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		doc.finalNL = true
		lines = lines[:len(lines)-1]
	}
	doc.items = make([]item, 0, len(lines))

	joined := false
	for i := 0; i < len(lines); {
		item, consumed, tail := scanItem(lines, i)
		item.joined = joined
		if item.key != "" && !joined {
			doc.attachMarkers(&item)
		}
		doc.items = append(doc.items, item)

		joined = tail != ""
		i += consumed
		if joined {
			i--
			lines[i] = tail
		}
	}
	return doc
}

func (d *Doc) attachMarkers(assignment *item) {
	start := len(d.items)
	for start > 0 && d.items[start-1].markerLine {
		start--
	}
	for _, marker := range d.items[start:] {
		assignment.markers = append(assignment.markers, marker.raw...)
	}
	d.items = d.items[:start]
}

// scanItem returns the item starting at lines[i], the number of lines it uses
// and, if another statement follows the closing quote, the text of it.
func scanItem(lines []string, i int) (item, int, string) {
	line := lines[i]

	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return item{raw: []string{line}}, 1, ""
	}
	if strings.HasPrefix(trimmed, "#") {
		return item{raw: []string{line}, markerLine: strings.TrimSpace(trimmed[1:]) == PublicMarker}, 1, ""
	}

	// Slice instead of ReplaceAllString, which copies the rest of the line for
	// every statement on it.
	statement := trimExportPrefix(strings.TrimLeft(line, " \t"))
	// Compose also accepts "KEY: value" and splits at whichever comes first.
	idx := strings.IndexAny(statement, "=:")
	if idx < 0 {
		return item{raw: []string{line}}, 1, ""
	}
	key := strings.TrimSpace(statement[:idx])
	if !envrules.IsValidKey(key) {
		return item{raw: []string{line}}, 1, ""
	}

	rest := strings.TrimLeftFunc(statement[idx+1:], isValueSpace)
	prefix := line[:len(line)-len(rest)]
	if rest != "" && (rest[0] == '"' || rest[0] == '\'') {
		value, consumed, tail, ok := scanQuotedValue(lines, i, rest)
		if !ok {
			return item{raw: []string{line}}, 1, ""
		}
		quoted := item{
			raw:    slices.Clone(lines[i : i+consumed]),
			key:    key,
			value:  value,
			prefix: prefix,
		}
		if t := strings.TrimSpace(tail); t != "" && t[0] != '#' {
			last := len(quoted.raw) - 1
			quoted.raw[last] = quoted.raw[last][:len(quoted.raw[last])-len(tail)]
			return quoted, consumed, tail
		}
		quoted.suffix = commentSuffix(tail)
		return quoted, consumed, ""
	}

	value, _, _ := strings.Cut(rest, " #")
	value = strings.TrimRightFunc(value, unicode.IsSpace)
	return item{
		raw:    []string{line},
		key:    key,
		value:  value,
		prefix: prefix,
		suffix: commentSuffix(rest[len(value):]),
	}, 1, ""
}

// isValueSpace matches isSpace in the Compose parser, except for "\r", which is
// the line ending of CRLF files here.
func isValueSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\v', '\f', 0x85, 0xA0:
		return true
	}
	return false
}

func commentSuffix(tail string) string {
	tail = strings.TrimRight(tail, "\r")
	if !strings.HasPrefix(strings.TrimSpace(tail), "#") {
		return ""
	}
	if strings.HasPrefix(tail, "#") {
		return " " + tail
	}
	return tail
}

// scanQuotedValue mirrors the Compose parser, including values that continue
// on the following lines. rest starts with the opening quote on
// lines[startLine]. tail is the text after the closing quote.
func scanQuotedValue(lines []string, startLine int, rest string) (value string, consumed int, tail string, ok bool) {
	quote := rest[0]
	first := rest[1:]
	// Single-line values without backslashes can be sliced directly with zero allocations.
	if end := strings.IndexByte(first, quote); end >= 0 && strings.IndexByte(first[:end], '\\') < 0 {
		return first[:end], 1, first[end+1:], true
	}

	chars := make([]byte, 0, len(first))
	escaped := false

	for line := startLine; line < len(lines); line++ {
		segment := lines[line]
		if line == startLine {
			segment = first
		}
		for pos := 0; pos <= len(segment); pos++ {
			// The newline between two lines is part of the value.
			var char byte = '\n'
			if pos < len(segment) {
				char = segment[pos]
			} else if line == len(lines)-1 {
				break
			}

			if char != quote {
				if !escaped && char == '\\' {
					escaped = true
					continue
				}
				if escaped {
					escaped = false
					chars = append(chars, '\\')
				}
				chars = append(chars, char)
				continue
			}
			if escaped {
				escaped = false
				chars = append(chars, char)
				continue
			}

			value = string(chars)
			if quote == '"' {
				value = unescape(value)
			}
			return value, line - startLine + 1, segment[pos+1:], true
		}
	}
	return "", 0, "", false
}

// unescape decodes the escape sequences Compose supports in double-quoted values.
// Keep behavior identical to escapeSeqRegex in
// https://github.com/compose-spec/compose-go/blob/v2.16.1/dotenv/parser.go#L19
func unescape(s string) string {
	if strings.IndexByte(s, '\\') < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		switch s[i+1] {
		case 'a':
			b.WriteByte('\a')
			i++
		case 'b':
			b.WriteByte('\b')
			i++
		case 'f':
			b.WriteByte('\f')
			i++
		case 'n':
			b.WriteByte('\n')
			i++
		case 'r':
			b.WriteByte('\r')
			i++
		case 't':
			b.WriteByte('\t')
			i++
		case 'v':
			b.WriteByte('\v')
			i++
		case '$':
			b.WriteByte('$')
			i++
		case '"':
			b.WriteByte('"')
			i++
		case '\\':
			b.WriteByte('\\')
			i++
		case '0':
			end := i + 2
			for end < len(s) && end < i+5 && s[end] >= '0' && s[end] <= '9' {
				end++
			}
			decoded, _, _, err := strconv.UnquoteChar(`\`+s[i+2:end], '"')
			if err != nil {
				b.WriteByte('\\')
				b.WriteString(s[i+2 : end])
			} else {
				b.WriteRune(decoded)
			}
			i = end - 1
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
