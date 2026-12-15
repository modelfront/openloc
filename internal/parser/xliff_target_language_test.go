package parser

import "testing"

func TestSetXLIFFTargetLanguage(t *testing.T) {
	for _, tc := range []struct{ name, in, want string }{
		{"replaces", `<xliff version="1.2"><file source-language="en" target-language="es" original="a"><body/></file></xliff>`,
			`<xliff version="1.2"><file source-language="en" target-language="de" original="a"><body/></file></xliff>`},
		{"adds when missing", `<xliff version="1.2"><file source-language="en" original="a"><body/></file></xliff>`,
			`<xliff version="1.2"><file source-language="en" original="a" target-language="de"><body/></file></xliff>`},
		{"every file", `<file target-language='fr'></file><file target-language="es"></file>`,
			`<file target-language="de"></file><file target-language="de"></file>`},
		{"XLIFF 2 root", `<xliff version="2.0" srcLang="en" trgLang="es"><file id="f1"></file></xliff>`,
			`<xliff version="2.0" srcLang="en" trgLang="de"><file id="f1"></file></xliff>`},
		{"not file-info", `<xliff version="1.2"><file source-language="en" target-language="es"><header><file-info xmlns="http://sdl.com/FileTypes/SdlXliff/1.0"/></header></file></xliff>`,
			`<xliff version="1.2"><file source-language="en" target-language="de"><header><file-info xmlns="http://sdl.com/FileTypes/SdlXliff/1.0"/></header></file></xliff>`},
		{"self-closing file", `<file/>`, `<file target-language="de"/>`},
		{"keeps the file's spelling of the same language", `<file target-language="DE"></file>`, `<file target-language="DE"></file>`},
		{"adds XLIFF 2 trgLang when missing", `<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.1" srcLang="en"><file id="f1"></file></xliff>`,
			`<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.1" srcLang="en" trgLang="de"><file id="f1"></file></xliff>`},
		{"keeps XLIFF 2's spelling of the same language", `<xliff version="2.0" srcLang="en" trgLang="De"><file id="f1"></file></xliff>`,
			`<xliff version="2.0" srcLang="en" trgLang="De"><file id="f1"></file></xliff>`},
		{"keeps a regional form of the bare language", `<file target-language="de-DE"></file>`, `<file target-language="de-DE"></file>`},
		{"leaves text alone", `<file target-language="es"><source>target-language="es"</source></file>`,
			`<file target-language="de"><source>target-language="es"</source></file>`},
	} {
		if got := string(SetXLIFFTargetLanguage([]byte(tc.in), "de", []string{"de"})); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
	}
}

// A regional export language replaces another region of the same language:
// the file then holds that region's translations.
func TestSetXLIFFTargetLanguageOtherRegion(t *testing.T) {
	got := string(SetXLIFFTargetLanguage([]byte(`<file target-language="de-DE"></file>`), "de-AT", []string{"de-at"}))
	if want := `<file target-language="de-AT"></file>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// In a project with both de and de-AT, the de export of a de-AT file names
// de: de-AT is the other job's language.
func TestSetXLIFFTargetLanguageOtherTarget(t *testing.T) {
	got := string(SetXLIFFTargetLanguage([]byte(`<file target-language="de-AT"></file>`), "de", []string{"de", "de-at"}))
	if want := `<file target-language="de"></file>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
