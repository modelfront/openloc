package ai

import "time"

// How many segments travel in one provider request. Stored with the engine
// row's other settings (ai_engine_rows.settings) and validated by the same
// catalog, but never copied into the request body: they shape how the client
// cuts the work, not what the provider is asked to do.

const (
	ParamKeyBatchSegments = "batch_segments"
	ParamKeyBatchChars    = "batch_chars"
)

const (
	// DefaultBatchSegments is the segment cap when a row sets none. The ceiling
	// is the reply, not the request: APE returns a full postedit per segment,
	// and a batch whose JSON outgrows max_tokens is cut off mid-array and costs
	// a split-and-retry per lost segment. 10 keeps a batch's output well inside
	// one response even for APE.
	DefaultBatchSegments = 10
	// MaxBatchSegments matches the pipeline's chunk size (mtChunkSize,
	// llmPredictBatchSize): the client never receives more rows than that at
	// once, so a higher setting would be a number the UI shows and nothing obeys.
	MaxBatchSegments = 30

	// DefaultBatchChars caps the rendered input characters per request, so a
	// handful of very long segments split into smaller batches. A single segment
	// over the budget travels alone rather than being dropped. Document context
	// does not count against it: it is sent beside the batch, not in it.
	DefaultBatchChars = 12000
	MinBatchChars     = 1000
	MaxBatchChars     = 60000
)

var batchParams = []ParamDef{
	{Key: ParamKeyBatchSegments, Label: "Segments per request", Type: ParamInteger,
		Min: f(1), Max: f(MaxBatchSegments), Step: f(1), Default: f(DefaultBatchSegments),
		Description: "Most segments sent in one request. Larger batches cost fewer requests but run fewer of them in parallel, and a long reply is more likely to be cut off."},
	{Key: ParamKeyBatchChars, Label: "Characters per request", Type: ParamInteger,
		Min: f(MinBatchChars), Max: f(MaxBatchChars), Step: f(1000), Default: f(DefaultBatchChars),
		Description: "Most characters of segment content in one request. A batch closes early when it reaches this. A single longer segment still goes on its own."},
}

// batchLimits is the row's batch caps, or the defaults for unset ones. Values
// are validated on save; the clamps keep a hand-edited row inside the range.
type batchLimits struct {
	segments, chars int
}

func (s Settings) batchLimits() batchLimits {
	out := batchLimits{segments: DefaultBatchSegments, chars: DefaultBatchChars}
	if v, ok := numSetting(s, ParamKeyBatchSegments); ok && v >= 1 {
		out.segments = min(int(v), MaxBatchSegments)
	}
	if v, ok := numSetting(s, ParamKeyBatchChars); ok && v >= MinBatchChars {
		out.chars = min(int(v), MaxBatchChars)
	}
	return out
}

// How long one provider request may take. The reply is what takes time, and
// it grows with the batch: 60s fits the default 10 segments, each segment past
// that adds 4s, and a document-context message adds 30s for the model to read
// it. The largest batch (MaxBatchSegments with context) gets 170s.
const (
	baseCallTimeout    = 60 * time.Second
	perSegmentTimeout  = 4 * time.Second
	contextCallTimeout = 30 * time.Second
)

// deadline is the translator's per-request deadline: callTimeout unless a test
// set its own.
func (t *EngineClient) deadline(segments int, withContext bool) time.Duration {
	if t.callTimeout != nil {
		return t.callTimeout(segments, withContext)
	}
	return callTimeout(segments, withContext)
}

// callTimeout is the deadline for one request of segments segments.
func callTimeout(segments int, withContext bool) time.Duration {
	t := baseCallTimeout + time.Duration(max(segments-DefaultBatchSegments, 0))*perSegmentTimeout
	if withContext {
		t += contextCallTimeout
	}
	return t
}

// BatchLimits is the effective segment and character caps of an engine row's
// settings, for the screens that show them.
func BatchLimits(s Settings) (segments, chars int) {
	l := s.batchLimits()
	return l.segments, l.chars
}
