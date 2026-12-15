package parser

import "testing"

// Trados clears a segment by dropping its state and writing its own edit
// record (who and when) into the sdl:seg. When it edited the segment reads
// back, so the import can tell a cleared segment from an untouched one; who
// edited it (a user name) is not read.
func TestXLIFFParse_SDLXLIFFEditRecord(t *testing.T) {
	doc := []byte(`<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" xmlns="urn:oasis:names:tc:xliff:document:1.2" version="1.2" sdl:version="1.0"><file original="a.docx" datatype="x-sdlfilterframework2" source-language="en-US" target-language="de-DE"><header/><body>
<trans-unit id="cleared"><source>A</source><seg-source><mrk mtype="seg" mid="1">A</mrk></seg-source><target><mrk mtype="seg" mid="1"/></target><sdl:seg-defs><sdl:seg id="1"><sdl:value key="last_modified_by">translator</sdl:value><sdl:value key="modified_on">12/04/2026 11:57:55</sdl:value></sdl:seg></sdl:seg-defs></trans-unit>
<trans-unit id="untouched"><source>B</source><seg-source><mrk mtype="seg" mid="2">B</mrk></seg-source><target><mrk mtype="seg" mid="2"/></target><sdl:seg-defs><sdl:seg id="2"/></sdl:seg-defs></trans-unit>
</body></file></xliff>`)
	segs, err := XLIFF{}.Parse(doc)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	if m := byKey["cleared"].Meta; m == nil || m.Raw["modified_on"] != "12/04/2026 11:57:55" || m.Raw["last_modified_by"] != "" {
		t.Errorf("cleared segment meta = %+v, want modified_on and no editor name", m)
	}
	if m := byKey["untouched"].Meta; m == nil || m.Raw["modified_on"] != "" || m.Raw["last_modified_by"] != "" {
		t.Errorf("untouched segment meta = %+v, want no edit record", m)
	}
}
