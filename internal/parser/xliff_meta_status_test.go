package parser

import "testing"

// What the meta reader says about a target's status: whether the file states
// one (known), whether it is a confirmation, the lock, and OpenLoc's approval
// marker. A review level confirms but does not lock; only a lock flag locks.
type wantStatus struct {
	key       string
	known     bool
	confirmed bool
	locked    bool
	approval  string
}

func assertStatuses(t *testing.T, doc string, want []wantStatus) {
	t.Helper()
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := make(map[string]Segment, len(segs))
	for _, s := range segs {
		got[s.Key] = s
	}
	for _, w := range want {
		s, ok := got[w.key]
		if !ok {
			t.Errorf("segment %q missing; got %+v", w.key, segs)
			continue
		}
		var m SegmentMeta
		if s.Meta != nil {
			m = *s.Meta
		}
		if m.StatusKnown != w.known || m.Confirmed != w.confirmed || m.Locked != w.locked || m.Approval != w.approval {
			t.Errorf("segment %q: got known=%v confirmed=%v locked=%v approval=%q, want known=%v confirmed=%v locked=%v approval=%q",
				w.key, m.StatusKnown, m.Confirmed, m.Locked, m.Approval, w.known, w.confirmed, w.locked, w.approval)
		}
	}
}

func TestXLIFFStatus_PlainState(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.txt" source-language="en" target-language="es" datatype="plaintext"><body>
    <trans-unit id="new"><source>One</source><target state="new">Uno</target></trans-unit>
    <trans-unit id="review"><source>Two</source><target state="needs-review-translation">Dos</target></trans-unit>
    <trans-unit id="translated"><source>Three</source><target state="translated">Tres</target></trans-unit>
    <trans-unit id="signed"><source>Four</source><target state="signed-off">Cuatro</target></trans-unit>
    <trans-unit id="final"><source>Five</source><target state="final">Cinco</target></trans-unit>
    <trans-unit id="approved" approved="yes"><source>Six</source><target>Seis</target></trans-unit>
    <trans-unit id="nostate"><source>Seven</source><target>Siete</target></trans-unit>
    <trans-unit id="custom"><source>Eight</source><target state="x-custom">Ocho</target></trans-unit>
  </body></file>
</xliff>`
	assertStatuses(t, doc, []wantStatus{
		{"new", true, false, false, ""},
		{"review", true, false, false, ""},
		{"translated", true, true, false, ""},
		{"signed", true, true, false, ""},
		{"final", true, true, false, ""},
		{"approved", true, true, false, ""},
		{"nostate", false, false, false, ""},
		{"custom", false, false, false, ""},
	})
}

func TestXLIFFStatus_OpenLocApprovalType(t *testing.T) {
	// openloc:approval is read whatever the status; the import uses it only
	// for a confirmed segment, so it never raises an unconfirmed one.
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:openloc="urn:openloc:xliff">
  <file original="a.txt" source-language="en" target-language="es" datatype="plaintext"><body>
    <trans-unit id="human" openloc:approval="human"><source>One</source><target state="translated">Uno</target></trans-unit>
    <trans-unit id="auto" openloc:approval="auto"><source>Two</source><target state="translated">Dos</target></trans-unit>
    <trans-unit id="auto-signed-off" openloc:approval="auto"><source>Three</source><target state="signed-off">Tres</target></trans-unit>
    <trans-unit id="auto-locked" openloc:approval="auto" openloc:locked="yes"><source>Three and a half</source><target state="signed-off">Tres y medio</target></trans-unit>
    <trans-unit id="auto-lowered" openloc:approval="auto"><source>Four</source><target state="needs-review-translation">Cuatro</target></trans-unit>
    <trans-unit id="assistant" openloc:approval="assistant"><source>Five</source><target state="translated">Cinco</target></trans-unit>
  </body></file>
</xliff>`
	assertStatuses(t, doc, []wantStatus{
		{"human", true, true, false, "human"},
		{"auto", true, true, false, "auto"},
		{"auto-signed-off", true, true, false, "auto"},
		{"auto-locked", true, true, true, "auto"},
		{"auto-lowered", true, false, false, "auto"},
		{"assistant", true, true, false, "assistant"},
	})
}

