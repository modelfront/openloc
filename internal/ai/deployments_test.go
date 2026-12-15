package ai

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"openloc/internal/segmentprompt"
	"openloc/pkg/extsdk"
)

// azureEngines is an Azure integration that takes the OpenAI base models it
// lists: gpt-5 and gpt-4o take the schema, gpt-4-turbo does not.
func azureEngines() *fakeEngines {
	return &fakeEngines{models: map[string][]extsdk.Model{ProviderOpenAI: {
		{ID: "gpt-5", Label: "GPT-5", StructuredOutput: true, Params: []extsdk.ParamDef{{Key: "reasoning_effort", Type: extsdk.ParamEnum}}},
		{ID: "gpt-4o", Label: "GPT-4o", StructuredOutput: true, Params: []extsdk.ParamDef{{Key: "temperature", Type: extsdk.ParamNumber}}},
		{ID: "gpt-4o-mini", Label: "GPT-4o mini", StructuredOutput: true},
		{ID: "gpt-4-turbo", Label: "GPT-4 Turbo"},
	}}}
}

func TestValidateDeployments(t *testing.T) {
	ctx := context.Background()
	c := NewCatalog(azureEngines(), nil, DefaultModelLimit)
	got, msg, err := c.ValidateDeployments(ctx, 1, []Deployment{
		{Name: " prod-translator ", BaseModel: " GPT-5 "},
		{Name: "cheap_4o.v2", BaseModel: "gpt-4o-mini"},
	})
	if err != nil || msg != "" {
		t.Fatalf("valid list refused: %q, %v", msg, err)
	}
	want := []Deployment{{Name: "prod-translator", BaseModel: "gpt-5"}, {Name: "cheap_4o.v2", BaseModel: "gpt-4o-mini"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deployments = %+v, want %+v (trimmed, base model lower-cased)", got, want)
	}

	for _, tc := range []struct {
		name string
		in   []Deployment
		want string
	}{
		{"empty name", []Deployment{{Name: "", BaseModel: "gpt-5"}}, "not a valid deployment name"},
		{"space in name", []Deployment{{Name: "my model", BaseModel: "gpt-5"}}, "not a valid deployment name"},
		{"too long", []Deployment{{Name: strings.Repeat("a", 65), BaseModel: "gpt-5"}}, "not a valid deployment name"},
		{"duplicate", []Deployment{{Name: "a", BaseModel: "gpt-5"}, {Name: "a", BaseModel: "gpt-4o"}}, "listed twice"},
		{"a base model the integration does not take", []Deployment{{Name: "a", BaseModel: "gpt-5"}, {Name: "b", BaseModel: "claude-opus-5"}}, `"claude-opus-5" is not an OpenAI text model`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, msg, err := c.ValidateDeployments(ctx, 1, tc.in); err != nil || !strings.Contains(msg, tc.want) {
				t.Errorf("message %q (err %v), want it to contain %q", msg, err, tc.want)
			}
		})
	}

	tooMany := make([]Deployment, MaxDeployments+1)
	for i := range tooMany {
		tooMany[i] = Deployment{Name: "d" + strings.Repeat("x", i%10) + string(rune('a'+i%26)), BaseModel: "gpt-5"}
	}
	if _, msg, _ := c.ValidateDeployments(ctx, 1, tooMany); !strings.Contains(msg, "at most") {
		t.Errorf("a list over the cap must be refused, got %q", msg)
	}
}

// An integration that cannot answer is a failure to report, not a refusal
// of the user's list.
func TestValidateDeployments_IntegrationFailure(t *testing.T) {
	fe := azureEngines()
	fe.modelsErr = errors.New("module trapped")
	c := NewCatalog(fe, nil, DefaultModelLimit)
	if _, msg, err := c.ValidateDeployments(context.Background(), 1, []Deployment{{Name: "a", BaseModel: "gpt-5"}}); err == nil || msg != "" {
		t.Errorf("want the integration's error and no message, got %q, %v", msg, err)
	}
	if _, _, err := NewCatalog(nil, nil, DefaultModelLimit).ValidateDeployments(context.Background(), 1, []Deployment{{Name: "a", BaseModel: "gpt-5"}}); !errors.Is(err, errNoEngines) {
		t.Errorf("without integrations err = %v, want errNoEngines", err)
	}
}

