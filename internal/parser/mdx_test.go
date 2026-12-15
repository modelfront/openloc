package parser

import (
	"os"
	"strings"
	"testing"
)

func readMDXPage(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/mdx/page.mdx")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The translatable text of an MDX page: front matter title and description,
// Markdown blocks, text inside JSX elements and the text attributes. Imports,
// code, styles, comments, expressions and other attributes are left out.
func TestMDXParseTakesOnlyTranslatableText(t *testing.T) {
	segs, err := MDX{}.Parse(readMDXPage(t))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"Acme for Armenian",
		`Tools to check translations: fast, "safe"`,
		"Acme for **Armenian**",
		"Acme checks [translations](/translations) between hundreds of languages.\nIt runs in your `existing` setup.",
		"Check and fix translations",
		"Join the teams that ship more words,\nwhile keeping quality.",
		"Request demo →",
		"The travel platform scales translation",
		"A case study about scale",
		"Workflow diagram",
		"[**No engineering effort**](/integrations#effort)",
		"Works with your TMS\nand your MT.",
		"First step",
		"About Acme",
		"Acme is **open**.\nIt has no lock-in.",
		"[Learn more](/acme)",
		"Product",
		"Kind",
		"Quality check",
		"Technology",
		"What can it fix?",
		"Mostly punctuation and terms.",
		"**Quality prediction**",
		"A model to confirm translations",
		`Line with a <br/> break and <a href="/x">a link</a> inside.`,
		"Ask your questions",
		"Thanks! We'll reply soon.",
	}
	var got []string
	for i, s := range segs {
		got = append(got, s.Text)
		if s.Position != i {
			t.Errorf("segment %d position = %d", i, s.Position)
		}
	}
	if strings.Join(got, "\n---\n") != strings.Join(want, "\n---\n") {
		t.Fatalf("segments:\n%s\n\nwant:\n%s", strings.Join(got, "\n---\n"), strings.Join(want, "\n---\n"))
	}
}

// Writing every segment back unchanged gives the file byte for byte, and so
// does writing nothing.
func TestMDXReconstructUnchangedIsIdentical(t *testing.T) {
	src := readMDXPage(t)
	segs, err := MDX{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	same := map[string]string{}
	for _, s := range segs {
		same[s.Key] = s.Text
	}
	for name, tr := range map[string]map[string]string{"unchanged": same, "none": nil} {
		out, err := MDX{}.Reconstruct(src, tr)
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != string(src) {
			t.Errorf("%s: output differs from the source:\n%s", name, out)
		}
	}
}

// A translation goes where its source text was and is quoted for its place:
// a YAML string, a JSX attribute, a table cell or a heading line.
func TestMDXReconstructPlacesTranslations(t *testing.T) {
	src := readMDXPage(t)
	segs, err := MDX{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	tr := map[string]string{}
	for _, s := range segs {
		switch s.Text {
		case "Acme for Armenian":
			tr[s.Key] = "Acme: für Armenisch"
		case `Tools to check translations: fast, "safe"`:
			tr[s.Key] = `Werkzeuge: schnell, "sicher"`
		case "The travel platform scales translation":
			tr[s.Key] = `Die "Reise"-Plattform`
		case "A case study about scale":
			tr[s.Key] = "Eine Fallstudie über's Wachstum"
		case "Product":
			tr[s.Key] = "Produkt | Art"
		case "About Acme":
			tr[s.Key] = "Über\nAcme"
		case "Join the teams that ship more words,\nwhile keeping quality.":
			tr[s.Key] = "Schließen Sie sich den Teams an."
		case "Request demo →":
			tr[s.Key] = "Demo anfragen →"
		}
	}
	out, err := MDX{}.Reconstruct(src, tr)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"title: \"Acme: für Armenisch\"\n",
		`description: "Werkzeuge: schnell, \"sicher\""` + "\n",
		`title="Die &quot;Reise&quot;-Plattform"`,
		`description='Eine Fallstudie über&apos;s Wachstum'`,
		`| Produkt \| Art | Kind |`,
		"> ### Über Acme\n",
		"  <div className={styles.subtitle}>\n    Schließen Sie sich den Teams an.\n  </div>",
		`<PulseButton href="/demo" className={styles.primary}>Demo anfragen →</PulseButton>`,
		"import styles from './index.module.css'\n",
		".row { display: flex; }",
	} {
		if !strings.Contains(string(out), want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// A file with Windows line ends reads the same text and writes back
// unchanged.
func TestMDXCRLF(t *testing.T) {
	src := []byte("---\r\ntitle: Hello\r\n---\r\n\r\n# Heading\r\n\r\nOne line\r\ntwo lines\r\n")
	segs, err := MDX{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	same := map[string]string{}
	for _, s := range segs {
		got = append(got, s.Text)
		same[s.Key] = s.Text
	}
	if strings.Join(got, "|") != "Hello|Heading|One line\ntwo lines" {
		t.Errorf("segments = %q", got)
	}
	out, err := MDX{}.Reconstruct(src, same)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(src) {
		t.Errorf("output = %q", out)
	}
}

func TestMDXFormatFromFilename(t *testing.T) {
	if got := FormatFromFilename("pages/Index.MDX"); got != "mdx" {
		t.Errorf("FormatFromFilename(.mdx) = %q, want mdx", got)
	}
	if _, err := GetParser("mdx"); err != nil {
		t.Errorf("GetParser(mdx): %v", err)
	}
}
