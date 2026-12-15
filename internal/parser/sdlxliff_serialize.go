package parser

import (
	"fmt"
	"strings"
	"time"
)

// SerializeBilingualSDLXLIFF builds a Trados Studio SDLXLIFF from a file's
// segments, whatever format the file was uploaded in, so a translator can
// work on it in Trados and bring it back with Update from file. Trados opens
// and saves it; it cannot rebuild the original document from it (the file
// type id is OpenLoc's), so the final file is downloaded from OpenLoc.
//
// Shape, as Trados writes one:
//
//	<xliff version="1.2" sdl:version="1.0" xmlns=… xmlns:sdl=…>
//	 <file original=… datatype="x-sdlfilterframework2" source-language=… target-language=…>
//	  <header> file-info (SDL:FileId, …), sdl:filetype-info, tag-defs </header>
//	  <body>
//	   <trans-unit id=segment_key>
//	    <source>…</source>
//	    <seg-source><mrk mtype="seg" mid="N">…</mrk></seg-source>
//	    <target><mrk mtype="seg" mid="N">…</mrk></target>
//	    <sdl:seg-defs><sdl:seg id="N" conf=… locked=… origin=… percent=…>…</sdl:seg></sdl:seg-defs>
//	   </trans-unit>
//
// The trans-unit id is the segment_key, and each unit has exactly one mrk, so
// the re-import reads the unit under that key. N counts the file's segments:
// Trados numbers segments across the whole file. The output is compact:
// Trados is strict about whitespace inside segment content.
//
// sdl:seg records:
//   - conf: Translated for an approval (the lowest confirmed level, which
//     Trados leaves editable), Draft for an unconfirmed target, none for an
//     empty one. Who approved it is the sdl:seg's OpenLocApproval value
//     (sdlApprovalKey): Trados flags any attribute its schema does not
//     declare, so the file carries none of OpenLoc's own.
//   - locked="true" for a lock.
//   - the fill: a TM match as origin tm with its percent (a context match,
//     101, as Trados' CM: percent 100 with text-match SourceAndTarget), MT
//     and APE as origin mt, a translator's text as interactive. A fill a
//     person edited is interactive with the fill in sdl:prev-origin.
func SerializeBilingualSDLXLIFF(f SDLXLIFFFile, segments []BilingualSegment) ([]byte, error) {
	switch {
	case f.Original == "":
		return nil, fmt.Errorf("original file name is required")
	case f.SourceLang == "":
		return nil, fmt.Errorf("source language is required")
	case f.TargetLang == "":
		return nil, fmt.Errorf("target language is required")
	case f.FileID == "":
		return nil, fmt.Errorf("file id is required")
	}

	tags := &sdlTagTable{}
	var body strings.Builder
	for i, seg := range segments {
		if seg.Key == "" {
			return nil, fmt.Errorf("segment with empty Key cannot be serialized — re-import would fail")
		}
		writeSDLTransUnit(&body, tags, i+1, seg)
	}

	var b strings.Builder
	b.Grow(body.Len() + 1024)
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	b.WriteString(`<xliff xmlns:sdl="` + sdlNamespace + `" xmlns="urn:oasis:names:tc:xliff:document:1.2" version="1.2" sdl:version="1.0">`)
	fmt.Fprintf(&b, `<file original=%s datatype="x-sdlfilterframework2" source-language=%s target-language=%s>`,
		quoteXMLAttr(f.Original), quoteXMLAttr(f.SourceLang), quoteXMLAttr(f.TargetLang))
	b.WriteString(`<header>`)
	b.WriteString(`<file-info xmlns="` + sdlNamespace + `">`)
	writeSDLValue(&b, "SDL:FileId", f.FileID)
	writeSDLValue(&b, "SDL:CreationDate", f.Created.UTC().Format("01/02/2006 15:04:05"))
	writeSDLValue(&b, "SDL:OriginalFilePath", f.Original)
	writeSDLValue(&b, "SDL:OriginalEncoding", "utf-8")
	b.WriteString(`</file-info>`)
	b.WriteString(`<sdl:filetype-info><sdl:filetype-id>` + sdlxliffFileTypeID + `</sdl:filetype-id></sdl:filetype-info>`)
	writeSDLTagDefs(&b, tags)
	b.WriteString("</header><body>\n")
	b.WriteString(body.String())
	b.WriteString("</body></file></xliff>\n")
	return []byte(b.String()), nil
}

