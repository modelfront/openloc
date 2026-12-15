package parser

import (
	"strings"
	"testing"
)

// A CDATA section is text: the translator sees its content without the
// markers, and the export writes the translation back inside a CDATA section.
func TestXMLCDATARoundTrip(t *testing.T) {
	cases := []struct {
		name, body string
		// want is each segment's source text; translate maps it to the
		// translation the test writes back.
		want      []string
		translate map[string]string
		// wantBody is the exported body element.
		wantBody string
	}{
		{
			name:      "whole content",
			body:      `<p><![CDATA[Hi <b>x</b> & more]]></p>`,
			want:      []string{"Hi <b>x</b> & more"},
			translate: map[string]string{"Hi <b>x</b> & more": "Hallo <b>y</b> & mehr"},
			wantBody:  `<p><![CDATA[Hallo <b>y</b> & mehr]]></p>`,
		},
		{
			name:      "text around CDATA",
			body:      `<p>Use <![CDATA[a<b]]> &amp; c</p>`,
			want:      []string{"Use a<b & c"},
			translate: map[string]string{"Use a<b & c": "Nimm a<b & c"},
			wantBody:  `<p><![CDATA[Nimm a<b & c]]></p>`,
		},
		{
			name:      "translation with the end marker",
			body:      `<p><![CDATA[x]]></p>`,
			want:      []string{"x"},
			translate: map[string]string{"x": "a ]]> b"},
			wantBody:  `<p><![CDATA[a ]]]]><![CDATA[> b]]></p>`,
		},
		{
			name:      "sentence after CDATA",
			body:      `<p>One <![CDATA[<one>]]>. Two <![CDATA[<two>]]>.</p>`,
			want:      []string{"One <one>.", "Two <two>."},
			translate: map[string]string{"One <one>.": "Eins <eins>.", "Two <two>.": "Zwei <zwei>."},
			wantBody:  `<p><![CDATA[Eins <eins>.]]> <![CDATA[Zwei <zwei>.]]></p>`,
		},
		{
			name:      "inside an inline element",
			body:      `<p>See <b><![CDATA[<v>]]></b> now</p>`,
			want:      []string{"See <v> now"},
			translate: map[string]string{"See <v> now": `Sieh <g id="1" ctype="bold"><y></g> jetzt`},
			wantBody:  `<p><![CDATA[Sieh ]]><b><![CDATA[<y>]]></b><![CDATA[ jetzt]]></p>`,
		},
		{
			name:      "sentence before a CDATA section that opens with whitespace",
			body:      "<p>Intro sentence.\n<![CDATA[\nCode\n]]></p>",
			want:      []string{"Intro sentence.", "\nCode\n"},
			translate: map[string]string{"Intro sentence.": "Satz.", "\nCode\n": "\nKode\n"},
			wantBody:  "<p>Satz.\n<![CDATA[\nKode\n]]></p>",
		},
		{
			name:      "CDATA section that ends with whitespace before a sentence",
			body:      "<p>One. <![CDATA[ Code ]]>Two.</p>",
			want:      []string{"One.", " Code Two."},
			translate: map[string]string{"One.": "Eins.", " Code Two.": " Kode Zwei."},
			wantBody:  "<p>Eins. <![CDATA[ Kode Zwei.]]></p>",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			orig := []byte(`<?xml version="1.0"?><doc><section><title><![CDATA[Intro]]></title>` + tc.body + `</section></doc>`)
			segs, err := XML{}.Parse(orig)
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			var got []string
			translations := map[string]string{}
			for _, s := range segs {
				if s.Text == "Intro" {
					continue
				}
				got = append(got, s.Text)
				translations[s.Key] = tc.translate[s.Text]
				if strings.Contains(s.Context, "CDATA") {
					t.Errorf("context %q shows the CDATA markers", s.Context)
				}
			}
			if strings.Join(got, "|") != strings.Join(tc.want, "|") {
				t.Fatalf("segments = %q, want %q", got, tc.want)
			}

			out, err := XML{}.Reconstruct(orig, translations)
			if err != nil {
				t.Fatalf("reconstruct: %v", err)
			}
			if !strings.Contains(string(out), "</title>"+tc.wantBody+"</section>") {
				t.Errorf("export body is not %s:\n%s", tc.wantBody, out)
			}
			// The export imports back as the translation.
			again, err := XML{}.Parse(out)
			if err != nil {
				t.Fatalf("re-parse: %v\n%s", err, out)
			}
			for _, s := range again {
				want, ok := translations[s.Key]
				if !ok {
					continue
				}
				if s.RichText != "" {
					if s.RichText != want {
						t.Errorf("%s: re-imported %q, want %q", s.Key, s.RichText, want)
					}
				} else if s.Text != want {
					t.Errorf("%s: re-imported %q, want %q", s.Key, s.Text, want)
				}
			}
		})
	}
}
