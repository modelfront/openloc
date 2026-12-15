package tmx

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

// countingReader counts the bytes read through it.
type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

func bigTMX(units int) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><tmx version="1.4"><header srclang="en" datatype="plaintext" segtype="sentence" adminlang="en" creationtool="t" creationtoolversion="1" o-tmf="t"/><body>`)
	for i := 0; i < units; i++ {
		fmt.Fprintf(&b, `<tu tuid="%d"><tuv xml:lang="en"><seg>Source %d</seg></tuv><tuv xml:lang="de"><seg>Ziel %d</seg></tuv></tu>`, i, i, i)
	}
	b.WriteString(`</body></tmx>`)
	return b.String()
}

// StreamUnits also gives a target variant whose <seg> is empty, as an entry
// with no target text; StreamEntries leaves it out. A <tu> with no target
// variant gives nothing in either.
func TestStreamUnits_KeepsATargetWithoutText(t *testing.T) {
	doc := `<?xml version="1.0" encoding="UTF-8"?>
<tmx version="1.4"><header srclang="en"/><body>
  <tu tuid="1"><tuv xml:lang="en"><seg>Hello</seg></tuv><tuv xml:lang="de"><seg>Hallo</seg></tuv></tu>
  <tu tuid="2"><tuv xml:lang="en"><seg>Empty</seg></tuv><tuv xml:lang="de"><seg></seg></tuv></tu>
  <tu tuid="3"><tuv xml:lang="en"><seg>Alone</seg></tuv></tu>
  <tu tuid="4"><tuv xml:lang="en"><seg>Bye</seg></tuv><tuv xml:lang="de"><seg>Tschüss</seg></tuv></tu>
</body></tmx>`
	read := func(stream func(io.Reader, int, func([]Entry) error) error) []string {
		t.Helper()
		var got []string
		err := stream(strings.NewReader(doc), 2, func(batch []Entry) error {
			if len(batch) > 2 {
				t.Errorf("a batch of %d, want at most 2", len(batch))
			}
			for _, e := range batch {
				got = append(got, e.TUId+":"+e.SourceText+":"+e.TargetLang+":"+e.TargetText)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got, want := read(StreamUnits), []string{"1:Hello:de:Hallo", "2:Empty:de:", "4:Bye:de:Tschüss"}; !slices.Equal(got, want) {
		t.Errorf("StreamUnits = %q, want %q", got, want)
	}
	if got, want := read(StreamEntries), []string{"1:Hello:de:Hallo", "4:Bye:de:Tschüss"}; !slices.Equal(got, want) {
		t.Errorf("StreamEntries = %q, want %q", got, want)
	}
}

// Entries arrive in batches of at most the batch size, the first one long
// before the end of the file is read, and every entry arrives once in order.
func TestStreamEntries_BoundedBatchesBeforeEOF(t *testing.T) {
	const units, size = 5000, 100
	doc := bigTMX(units)
	cr := &countingReader{r: strings.NewReader(doc)}

	var got, calls int
	readAtFirst := -1
	err := StreamEntries(cr, size, func(batch []Entry) error {
		if readAtFirst < 0 {
			readAtFirst = cr.read
		}
		if len(batch) == 0 || len(batch) > size {
			t.Fatalf("batch of %d entries, want 1..%d", len(batch), size)
		}
		for _, e := range batch {
			if want := fmt.Sprintf("Source %d", got); e.SourceText != want {
				t.Fatalf("entry %d = %q, want %q", got, e.SourceText, want)
			}
			got++
		}
		calls++
		return nil
	})
	if err != nil {
		t.Fatalf("StreamEntries: %v", err)
	}
	if got != units || calls != units/size {
		t.Errorf("%d entries in %d calls, want %d in %d", got, calls, units, units/size)
	}
	if readAtFirst >= len(doc)/2 {
		t.Errorf("first batch after reading %d of %d bytes, want it while streaming", readAtFirst, len(doc))
	}
}

// An error from the callback stops the stream and comes back unchanged.
func TestStreamEntries_StopsOnCallbackError(t *testing.T) {
	stop := errors.New("stop")
	calls := 0
	err := StreamEntries(strings.NewReader(bigTMX(50)), 10, func([]Entry) error {
		calls++
		return stop
	})
	if !errors.Is(err, stop) || calls != 1 {
		t.Errorf("err = %v after %d calls, want stop after 1", err, calls)
	}
}

// Broken XML after some entries: the entries before it are delivered, then
// the stream fails.
func TestStreamEntries_DeliversEntriesBeforeBrokenXML(t *testing.T) {
	doc := strings.TrimSuffix(bigTMX(35), `</body></tmx>`) + `<tu><tuv xml:lang="en"><seg>broken`
	got := 0
	err := StreamEntries(strings.NewReader(doc), 10, func(batch []Entry) error {
		got += len(batch)
		return nil
	})
	if err == nil {
		t.Fatal("want an error for the broken XML")
	}
	if got != 35 {
		t.Errorf("%d entries delivered before the break, want 35", got)
	}
}
