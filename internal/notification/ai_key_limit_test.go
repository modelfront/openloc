package notification

import "testing"

// A model's limit names the model in the bell's subject and text; the key's
// one limit does not.
func TestAIKeyLimitText_NamesTheModel(t *testing.T) {
	key := Event{Type: EventAIKeyLimit, KeyVendor: "Claude", KeyName: "prod", LimitLevel: 80, Limit: 1_000_000}
	model := key
	model.KeyModel = "claude-opus-5-5"
	for _, c := range []struct {
		e             Event
		subject, body string
	}{
		{key, `Claude key "prod" used 80% of its monthly token limit`,
			"The limit is 1,000,000 tokens. At the limit, AI calls with this key stop until the 1st (UTC)."},
		{model, `Claude key "prod" used 80% of its monthly token limit for claude-opus-5-5`,
			"The limit is 1,000,000 tokens. At the limit, AI calls to claude-opus-5-5 with this key stop until the 1st (UTC)."},
	} {
		if got := Subject(c.e); got != c.subject {
			t.Errorf("Subject = %q, want %q", got, c.subject)
		}
		if got := BodyPreview(c.e); got != c.body {
			t.Errorf("BodyPreview = %q, want %q", got, c.body)
		}
	}
	model.LimitLevel = 100
	if got, want := Subject(model), `Claude key "prod" reached its monthly token limit for claude-opus-5-5`; got != want {
		t.Errorf("Subject at 100 = %q, want %q", got, want)
	}
	if got, want := BodyPreview(model), "AI calls to claude-opus-5-5 with this key stop until the 1st (UTC) or until an owner or admin raises the limit of 1,000,000 tokens on Integrations."; got != want {
		t.Errorf("BodyPreview at 100 = %q, want %q", got, want)
	}
}
