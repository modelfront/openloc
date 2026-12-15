package parser

// CanExportOriginal reports whether a file of format can be written back in
// its own format after translation. An unknown format and an import-only
// one (PDF) cannot.
func CanExportOriginal(format string) bool {
	p, err := GetParser(format)
	if err != nil {
		return false
	}
	if s, ok := p.(sentenceSegmenter); ok {
		p = s.inner
	}
	_, importOnly := p.(interface{ exportOnlyError() })
	return !importOnly
}
