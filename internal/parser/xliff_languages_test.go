package parser

import "testing"

func TestXLIFFLanguages(t *testing.T) {
	for _, tc := range []struct{ name, in, src, tgt string }{
		{"XLIFF 1.2", `<xliff version="1.2"><file source-language="en-US" target-language="de-DE" original="a"><body/></file></xliff>`, "en-US", "de-DE"},
		{"XLIFF 2 root", `<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.0" srcLang="en" trgLang="fr"><file id="f1"></file></xliff>`, "en", "fr"},
		{"every file agrees", `<xliff version="1.2"><file source-language="en" target-language="es"/><file source-language="en" target-language="es"/></xliff>`, "en", "es"},
		{"no languages", `<xliff version="1.2"><file original="a"><body/></file></xliff>`, "", ""},
	} {
		src, tgt, err := XLIFFLanguages([]byte(tc.in))
		if err != nil || src != tc.src || tgt != tc.tgt {
			t.Errorf("%s: got %q→%q (%v), want %q→%q", tc.name, src, tgt, err, tc.src, tc.tgt)
		}
	}
}

// Files of one XLIFF in different language pairs have no single pair.
func TestXLIFFLanguagesFilesDisagree(t *testing.T) {
	in := `<xliff version="1.2"><file source-language="en" target-language="es"/><file source-language="en" target-language="fr"/></xliff>`
	if _, _, err := XLIFFLanguages([]byte(in)); err != ErrXLIFFMixedLanguages {
		t.Errorf("err = %v, want ErrXLIFFMixedLanguages", err)
	}
}

func TestXLIFFLanguagesBrokenXML(t *testing.T) {
	if _, _, err := XLIFFLanguages([]byte(`<xliff version="1.2"><file source-language="en" target-language="es"><<`)); err == nil {
		t.Error("broken XML: want an error")
	}
}
