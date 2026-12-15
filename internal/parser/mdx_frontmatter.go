package parser

import (
	"strings"
)

// mdxFrontMatterKeys are the front matter keys whose values are translated.
var mdxFrontMatterKeys = map[string]bool{"title": true, "description": true}

// frontMatter adds the translated values of the YAML front matter that opens
// the file, and returns the index of the first line after it (0 when there
// is none).
func (s *mdxScan) frontMatter(lines []mdxLineInfo) int {
	if len(lines) == 0 || s.src[lines[0].start:lines[0].end] != "---" {
		return 0
	}
	before := len(s.units)
	for i := 1; i < len(lines); i++ {
		l := lines[i]
		line := s.src[l.start:l.end]
		if line == "---" {
			return i + 1
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 || !mdxFrontMatterKeys[line[:colon]] {
			continue
		}
		start, end := trimRange(s.src, l.start+colon+1, l.end)
		if start == end {
			continue
		}
		switch v := s.src[start:end]; v[0] {
		case '"':
			if len(v) >= 2 && v[len(v)-1] == '"' && !yamlOtherEscape(v[1:len(v)-1]) {
				s.addYAML(start+1, end-1, mdxYAMLDouble, yamlUnquoteDouble(v[1:len(v)-1]))
			}
		case '\'':
			if len(v) >= 2 && v[len(v)-1] == '\'' {
				s.addYAML(start+1, end-1, mdxYAMLSingle, strings.ReplaceAll(v[1:len(v)-1], "''", "'"))
			}
		case '|', '>', '[', '{', '&', '*', '!':
			// A block scalar, a flow collection or a tag: not plain text.
		default:
			if hash := strings.Index(v, " #"); hash >= 0 {
				_, end = trimRange(s.src, start, start+hash)
			}
			s.addYAML(start, end, mdxYAMLPlain, s.src[start:end])
		}
	}
	s.units = s.units[:before] // no closing line: not front matter
	return 0
}

func (s *mdxScan) addYAML(start, end int, kind mdxKind, text string) {
	if !hasWordChar(text) {
		return
	}
	s.units = append(s.units, mdxUnit{rng: TextRange{Start: start, End: end}, text: text, kind: kind})
}

// yamlUnquoteDouble reads the inside of a double-quoted YAML string; only
// the \" and \\ escapes are turned back.
func yamlUnquoteDouble(s string) string {
	return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s)
}

// yamlDoubleQuote is s as a double-quoted YAML string.
func yamlDoubleQuote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// yamlNeedsQuotes reports a plain value YAML would read as something other
// than this string.
func yamlNeedsQuotes(s string) bool {
	if s == "" || strings.Contains(s, ": ") || strings.Contains(s, " #") || strings.HasSuffix(s, ":") {
		return true
	}
	return strings.ContainsRune(`-?:,[]{}#&*!|>'"%@`+"`", rune(s[0]))
}

// yamlOtherEscape reports a YAML escape other than \" and \\ (\n, \t, \u00e9
// …): such a value is left as it is rather than read and written wrongly.
func yamlOtherEscape(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			if i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
				i++
				continue
			}
			return true
		}
	}
	return false
}
