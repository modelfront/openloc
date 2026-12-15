package idmltest

// PreviewFramesDoc is the document the editor's preview test uploads
// (e2e/fixtures/preview-frames.idml): a heading frame with room for one line
// above a body frame, so a longer translation of the heading does not fit.
func PreviewFramesDoc() Doc {
	const n = "$ID/NormalParagraphStyle"
	return Doc{
		Spreads: []string{
			FrameAt("tf1", "u10", DefaultLayer, 40, 40, 572, 80) +
				FrameAt("tf2", "u20", DefaultLayer, 40, 90, 572, 300),
		},
		Stories: []Story{
			{Self: "u10", Body: PSR(n, CSR(`PointSize="24"`, Content("Short heading")))},
			{Self: "u20", Body: PSR(n, CSR(`PointSize="12"`, Content("Body text under the heading.")))},
		},
	}
}
