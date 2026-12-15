package aiprompt

import (
	"context"
	"testing"
)

// baseModelSchemas answers from the base model alone: gpt-5 takes a schema,
// anything else does not.
type baseModelSchemas struct{}

func (baseModelSchemas) SchemaEnforced(_ context.Context, _ int64, _, _, baseModel string) bool {
	return baseModel == "gpt-5"
}

func (baseModelSchemas) ProviderOf(context.Context, int64, string) string { return "" }

// openAISchemas is an organization with an OpenAI key, whose list has
// gpt-4-turbo, which takes no schema, and gpt-5, which does.
type openAISchemas struct{}

func (openAISchemas) SchemaEnforced(_ context.Context, _ int64, provider, model, _ string) bool {
	return provider == "openai" && model == "gpt-5"
}

func (openAISchemas) ProviderOf(_ context.Context, _ int64, model string) string {
	if model == "gpt-4-turbo" || model == "gpt-5" {
		return "openai"
	}
	return ""
}

// A model given without its connection is looked up in the organization's
// model lists, so a model that takes no schema shows the prose contract a
// run sends.
func TestPreview_ModelWithoutProviderIsLookedUp(t *testing.T) {
	for model, want := range map[string]bool{"gpt-4-turbo": false, "gpt-5": true} {
		resp, err := Preview(context.Background(), openAISchemas{}, 1, PreviewInput{Model: model, OutStatus: true, OutText: true})
		if err != nil {
			t.Fatal(err)
		}
		if resp.SchemaEnforced != want {
			t.Errorf("%s: schema enforced = %v, want %v", model, resp.SchemaEnforced, want)
		}
	}
}

// An Azure deployment's name says nothing about its model, so the preview asks
// the model list about the base model the row's key resolves, as the run does.
func TestPreview_AzureDeploymentShapedByBaseModel(t *testing.T) {
	ctx := context.Background()
	in := PreviewInput{Provider: "azure", Model: "prod-translator", OutStatus: true, OutText: true}
	in.BaseModel = "gpt-5"
	resp, err := Preview(ctx, baseModelSchemas{}, 1, in)
	if err != nil {
		t.Fatal(err)
	}
	if !resp.SchemaEnforced || resp.OutputSchema == nil {
		t.Error("a deployment running gpt-5 takes a schema, so the preview must show it enforced")
	}
	in.BaseModel = "gpt-4"
	if resp, err = Preview(ctx, baseModelSchemas{}, 1, in); err != nil {
		t.Fatal(err)
	}
	if resp.SchemaEnforced || resp.OutputSchema != nil {
		t.Error("a deployment running gpt-4 takes no schema, so the preview must show the prose contract")
	}
}

// With no model in hand the shape follows from the mode, so the preview shows
// the schema without asking the model list.
func TestPreview_NoModelShowsSchema(t *testing.T) {
	for _, in := range []PreviewInput{
		{OutStatus: true, OutText: true},
		{Provider: "openai", OutStatus: true, OutText: true},
	} {
		resp, err := Preview(context.Background(), nil, 1, in)
		if err != nil {
			t.Fatal(err)
		}
		if !resp.SchemaEnforced || resp.OutputSchema == nil {
			t.Errorf("provider %q with no model: the preview must show the schema enforced", in.Provider)
		}
	}
}