// SDLXLIFFFile is what a generated SDLXLIFF's header says about its file.
type SDLXLIFFFile struct {
	// Original is the uploaded file's name.
	Original string
	// SourceLang and TargetLang are written as given; Trados needs a region
	// on both (langcode.CATLanguage).
	SourceLang string
	TargetLang string
	// FileID is the SDL:FileId, a GUID.
	FileID  string
	Created time.Time
}

const (
	sdlNamespace = "http://sdl.com/FileTypes/SdlXliff/1.0"
	// sdlxliffFileTypeID names the file type of a generated SDLXLIFF. Trados
	// opens a file of an unknown type for translation and only refuses to
	// rebuild the original document from it.
	sdlxliffFileTypeID = "OpenLoc Bilingual 1.0.0.0"
)

func writeSDLValue(b *strings.Builder, key, value string) {
	fmt.Fprintf(b, `<value key="%s">%s</value>`, key, xmlEscapeText(value))
}

// writeSDLTransUnit writes one segment as a trans-unit with segment number
// mid.
func writeSDLTransUnit(b *strings.Builder, tags *sdlTagTable, mid int, seg BilingualSegment) {
	segTags := newSDLSegmentTags(tags)
	source := sdlContent(seg.SourceText, seg.SourceRichText, segTags.sourceID)
	// The seg-source repeats the source with the same tag-defs.
	repeat := 0
	segSource := sdlContent(seg.SourceText, seg.SourceRichText, func(sdlTag) string {
		id := segTags.source[repeat].id
		repeat++
		return id
	})
	hasTarget := seg.TargetText != "" || seg.TargetRichText != ""
	target := ""
	if hasTarget {
		target = sdlContent(seg.TargetText, seg.TargetRichText, segTags.targetID)
	}

	fmt.Fprintf(b, `<trans-unit id=%s><source>%s</source>`, quoteXMLAttr(seg.Key), source)
	fmt.Fprintf(b, `<seg-source><mrk mtype="seg" mid="%d">%s</mrk></seg-source>`, mid, segSource)
	if hasTarget {
		fmt.Fprintf(b, `<target><mrk mtype="seg" mid="%d">%s</mrk></target>`, mid, target)
	} else {
		fmt.Fprintf(b, `<target><mrk mtype="seg" mid="%d"/></target>`, mid)
	}
	b.WriteString(`<sdl:seg-defs>`)
	writeSDLSeg(b, mid, seg, hasTarget)
	b.WriteString("</sdl:seg-defs></trans-unit>\n")
}

// writeSDLSeg writes the sdl:seg of segment mid.
func writeSDLSeg(b *strings.Builder, mid int, seg BilingualSegment, hasTarget bool) {
	fmt.Fprintf(b, `<sdl:seg id="%d"`, mid)
	if hasTarget {
		if seg.Status == "approved" || seg.Status == "auto_approved" {
			b.WriteString(` conf="Translated"`)
		} else {
			b.WriteString(` conf="Draft"`)
		}
	}
	if seg.Locked {
		b.WriteString(` locked="true"`)
	}
	if !hasTarget {
		b.WriteString(`/>`)
		return
	}
	fill := sdlFillAttrs(seg.Origin, seg.MatchPercent)
	children := ""
	switch {
	case seg.OriginEdited && fill != "":
		b.WriteString(` origin="interactive"`)
		children = `<sdl:prev-origin` + fill + `/>`
	case fill == "":
		b.WriteString(` origin="interactive"`)
	default:
		b.WriteString(fill)
	}
	children += sdlApprovalValue("sdl", ApprovalType(seg.Status, seg.ConfirmedVia))
	if children == "" {
		b.WriteString(`/>`)
		return
	}
	b.WriteString(`>` + children + `</sdl:seg>`)
}

// sdlFillAttrs are the origin attributes of a TM or MT fill, "" for none.
func sdlFillAttrs(origin string, percent *int) string {
	switch origin {
	case "tm":
		switch {
		case percent == nil:
			return ` origin="tm"`
		case *percent > 100:
			return ` origin="tm" percent="100" text-match="SourceAndTarget"`
		default:
			return fmt.Sprintf(` origin="tm" percent="%d"`, *percent)
		}
	case "mt", "ape":
		return ` origin="mt"`
	}
	return ""
}
