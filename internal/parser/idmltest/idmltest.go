// Package idmltest builds small InDesign Markup Language (.idml) packages for
// tests: a designmap with layers and conditions, spreads and master spreads
// whose page items place stories, and the stories. Story and spread content
// is raw IDML; the helpers in content.go write the common pieces.
//
// Output is deterministic (fixed timestamps, fixed part order), so a package
// can be compared with a committed fixture.
package idmltest

import (
	"archive/zip"
	"bytes"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MimeType is the content of an IDML package's mimetype entry.
const MimeType = "application/vnd.adobe.indesign-idml-package"

const nsPkg = "http://ns.adobe.com/AdobeInDesign/idml/1.0/packaging"

// PageWidth and PageHeight are the size of every page, in points; Doc's
// FacingPages says where the pages sit on the spread. FrameAt places frames
// against them; the pasteboard is everything around them.
const (
	PageWidth  = 612.0
	PageHeight = 792.0
)

// DefaultLayer is the Self of the visible layer a Doc without layers gets.
const DefaultLayer = "ub"

// Doc is a document to build.
type Doc struct {
	// Layers default to one visible layer, DefaultLayer.
	Layers     []Layer
	Conditions []Condition
	// Spreads and MasterSpreads hold the XML inside each <Spread> or
	// <MasterSpread>, in designmap order.
	Spreads       []string
	MasterSpreads []string
	// FacingPages gives every spread two pages, as InDesign writes facing
	// pages: centred on the spread's origin, the left page from
	// (-PageWidth, -PageHeight/2) and the right one from (0, -PageHeight/2).
	// Without it a spread has one page with its top left corner at the
	// origin.
	FacingPages bool
	// SpreadMasters names, per spread, the parent spread its pages apply
	// ("m1" for the first master spread); "" applies none.
	SpreadMasters []string
	// Graphic and Styles are the XML inside Resources/Graphic.xml and
	// Resources/Styles.xml; empty leaves the part out.
	Graphic string
	Styles  string
	Stories []Story
}

// Layer is a document layer.
type Layer struct {
	Self   string
	Hidden bool
}

// Condition is a conditional text condition.
type Condition struct {
	Self   string
	Hidden bool
}

// Story is one story part. Body is the XML inside <Story>.
type Story struct {
	Self string
	Body string
}

// StoryPart is the part name of a story.
func StoryPart(self string) string { return "Stories/Story_" + self + ".xml" }

// stamp is every entry's modification time.
var stamp = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Build writes the document as an .idml.
func Build(d Doc) []byte { return BuildWith(d, nil) }

// BuildWith builds the document with some parts replaced, or added, by name:
// for a document the helpers cannot describe, such as a broken one.
func BuildWith(d Doc, replace map[string]string) []byte {
	parts := d.parts()
	seen := map[string]bool{}
	for i, p := range parts {
		if body, ok := replace[p.name]; ok {
			parts[i].body = body
			seen[p.name] = true
		}
	}
	var added []string
	for name := range replace {
		if !seen[name] {
			added = append(added, name)
		}
	}
	sort.Strings(added)
	for _, name := range added {
		parts = append(parts, part{name, replace[name]})
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, p := range parts {
		// The mimetype entry is stored, as InDesign writes it.
		method := zip.Deflate
		if p.name == "mimetype" {
			method = zip.Store
		}
		fw, err := w.CreateHeader(&zip.FileHeader{Name: p.name, Method: method, Modified: stamp})
		if err != nil {
			panic(err)
		}
		if _, err := fw.Write([]byte(p.body)); err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

type part struct {
	name string
	body string
}

// Parts returns the document's parts by name.
func Parts(d Doc) map[string]string {
	out := map[string]string{}
	for _, p := range d.parts() {
		out[p.name] = p.body
	}
	return out
}

func (d Doc) parts() []part {
	parts := []part{
		{"mimetype", MimeType},
		{"META-INF/container.xml", container},
	}
	var dm strings.Builder
	dm.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	dm.WriteString(`<?aid style="50" type="document" readerVersion="6.0" featureSet="257" product="20.0(32)" ?>` + "\n")
	fmt.Fprintf(&dm, `<Document xmlns:idPkg="%s" DOMVersion="20.0" Self="d">`+"\n", nsPkg)
	layers := d.Layers
	if len(layers) == 0 {
		layers = []Layer{{Self: DefaultLayer}}
	}
	for _, l := range layers {
		fmt.Fprintf(&dm, "\t"+`<Layer Self="%s" Name="%s" Visible="%t" Locked="false"/>`+"\n", l.Self, l.Self, !l.Hidden)
	}
	for _, c := range d.Conditions {
		fmt.Fprintf(&dm, "\t"+`<Condition Self="%s" Name="%s" Visible="%t"/>`+"\n", c.Self, strings.TrimPrefix(c.Self, "Condition/"), !c.Hidden)
	}
	for i, body := range d.MasterSpreads {
		name := fmt.Sprintf("MasterSpreads/MasterSpread_m%d.xml", i+1)
		fmt.Fprintf(&dm, "\t"+`<idPkg:MasterSpread src="%s"/>`+"\n", name)
		parts = append(parts, part{name, spread("MasterSpread", fmt.Sprintf("m%d", i+1), body, d.FacingPages, "")})
	}
	for i, body := range d.Spreads {
		name := fmt.Sprintf("Spreads/Spread_s%d.xml", i+1)
		fmt.Fprintf(&dm, "\t"+`<idPkg:Spread src="%s"/>`+"\n", name)
		master := ""
		if i < len(d.SpreadMasters) {
			master = d.SpreadMasters[i]
		}
		parts = append(parts, part{name, spread("Spread", fmt.Sprintf("s%d", i+1), body, d.FacingPages, master)})
	}
	for _, s := range d.Stories {
		fmt.Fprintf(&dm, "\t"+`<idPkg:Story src="%s"/>`+"\n", StoryPart(s.Self))
		parts = append(parts, part{StoryPart(s.Self), story(s)})
	}
	if d.Graphic != "" {
		dm.WriteString("\t" + `<idPkg:Graphic src="Resources/Graphic.xml"/>` + "\n")
		parts = append(parts, part{"Resources/Graphic.xml", resource("Graphic", d.Graphic)})
	}
	if d.Styles != "" {
		dm.WriteString("\t" + `<idPkg:Styles src="Resources/Styles.xml"/>` + "\n")
		parts = append(parts, part{"Resources/Styles.xml", resource("Styles", d.Styles)})
	}
	dm.WriteString("\t" + `<idPkg:BackingStory src="XML/BackingStory.xml"/>` + "\n")
	dm.WriteString("</Document>\n")
	parts = append(parts,
		part{"designmap.xml", dm.String()},
		part{"XML/BackingStory.xml", backingStory},
	)
	return parts
}

func spread(kind, self, body string, facing bool, master string) string {
	applied := ""
	if master != "" {
		applied = ` AppliedMaster="` + master + `"`
	}
	pageTag := func(n int, tx, ty float64) string {
		return fmt.Sprintf(`<Page Self="%sp%d" Name="%d"%s GeometricBounds="0 0 %s %s" ItemTransform="1 0 0 1 %s %s"/>`,
			self, n, n, applied, num(PageHeight), num(PageWidth), num(tx), num(ty))
	}
	pages := pageTag(1, 0, 0)
	count := 1
	if facing {
		pages = pageTag(1, -PageWidth, -PageHeight/2) + pageTag(2, 0, -PageHeight/2)
		count = 2
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<idPkg:%[1]s xmlns:idPkg="%[2]s" DOMVersion="20.0">
	<%[1]s Self="%[3]s" PageCount="%[5]d"%[7]s>
		%[6]s
		%[4]s
	</%[1]s>
</idPkg:%[1]s>
`, kind, nsPkg, self, body, count, pages, masterName(kind, self))
}

// masterName names a parent spread as InDesign does: prefix A, B, ... and
// base name Master.
func masterName(kind, self string) string {
	if kind != "MasterSpread" {
		return ""
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(self, "m"))
	return fmt.Sprintf(` NamePrefix="%c" BaseName="Master"`, 'A'+n-1)
}

func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func resource(kind, body string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<idPkg:%[1]s xmlns:idPkg="%[2]s" DOMVersion="20.0">%[3]s</idPkg:%[1]s>
`, kind, nsPkg, body)
}

func story(s Story) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<idPkg:Story xmlns:idPkg="%s" DOMVersion="20.0">
	<Story Self="%s" AppliedTOCStyle="n" TrackChanges="false" StoryTitle="$ID/" AppliedNamedGrid="n">
		<StoryPreference OpticalMarginAlignment="false" OpticalMarginSize="12" FrameType="TextFrameType" StoryOrientation="Horizontal" StoryDirection="LeftToRightDirection"/>
		<InCopyExportOption IncludeGraphicProxies="true" IncludeAllResources="false"/>
		%s
	</Story>
</idPkg:Story>
`, nsPkg, s.Self, s.Body)
}

const container = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container" version="1.0">
	<rootfiles>
		<rootfile full-path="designmap.xml" media-type="text/xml"/>
	</rootfiles>
</container>
`

const backingStory = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<idPkg:BackingStory xmlns:idPkg="http://ns.adobe.com/AdobeInDesign/idml/1.0/packaging" DOMVersion="20.0">
	<XmlStory Self="ui" AppliedTOCStyle="n" TrackChanges="false" StoryTitle="$ID/" AppliedNamedGrid="n">
		<ParagraphStyleRange AppliedParagraphStyle="ParagraphStyle/$ID/NormalParagraphStyle">
			<CharacterStyleRange AppliedCharacterStyle="CharacterStyle/$ID/[No character style]"/>
		</ParagraphStyleRange>
	</XmlStory>
</idPkg:BackingStory>
`
