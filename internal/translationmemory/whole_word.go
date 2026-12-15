package translationmemory

// WholeWordPattern is the Postgres regular expression that matches q as a
// word of its own: no letter, digit or underscore right before or after it.
// Lookarounds, not \m and \M, so a query that starts or ends with punctuation
// ("C++", "R&D") still matches. The web client highlights with the same rule.
func WholeWordPattern(q string) string {
	return wholeWord(escapeRegex(q))
}

// wholeWord makes the Postgres pattern p match only as a word of its own,
// by the rule WholeWordPattern describes. p must be a single atom or group.
func wholeWord(p string) string {
	return `(?<![[:alnum:]_])` + p + `(?![[:alnum:]_])`
}
