package parser

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func regexParser(t *testing.T, patterns ...string) Parser {
	t.Helper()
	rules := make([]RegexRule, len(patterns))
	for i, p := range patterns {
		rules[i] = RegexRule{Pattern: p}
	}
	p, err := GetParserWith("regex", ParseOptions{Regex: &RegexOptions{Rules: rules}})
	if err != nil {
		t.Fatalf("GetParserWith: %v", err)
	}
	return p
}

func TestRegexText_SourceKeyAndTextOutsideMatches(t *testing.T) {
	content := "# header, not text\r\ngreeting=Hello there\r\nfarewell = Goodbye \r\n\r\nempty=\r\n"
	p := regexParser(t, `^(?P<key>\w+)\s*=(?P<source>.*)$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(texts(segs), "|"); got != "Hello there|Goodbye" {
		t.Fatalf("texts = %q", got)
	}
	if segs[0].StringID != "greeting" || segs[1].StringID != "farewell" {
		t.Fatalf("string ids = %q, %q", segs[0].StringID, segs[1].StringID)
	}

	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Hallo", segs[1].Key: "Tschüss"})
	if err != nil {
		t.Fatal(err)
	}
	// Only the trimmed source text changes: the spaces, \r and the line
	// outside every match stay byte for byte.
	want := "# header, not text\r\ngreeting=Hallo\r\nfarewell = Tschüss \r\n\r\nempty=\r\n"
	if string(out) != want {
		t.Fatalf("export =\n%q\nwant\n%q", out, want)
	}
}

// A match with a target stays one segment, however many sentences it has,
// and its translation goes into the target group.
func TestRegexText_TargetKeepsTheMatchWhole(t *testing.T) {
	content := "a|One sentence. Another sentence.|Ein Satz.\n"
	p := regexParser(t, `^\w+\|(?P<source>[^|]+)\|(?P<target>.*)$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Text != "One sentence. Another sentence." {
		t.Fatalf("texts = %q, want the match whole", texts(segs))
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Ein Satz. Noch ein Satz."})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "a|One sentence. Another sentence.|Ein Satz. Noch ein Satz.\n" {
		t.Fatalf("export = %q", out)
	}
}

func TestRegexText_TargetGroupIsImportedAndWrittenTo(t *testing.T) {
	content := `"a";"Save";"Speichern"` + "\n" + `"b";"Open";""` + "\n"
	p := regexParser(t, `^"(?P<key>[^"]*)";"(?P<source>[^"]*)";"(?P<target>[^"]*)"$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 || segs[0].Target != "Speichern" || segs[1].Target != "" {
		t.Fatalf("segments = %+v", segs)
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Sichern", segs[1].Key: "Öffnen"})
	if err != nil {
		t.Fatal(err)
	}
	want := `"a";"Save";"Sichern"` + "\n" + `"b";"Open";"Öffnen"` + "\n"
	if string(out) != want {
		t.Fatalf("export = %q, want %q", out, want)
	}
}

func TestRegexText_UntranslatedSegmentsStayAsTheyAre(t *testing.T) {
	content := "a=One\nb=Two\n"
	p := regexParser(t, `^\w+=(?P<source>.+)$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[1].Key: "Zwei"})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "a=One\nb=Zwei\n" {
		t.Fatalf("export = %q", out)
	}
}