// A deployment is offered as a model named after it, with its base model's
// parameters, in the order given; one whose base model the integration does
// not take is left out. A base model is asked for once, for every
// organization: its entry comes from the server-wide integration.
func TestCatalogDeployments(t *testing.T) {
	ctx := context.Background()
	fe := azureEngines()
	c := NewCatalog(fe, nil, DefaultModelLimit)
	ds := []Deployment{{Name: "prod", BaseModel: "gpt-5"}, {Name: "legacy", BaseModel: "davinci"}, {Name: "cheap", BaseModel: "gpt-4o"}}
	ms, err := c.Deployments(ctx, 1, ds)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range ms {
		got = append(got, m.ID+"|"+m.Label+"|"+m.Params[0].Key)
	}
	want := []string{"prod|prod (gpt-5)|reasoning_effort", "cheap|cheap (gpt-4o)|temperature"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("models = %v, want %v", got, want)
	}
	listed := fe.listed()
	if _, err := c.Deployments(ctx, 1, []Deployment{{Name: "other", BaseModel: "gpt-5"}}); err != nil {
		t.Fatal(err)
	}
	if fe.listed() != listed {
		t.Error("a base model already known was asked for again")
	}
	if _, err := c.Deployments(ctx, 2, []Deployment{{Name: "other", BaseModel: "gpt-5"}}); err != nil {
		t.Fatal(err)
	}
	if fe.listed() != listed {
		t.Error("another organization asked again for a base model already known")
	}
}

// The kept base-model entries stay under the cap: past it they start over.
func TestCatalogBaseModelsAreCapped(t *testing.T) {
	c := NewCatalog(azureEngines(), nil, DefaultModelLimit)
	for i := range maxBaseModels {
		c.bases[fmt.Sprintf("typed-%d", i)] = Model{}
	}
	if _, err := c.Deployments(context.Background(), 1, []Deployment{{Name: "prod", BaseModel: "gpt-5"}}); err != nil {
		t.Fatal(err)
	}
	if n := len(c.bases); n > maxBaseModels {
		t.Errorf("%d base-model entries kept, want at most %d", n, maxBaseModels)
	}
	if _, ok := c.bases["gpt-5"]; !ok {
		t.Error("the base model just asked for is not kept")
	}
}

// proseContract opens the JSON instructions a system prompt carries only when
// the model will not be held to the reply schema.
const proseContract = "Return ONLY a JSON object"

// An Azure call names the deployment and its base model, and the base model
// decides whether the prompt spells out the reply's shape.
func TestTranslateBatch_AzureDeploymentShapedByBaseModel(t *testing.T) {
	for _, tc := range []struct {
		baseModel string
		prose     bool
	}{{"gpt-5", false}, {"gpt-4-turbo", true}} {
		fe := azureEngines()
		fe.reply = func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
			return textReply(targetsX(segsOf(t, in), in)), nil
		}
		tr := NewEngineClient(fe, NewCatalog(fe, nil, DefaultModelLimit))
		if _, err := tr.TranslateBatch(context.Background(), TranslateConfig{
			TenantID: 1, Provider: ProviderAzure, Model: "prod-translator", BaseModel: tc.baseModel,
			APIKey: "az-key", BaseURL: "https://acme.openai.azure.com/openai",
		}, texts("hi")); err != nil {
			t.Fatalf("%s: %v", tc.baseModel, err)
		}
		r := fe.requests()[0]
		if r.provider != ProviderAzure || r.in.Model != "prod-translator" || r.in.BaseModel != tc.baseModel {
			t.Errorf("%s: request %s %s/%s, want azure with the deployment and its base model", tc.baseModel, r.provider, r.in.Model, r.in.BaseModel)
		}
		if r.key.Token != "az-key" || r.key.BaseURL != "https://acme.openai.azure.com/openai" {
			t.Errorf("%s: key = %+v, want the resource key and endpoint", tc.baseModel, r.key)
		}
		if got := strings.Contains(r.in.System, proseContract); got != tc.prose {
			t.Errorf("%s: prose contract in the prompt = %v, want %v", tc.baseModel, got, tc.prose)
		}
	}
}

// The QE/APE path shapes an Azure call the same way, and the document
// context travels and is explained.
func TestPredictBatch_AzureDeploymentShapedByBaseModel(t *testing.T) {
	fe := azureEngines()
	fe.reply = func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		return textReply(resultsReply(`{"id":"` + segsOf(t, in)[0].ID + `","approved":true,"score":90,"comment":null}`)), nil
	}
	tr := NewEngineClient(fe, NewCatalog(fe, nil, DefaultModelLimit))
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(3))
	if _, err := tr.PredictBatch(context.Background(), PredictConfig{
		TenantID: 1, Provider: ProviderAzure, Model: "prod-reviewer", BaseModel: "gpt-5",
		APIKey: "az-key", BaseURL: "https://acme.openai.azure.com/openai", Mode: ModeQE, Document: document,
	}, []PredictInput{{ID: "1", Source: "Hello", Translation: "Hallo"}}); err != nil {
		t.Fatal(err)
	}
	in := fe.requests()[0].in
	if in.Model != "prod-reviewer" || in.BaseModel != "gpt-5" {
		t.Errorf("request names %s/%s, want the deployment and its base model", in.Model, in.BaseModel)
	}
	if strings.Contains(in.System, proseContract) {
		t.Errorf("a base model that takes the schema needs no prose JSON contract:\n%s", in.System)
	}
	if in.Document == "" || !strings.Contains(in.System, `"document_context"`) {
		t.Error("the document context must travel and be explained in the system prompt")
	}
}
