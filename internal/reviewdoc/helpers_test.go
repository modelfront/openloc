package reviewdoc

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"testing"
	"time"
)

// sampleTable is a file of three segments: plain text, a bold tag with a
// line-break tag, and a locked row with an existing comment. The second is a
// piece of a split, so the numbers read 1, 1.1, 2.
func sampleTable() (Table, []Segment) {
	segs := []Segment{
		{Key: "u1", Number: "1", SourceRich: "Hello world", Target: "Hallo Welt", TargetRich: "Hallo Welt"},
		{
			Key:        "u2",
			Number:     "1.1",
			SourceRich: `Click <g id="1" ctype="bold">Save</g> now<x id="2" ctype="lb"/>`,
			Target:     "Jetzt Speichern klicken\n",
			TargetRich: `Jetzt <g id="1" ctype="bold">Speichern</g> klicken<x id="2" ctype="lb"/>`,
		},
		{Key: "para:3/a&b", Number: "2", SourceRich: "Tom & Jerry <tag>", Target: "Tom & Jerry <tag>", TargetRich: "Tom & Jerry <tag>"},
	}
	t := Table{
		Meta: Meta{
			JobID: 11, FileID: 22, FileName: "guide.docx", SourceLanguage: "en", TargetLanguage: "de",
			ExportedAt: time.Date(2026, 11, 13, 9, 30, 0, 0, time.UTC),
		},
		Rows: []Row{
			{Number: "1", Key: "u1", SourceRich: segs[0].SourceRich, TargetRich: segs[0].TargetRich, Match: "MT, edited", Status: StatusDraft},
			{Number: "1.1", Key: "u2", SourceRich: segs[1].SourceRich, TargetRich: segs[1].TargetRich, Match: "101%", Status: StatusConfirmed},
			{
				Number: "2", Key: segs[2].Key, SourceRich: segs[2].SourceRich, TargetRich: segs[2].TargetRich,
				Status: StatusConfirmed, Locked: true,
				Comments: []Comment{{Author: "Bob", Text: "Brand name, keep it."}},
			},
		},
	}
	return t, segs
}

func mustWrite(t *testing.T, tbl Table) []byte {
	t.Helper()
	out, err := WriteDOCX(tbl)
	if err != nil {
		t.Fatalf("WriteDOCX: %v", err)
	}
	return out
}

func mustRead(t *testing.T, docx []byte) *Document {
	t.Helper()
	doc, err := ReadDOCX(context.Background(), docx)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	return doc
}

// part returns one part of a package.
func part(t *testing.T, docx []byte, name string) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			b, err := io.ReadAll(rc)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
	}
	t.Fatalf("no part %s", name)
	return ""
}

// rewrite returns docx with its parts changed as edit says, the way a
// reviewer's editor saves the file. A nil result for a name drops the part;
// names not in the package are added.
func rewrite(t *testing.T, docx []byte, edit map[string]func(string) *string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(docx), int64(len(docx)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	done := map[string]bool{}
	write := func(name, body string) {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range zr.File {
		body := part(t, docx, f.Name)
		if fn, ok := edit[f.Name]; ok {
			done[f.Name] = true
			nb := fn(body)
			if nb == nil {
				continue
			}
			body = *nb
		}
		write(f.Name, body)
	}
	for name, fn := range edit {
		if !done[name] {
			if nb := fn(""); nb != nil {
				write(name, *nb)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func strp(s string) *string { return &s }