func TestRegexText_MultiLineMatch(t *testing.T) {
	content := "<<<\nFirst line\nsecond line\n>>>\nnoise\n<<<\nOther\n>>>\n"
	p := regexParser(t, `(?s)<<<\n(?P<source>.*?)\n>>>`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(texts(segs), "|"); got != "First line\nsecond line|Other" {
		t.Fatalf("texts = %q", got)
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Erste Zeile\nzweite Zeile", segs[1].Key: "Andere"})
	if err != nil {
		t.Fatal(err)
	}
	want := "<<<\nErste Zeile\nzweite Zeile\n>>>\nnoise\n<<<\nAndere\n>>>\n"
	if string(out) != want {
		t.Fatalf("export = %q, want %q", out, want)
	}
}

func TestRegexText_FirstMatchWinsAcrossRules(t *testing.T) {
	// Both rules match the second line; the one that starts first wins, and
	// at the same start the rule listed first.
	content := "title: Welcome\nlabel: OK\n"
	p := regexParser(t, `^label: (?P<source>.+)$`, `^\w+: (?P<source>.+)$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(texts(segs), "|"); got != "Welcome|OK" {
		t.Fatalf("texts = %q", got)
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Willkommen", segs[1].Key: "Gut"})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "title: Willkommen\nlabel: Gut\n" {
		t.Fatalf("export = %q", out)
	}
}

func TestRegexText_ByteOrderMark(t *testing.T) {
	content := "\uFEFFk1|Hello|greets the user\n"
	p := regexParser(t, `^(?P<key>\w+)\|(?P<source>[^|]+)\|.*$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].StringID != "k1" || segs[0].Text != "Hello" {
		t.Fatalf("segments = %+v", segs)
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Hallo"})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "\uFEFFk1|Hallo|greets the user\n" {
		t.Fatalf("export = %q", out)
	}
}

func TestRegexText_TagPatternsProtectCode(t *testing.T) {
	content := "msg=Hello {name}, welcome\n"
	p, err := GetParserWith("regex", ParseOptions{
		Regex:       &RegexOptions{Rules: []RegexRule{{Pattern: `^\w+=(?P<source>.+)$`}}},
		TagPatterns: []TagPattern{{Pattern: `\{\w+\}`}},
	})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || !strings.Contains(segs[0].RichText, `original_markup="{name}"`) {
		t.Fatalf("segments = %+v", segs)
	}
}

func TestRegexText_SentencesSplitWithoutTarget(t *testing.T) {
	content := "a=One sentence. Another sentence.\n"
	p := regexParser(t, `^\w+=(?P<source>.+)$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("texts = %q", texts(segs))
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Ein Satz.", segs[1].Key: "Noch ein Satz."})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "a=Ein Satz. Noch ein Satz.\n" {
		t.Fatalf("export = %q", out)
	}
}

// A target group that takes no part in a match leaves the translation no
// place, so the upload refuses the file before anyone translates it.
func TestRegexText_TargetGroupThatDidNotMatchRefusesImport(t *testing.T) {
	content := "b=Two|Zwei\na=One\n"
	p := regexParser(t, `^\w+=(?P<source>[^|\n]+)(?:\|(?P<target>.*))?$`)
	_, err := p.Parse([]byte(content))
	msg, ok := ImportMessage(err)
	if !ok || !strings.Contains(msg, "line 2") || !strings.Contains(msg, "target") {
		t.Fatalf("err = %v, msg = %q; want an import message naming line 2 and the target group", err, msg)
	}
}

// Windows line ends: $ matches before \r\n, so a group cannot take the \r,
// and a translation of an empty target goes before it.
func TestRegexText_WindowsLineEnds(t *testing.T) {
	content := "a\tSave\t\r\nb\tOpen\tOuvrir\r\n\"q\"=\"Quit\"\r\n"
	p := regexParser(t, `^(?P<key>\w+)\t(?P<source>[^\t\n]*)\t(?P<target>[^\t\n]*)$`, `^"\w+"="(?P<source>[^"\n]*)"$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(texts(segs), "|"); got != "Save|Open|Quit" {
		t.Fatalf("texts = %q", got)
	}
	if segs[1].Target != "Ouvrir" {
		t.Fatalf("target = %q", segs[1].Target)
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Sichern", segs[1].Key: "Öffnen", segs[2].Key: "Beenden"})
	if err != nil {
		t.Fatal(err)
	}
	want := "a\tSave\tSichern\r\nb\tOpen\tÖffnen\r\n\"q\"=\"Beenden\"\r\n"
	if string(out) != want {
		t.Fatalf("export = %q, want %q", out, want)
	}
}

func TestRegexText_ImportErrors(t *testing.T) {
	p := regexParser(t, `^x=(?P<source>.+)$`)
	_, err := p.Parse([]byte("nothing here\n"))
	if msg, ok := ImportMessage(err); !ok || !strings.Contains(msg, "no text") {
		t.Fatalf("no match: err = %v, msg = %q", err, msg)
	}
	_, err = p.Parse([]byte{'x', '=', 0xff, 0xfe, '\n'})
	if msg, ok := ImportMessage(err); !ok || !strings.Contains(msg, "UTF-8") {
		t.Fatalf("not UTF-8: err = %v, msg = %q", err, msg)
	}
	none, err := GetParserWith("regex", ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := none.Parse([]byte("x=1")); err == nil {
		t.Fatal("a regex file without rules parsed")
	}
}

// A match with an empty target splits into sentences like any source, and
// the export joins their translations into the target group.
func TestRegexText_EmptyTargetSplitsAndJoinsIntoTarget(t *testing.T) {
	content := "a|One sentence. Another sentence.|\n"
	p := regexParser(t, `^\w+\|(?P<source>[^|]+)\|(?P<target>.*)$`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 {
		t.Fatalf("texts = %q, want two sentences", texts(segs))
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Ein Satz.", segs[1].Key: "Noch ein Satz."})
	if err != nil {
		t.Fatal(err)
	}
	if want := "a|One sentence. Another sentence.|Ein Satz. Noch ein Satz.\n"; string(out) != want {
		t.Fatalf("export = %q, want %q", out, want)
	}
}

// A multi-line string of a Windows file is read with \n line breaks and
// exported with the file's \r\n.
func TestRegexText_WindowsMultiLine(t *testing.T) {
	content := "<<<\r\nFirst line\r\nsecond line\r\n>>>\r\n"
	p := regexParser(t, `(?s)<<<\n(?P<source>.*?)\n>>>`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Text != "First line\nsecond line" {
		t.Fatalf("texts = %q", texts(segs))
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Erste Zeile\nzweite Zeile"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "<<<\r\nErste Zeile\r\nzweite Zeile\r\n>>>\r\n"; string(out) != want {
		t.Fatalf("export = %q, want %q", out, want)
	}
}

// The same for a translation written into an empty target group: it takes
// the file's line ends, not the target's (which has none).
func TestRegexText_WindowsMultiLineIntoTarget(t *testing.T) {
	content := "<<<\r\nFirst line\r\nsecond line\r\n===\r\n>>>\r\n"
	p := regexParser(t, `(?s)<<<\n(?P<source>.*?)\n===\n(?P<target>.*?)>>>`)
	segs, err := p.Parse([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Text != "First line\nsecond line" {
		t.Fatalf("texts = %q", texts(segs))
	}
	out, err := p.Reconstruct([]byte(content), map[string]string{segs[0].Key: "Erste Zeile\nzweite Zeile"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "<<<\r\nFirst line\r\nsecond line\r\n===\r\nErste Zeile\r\nzweite Zeile>>>\r\n"; string(out) != want {
		t.Fatalf("export = %q, want %q", out, want)
	}
}

// A file the rules would take too long to read is refused with a message.
func TestRegexText_CostBudget(t *testing.T) {
	saved := regexCostBudget
	t.Cleanup(func() { regexCostBudget = saved })
	p := regexParser(t, `^\w+=(?P<source>.+)$`)
	content := []byte(strings.Repeat("a=One\n", 100))
	if _, err := p.Parse(content); err != nil {
		t.Fatal(err)
	}
	regexCostBudget = int64(len(content)) // below bytes × instructions
	_, err := p.Parse(content)
	if msg, ok := ImportMessage(err); !ok || !strings.Contains(msg, "too long") {
		t.Fatalf("err = %v, msg = %q", err, msg)
	}
}

// A rule whose every match reads to the end of the file costs the square of
// its length; the work it reads is counted, so it is refused, not run.
func TestRegexText_QuadraticRuleIsRefused(t *testing.T) {
	saved := regexCostBudget
	t.Cleanup(func() { regexCostBudget = saved })
	content := []byte(strings.Repeat("a", 2000))
	linear := regexParser(t, `(?P<source>a+)`)
	quadratic := regexParser(t, `(?s)a.*z|(?P<source>a)`)
	regexCostBudget = 200 * int64(len(content)) // far over a linear read
	if _, err := linear.Parse(content); err != nil {
		t.Fatalf("linear rule: %v", err)
	}
	_, err := quadratic.Parse(content)
	if msg, ok := ImportMessage(err); !ok || !strings.Contains(msg, "too long") {
		t.Fatalf("err = %v, msg = %q; want the rules refused as too costly", err, msg)
	}
}

// The counted matching finds what regexp's FindAll finds, ^, $ and \b
// included after each match.
func mustAfter(t *testing.T, pattern string) *regexp.Regexp {
	t.Helper()
	re, err := regexAfter(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return re
}

func TestRegexText_MatchesAgreeWithFindAll(t *testing.T) {
	text := "key = One\nkey2 = Two wörds\n\n  é=Ünï\n日本 x\nlast line without end"
	for _, pattern := range []string{
		`^(?P<key>\w+)\s*=\s*(?P<source>.*)$`,
		`\b(?P<source>\w+)\b`,
		`(?P<source>o)`,
		`(?s)(?P<source>w.*?e)`,
		`^(?P<source>.)`,
		`(?P<source>\w*)\b`,
		`(?P<source>[^\x00-\x7f]*)`,
		`(?P<source>\pL)`,
	} {
		want := regexp.MustCompile("(?m)"+pattern).FindAllStringSubmatchIndex(text, -1)
		// Built as Parse builds it, without the checks a saved rule passes.
		rule := &regexRule{re: regexp.MustCompile("(?m)" + pattern), after: mustAfter(t, pattern), weight: 1}
		var got [][]int
		var cost int64
		err := findAllCounted(rule, text, &cost, 1<<40, func(loc []int) { got = append(got, loc) })
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", pattern, got, want)
		}
	}
}

// A rule ending in \Q (quote to the end) reads like any other.
func TestRegexText_QuoteToTheEnd(t *testing.T) {
	p := regexParser(t, `(?P<source>\w+)\Q.`)
	segs, err := p.Parse([]byte("x Hello. World."))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(texts(segs), "|"); got != "Hello|World" {
		t.Fatalf("texts = %q", got)
	}
}

func TestValidateRegexRule(t *testing.T) {
	for _, tc := range []struct {
		pattern, wantErr string
	}{
		{`^(?P<key>\w+)=(?P<source>.*)$`, ""},
		{`(?P<source>a)(?P<target>b)(?P<key>c)(d)`, ""},
		{`(?P<source>a)(?P<note>c)`, "note"},
		{`^\w+=(.*)$`, "source"},
		{`(?P<sourse>.+)`, "sourse"},
		{`(?P<source>.*)`, "empty"},
		{`(?P<source>a`, "valid"},
	} {
		err := ValidateRegexRule(tc.pattern)
		switch {
		case tc.wantErr == "" && err != nil:
			t.Errorf("%s: %v", tc.pattern, err)
		case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("%s: err = %v, want it to mention %q", tc.pattern, err, tc.wantErr)
		}
	}
}
