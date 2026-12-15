package idmltest

// JourneyDoc is the document the file-format journey uploads
// (e2e/fixtures/journey-brochure.idml). It holds 6 segments:
//
//   - spread 1: a heading, and a two-sentence paragraph with a bold word
//     and a link (3)
//   - spread 1: a two-cell table (2)
//   - master spread 1: a footer (1)
//
// A frame on a hidden layer holds text that is not translated.
func JourneyDoc() Doc {
	const n = "$ID/NormalParagraphStyle"
	return Doc{
		Layers: []Layer{{Self: DefaultLayer}, {Self: "uhid", Hidden: true}},
		Spreads: []string{
			TextFrame("tf1", "u10", DefaultLayer, "") +
				TextFrame("tf2", "u20", "uhid", ""),
		},
		MasterSpreads: []string{TextFrame("tfm", "u30", DefaultLayer, "")},
		Stories: []Story{
			{Self: "u10", Body: PSR("Heading",
				CSR("", Content("Summer brochure"), Br()),
			) + PSR(n,
				CSR("", Content("Our trails open in June. ")),
				CSR(`FontStyle="Bold"`, Content("Book")),
				CSR("", Content(" early on "), Link("ht1", Content("our website")), Content("."), Br()),
				CSR("", Table("t1",
					PSR(n, CSR("", Content("Trail"))),
					PSR(n, CSR("", Content("Length"))),
				)),
			)},
			{Self: "u20", Body: PSR(n, CSR("", Content("Layout notes for the designer")))},
			{Self: "u30", Body: PSR(n, CSR("", Content("Printed on recycled paper")))},
		},
	}
}
