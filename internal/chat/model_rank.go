package chat

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"openloc/internal/ai"
)

// rankChatModels returns one vendor's models best first: Claude by family
// (Fable, Opus, the rest; Sonnet before Haiku at the same version), OpenAI
// and Azure by GPT generation (pro, plain, mini, nano; other lines last),
// Gemini by version (pro, flash, flash-lite), Langdock with its Claude models
// first, then its GPT ones, then its Gemini ones. Newer first inside a
// family; equal keys keep the input order. vendorID gives the vendor model id
// a model ranks by: its own id, or the base model of an Azure deployment.
func rankChatModels(provider string, models []ai.Model, vendorID func(ai.Model) string) []ai.Model {
	out := slices.Clone(models)
	keys := make(map[string]rankKey, len(out))
	for _, m := range out {
		keys[m.ID] = chatRankKey(provider, rankID(vendorID(m)))
	}
	slices.SortStableFunc(out, func(a, b ai.Model) int {
		ka, kb := keys[a.ID], keys[b.ID]
		if c := cmp.Compare(ka.group, kb.group); c != 0 {
			return c
		}
		if c := cmp.Compare(kb.version, ka.version); c != 0 {
			return c
		}
		return cmp.Compare(ka.line, kb.line)
	})
	return out
}

// veryExpensive reports whether a vendor model id is a model priced far above
// the vendor's other models: Claude Fable and Mythos, and OpenAI's "pro"
// models. The model offer never recommends one.
func veryExpensive(vendorID string) bool {
	id := rankID(vendorID)
	switch {
	case strings.HasPrefix(id, "claude-"):
		return strings.Contains(id, "fable") || strings.Contains(id, "mythos")
	case strings.HasPrefix(id, "gemini-"):
		return false
	}
	return strings.HasSuffix(id, "-pro") || strings.Contains(id, "-pro-")
}

func rankID(vendorID string) string {
	return strings.ToLower(baseModelID(strings.TrimSpace(vendorID)))
}

// rankKey orders models: lower group first, then higher version, then lower
// line.
type rankKey struct {
	group   int
	version float64
	line    int
}

// Langdock lists three vendors: the three Claude groups come first, then the
// two GPT groups, then Gemini.
const (
	langdockGPTGroup    = 3
	langdockGeminiGroup = 5
)

func chatRankKey(provider, id string) rankKey {
	switch provider {
	case ai.ProviderClaude:
		return claudeRankKey(id)
	case ai.ProviderOpenAI, ai.ProviderAzure:
		return gptRankKey(id)
	case ai.ProviderGemini:
		return geminiRankKey(id)
	case ai.ProviderLangdock:
		switch {
		case strings.HasPrefix(id, "claude-"):
			return claudeRankKey(id)
		case strings.HasPrefix(id, "gemini-"):
			k := geminiRankKey(id)
			k.group += langdockGeminiGroup
			return k
		}
		k := gptRankKey(id)
		k.group += langdockGPTGroup
		return k
	}
	return rankKey{}
}

func claudeRankKey(id string) rankKey {
	group := 2
	switch {
	case strings.Contains(id, "fable"), strings.Contains(id, "mythos"):
		group = 0
	case strings.Contains(id, "opus"):
		group = 1
	}
	// Equal versions put Sonnet before Haiku.
	line := 0
	if strings.Contains(id, "haiku") {
		line = 1
	}
	return rankKey{group: group, version: claudeVersion(id), line: line}
}

// gptRankKey puts gpt-N ids first, newest generation first, then o-series
// and every other id.
func gptRankKey(id string) rankKey {
	gen := gptGeneration(id)
	if gen == 0 {
		return rankKey{group: 1}
	}
	line := 1
	switch {
	case veryExpensive(id):
		line = 0
	case strings.Contains(id, "-nano"):
		line = 3
	case strings.Contains(id, "-mini"):
		line = 2
	}
	return rankKey{version: gen, line: line}
}

func geminiRankKey(id string) rankKey {
	rest, _ := strings.CutPrefix(id, "gemini-")
	seg, _, _ := strings.Cut(rest, "-")
	version, _ := strconv.ParseFloat(seg, 64)
	line := 0
	switch {
	case strings.Contains(id, "flash-lite"):
		line = 2
	case strings.Contains(id, "flash"):
		line = 1
	}
	return rankKey{version: version, line: line}
}