func TestXLIFFStatus_SDLXLIFFConfirmationLevels(t *testing.T) {
	// SDLXLIFF keeps one <sdl:seg> per mrk segment, after the <target>. A
	// segment without conf is Not translated.
	doc := `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="es-ES" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="tu1">
      <source>One. Two. Three. Four.</source>
      <seg-source><mrk mtype="seg" mid="1">One.</mrk> <mrk mtype="seg" mid="2">Two.</mrk> <mrk mtype="seg" mid="3">Three.</mrk> <mrk mtype="seg" mid="4">Four.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Uno.</mrk> <mrk mtype="seg" mid="2">Dos.</mrk> <mrk mtype="seg" mid="3">Tres.</mrk> <mrk mtype="seg" mid="4">Cuatro.</mrk></target>
      <sdl:seg-defs>
        <sdl:seg id="1" conf="Translated" origin="tm" percent="100"/>
        <sdl:seg id="2" conf="Draft"><sdl:value key="created_by">someone</sdl:value></sdl:seg>
        <sdl:seg id="3" conf="ApprovedSignOff"/>
        <sdl:seg id="4"/>
      </sdl:seg-defs>
    </trans-unit>
    <trans-unit id="tu2">
      <source>Five.</source>
      <seg-source><mrk mtype="seg" mid="5">Five.</mrk></seg-source>
      <target><mrk mtype="seg" mid="5">Cinco.</mrk></target>
      <sdl:seg-defs><sdl:seg id="5" conf="Draft" locked="true"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="tu3">
      <source>Six.</source>
      <seg-source><mrk mtype="seg" mid="6">Six.</mrk></seg-source>
      <target><mrk mtype="seg" mid="6">Seis.</mrk></target>
      <sdl:seg-defs><sdl:seg id="6" conf="ApprovedTranslation"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`
	assertStatuses(t, doc, []wantStatus{
		{"tu1:1", true, true, false, ""},
		{"tu1:2", true, false, false, ""},
		{"tu1:3", true, true, false, ""},
		{"tu1:4", true, false, false, ""},
		{"tu2", true, false, true, ""},
		{"tu3", true, true, false, ""},
	})
}

func TestXLIFFStatus_MQXLIFF(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:mq="MQXliff">
  <file original="a.docx" source-language="en" target-language="es" datatype="plaintext"><body>
    <trans-unit id="1" mq:status="NotStarted"><source>One</source><target>Uno</target></trans-unit>
    <trans-unit id="2" mq:status="ManuallyConfirmed"><source>Two</source><target>Dos</target></trans-unit>
    <trans-unit id="3" mq:status="Reviewer1Confirmed"><source>Three</source><target>Tres</target></trans-unit>
    <trans-unit id="4" mq:status="PartiallyEdited" mq:locked="locked"><source>Four</source><target>Cuatro</target></trans-unit>
    <trans-unit id="5" mq:status="SomethingNew"><source>Five</source><target>Cinco</target></trans-unit>
    <trans-unit id="6" mq:status="Proofread"><source>Six</source><target>Seis</target></trans-unit>
    <trans-unit id="7" mq:status="Rejected"><source>Seven</source><target>Siete</target></trans-unit>
  </body></file>
</xliff>`
	assertStatuses(t, doc, []wantStatus{
		{"1", true, false, false, ""},
		{"2", true, true, false, ""},
		{"3", true, true, false, ""},
		{"4", true, false, true, ""},
		{"5", false, false, false, ""},
		{"6", true, true, false, ""},
		{"7", true, false, false, ""},
	})
}

func TestXLIFFStatus_MXLIFF(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:m="http://www.memsource.com/mxlf/2.0" m:level="1">
  <file original="a.docx" source-language="en" target-language="es" datatype="plaintext"><body>
    <trans-unit id="1" m:confirmed="0" m:locked="false"><source>One</source><target>Uno</target></trans-unit>
    <trans-unit id="2" m:confirmed="1" m:locked="false"><source>Two</source><target>Dos</target></trans-unit>
    <trans-unit id="3" m:confirmed="0" m:locked="true"><source>Three</source><target>Tres</target></trans-unit>
  </body></file>
</xliff>`
	assertStatuses(t, doc, []wantStatus{
		{"1", true, false, false, ""},
		{"2", true, true, false, ""},
		{"3", true, false, true, ""},
	})
}

func TestXLIFFStatus_UndeclaredPrefix(t *testing.T) {
	// A file that uses a prefix without declaring it still reads: the lenient
	// decoder leaves the prefix as the namespace.
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en" target-language="es" datatype="plaintext"><body>
    <trans-unit id="1" mq:status="ManuallyConfirmed"><source>One</source><target>Uno</target></trans-unit>
  </body></file>
</xliff>`
	assertStatuses(t, doc, []wantStatus{{"1", true, true, false, ""}})
}
