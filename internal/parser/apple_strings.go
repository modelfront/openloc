package parser

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// AppleStrings parses Apple .strings localization files.
// Format: "key" = "value";
type AppleStrings struct{}

func (AppleStrings) Parse(content []byte) ([]Segment, error) {
	lines := strings.Split(string(content), "\n")
	var segments []Segment
	var notes stringsNotes
	for _, line := range lines {
		line = strings.TrimRight(line, "\r")
		if notes.inBlock() {
			notes.line(line)
			continue
		}
		key, val, ok := parseStringsLine(line)
		if !ok {
			notes.line(line)
			continue
		}
		segments = append(segments, Segment{
			Key:      key,
			Text:     val,
			Position: len(segments),
			StringID: key,
			Notes:    notes.take(),
		})
	}
	return segments, nil
}

// appleNoCommentNote is what Xcode writes when the developer gave no comment.
const appleNoCommentNote = "No comment provided by engineer."

// stringsNotes collects the comments written right above a .strings entry:
// `/* … */` blocks, which may span lines, and `//` lines. A blank line or any
// other text in between drops them, so a file header is nobody's note.
type stringsNotes struct {
	pending []string
	block   []string // the lines of an open /* comment
	open    bool
}

func (n *stringsNotes) inBlock() bool { return n.open }

// line reads one line that is not an entry.
func (n *stringsNotes) line(line string) {
	trimmed := strings.TrimSpace(line)
	if n.open {
		n.blockLine(trimmed)
		return
	}
	switch {
	case strings.HasPrefix(trimmed, "/*"):
		n.open = true
		n.blockLine(strings.TrimPrefix(trimmed, "/*"))
	case strings.HasPrefix(trimmed, "//"):
		n.add(strings.TrimPrefix(trimmed, "//"))
	default:
		n.pending = nil
	}
}

// blockLine reads one line of an open /* comment. The comment ends at the
// first */ on the line. Text after it on the same line is no comment, so the
// notes read so far belong to no entry.
func (n *stringsNotes) blockLine(text string) {
	body, rest, closed := strings.Cut(text, "*/")
	n.block = append(n.block, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(body), "*")))
	if !closed {
		return
	}
	n.open = false
	n.add(strings.Join(n.block, "\n"))
	n.block = nil
	if strings.TrimSpace(rest) != "" {
		n.pending = nil
	}
}

func (n *stringsNotes) add(text string) {
	text = strings.TrimSpace(text)
	if text == "" || text == appleNoCommentNote {
		return
	}
	n.pending = append(n.pending, text)
}

// take returns the notes for the entry just read and starts afresh.
func (n *stringsNotes) take() []string {
	out := n.pending
	n.pending = nil
	return out
}

func (AppleStrings) Reconstruct(original []byte, translations map[string]string) ([]byte, error) {
	lines := strings.Split(string(original), "\n")
	for i, rawLine := range lines {
		line := strings.TrimRight(rawLine, "\r")
		key, _, ok := parseStringsLine(line)
		if !ok {
			continue
		}
		if translated, found := translations[key]; found {
			lines[i] = quoteStringsValue(key) + " = " + quoteStringsValue(translated) + ";"
		}
	}
	return []byte(strings.Join(lines, "\n")), nil
}

// quoteStringsValue returns s as a double-quoted .strings literal. Apple's
// parser knows only `\U` plus hex for Unicode escapes and reads Go's %q
// lowercase `\u` escape as plain text, so every rune other than the
// escaped five is written as itself; the file is UTF-8. Newline and CR are
// escaped because Parse reads the file one line at a time.
func quoteStringsValue(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// parseStringsLine tries to parse a "key" = "value"; line.
// Returns key, value, ok.
func parseStringsLine(line string) (string, string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "//") {
		return "", "", false
	}

	// Find the key in quotes.
	key, rest, ok := extractQuoted(trimmed)
	if !ok {
		return "", "", false
	}

	rest = strings.TrimSpace(rest)
	if !strings.HasPrefix(rest, "=") {
		return "", "", false
	}
	rest = strings.TrimSpace(rest[1:])

	val, rest, ok := extractQuoted(rest)
	if !ok {
		return "", "", false
	}

	rest = strings.TrimSpace(rest)
	if !strings.HasPrefix(rest, ";") {
		return "", "", false
	}

	return key, val, true
}

// extractQuoted extracts a double-quoted string from the start of s,
// handling escape sequences. Returns the unescaped content, the remainder, and success.
func extractQuoted(s string) (string, string, bool) {
	if len(s) == 0 || s[0] != '"' {
		return "", s, false
	}
	var b strings.Builder
	i := 1
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case '"':
				b.WriteByte('"')
				i += 2
			case 'n':
				b.WriteByte('\n')
				i += 2
			case 't':
				b.WriteByte('\t')
				i += 2
			case 'r':
				b.WriteByte('\r')
				i += 2
			case '\\':
				b.WriteByte('\\')
				i += 2
			case 'U', 'u':
				// Unicode escape: \UXXXX or \uXXXX (4 hex digits)
				if i+5 < len(s) {
					hex := s[i+2 : i+6]
					r, err := parseHex4(hex)
					if err == nil {
						var buf [4]byte
						n := utf8.EncodeRune(buf[:], r)
						b.Write(buf[:n])
						i += 6
						continue
					}
				}
				b.WriteByte(s[i])
				i++
			default:
				// Any other escaped character stands for itself (Apple reads `\'` as `'`).
				b.WriteByte(s[i+1])
				i += 2
			}
		} else if s[i] == '"' {
			return b.String(), s[i+1:], true
		} else {
			b.WriteByte(s[i])
			i++
		}
	}
	return "", s, false // unterminated quote
}

// parseHex4 parses a 4-digit hex string into a rune.
func parseHex4(s string) (rune, error) {
	if len(s) != 4 {
		return 0, fmt.Errorf("expected 4 hex digits")
	}
	var r rune
	for _, c := range s {
		r <<= 4
		switch {
		case c >= '0' && c <= '9':
			r |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			r |= rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			r |= rune(c-'A') + 10
		default:
			return 0, fmt.Errorf("invalid hex digit: %c", c)
		}
	}
	return r, nil
}
