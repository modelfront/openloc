package ai

import (
	"encoding/json"
	"openloc/internal/segmentprompt"
	"strings"

	"openloc/internal/langcode"
)

// Prompt assembly, exposed for preview. What a run sends the model is the
// tenant's instruction text plus a platform-owned suffix — the batched output
// contract. One implementation: the UI reads this one rather than deriving its
// own copy of the appended half.

// The tokens a system prompt may carry, substituted into the instruction text
// at send time; everything else in a system prompt is sent verbatim. What the
// job is (its languages, project and file) is named by the instruction and
// nowhere else, so the author can see and reword it.
//
// Per-segment context travels in the segment body instead, where it is chosen
// with checkboxes. Mirrored by PROMPT_TOKENS in web/src/lib/tiptap-language-token.ts.
const (
	TokenSourceLang         = "<source_lang>"
	TokenTargetLang         = "<target_lang>"
	TokenProjectName        = "<project_name>"
	TokenProjectDescription = "<project_description>"
	TokenFileName           = "<file_name>"
	TokenCustomer           = "<customer>"
	TokenDomain             = "<domain>"
	TokenLabels             = "<labels>"
)

// tokenLabelsAlias is an earlier spelling of TokenLabels. It still resolves,
// so a prompt that carries it (an API or MCP write, or a row the rename
// migration has not reached yet) gets the labels rather than a literal token.
// The editor never offers it.
const tokenLabelsAlias = "<project_labels>"

// PromptVars are the job's values for the project and file tokens. An empty
// value renders as nothing: a prompt that says "Project: <project_name>" on a
// project without a name reads "Project: ", which the author can see in the
// preview, rather than a literal token the model would try to interpret.
type PromptVars struct {
	ProjectName        string
	ProjectDescription string
	FileName           string
	Customer           string
	Domain             string
	// Labels is the project's labels, one "Name: value" line each.
	Labels string
}

// PreviewVars stand in for a job in the prompt preview, so the author sees
// where each value lands.
var PreviewVars = PromptVars{
	ProjectName:        TokenProjectName,
	ProjectDescription: TokenProjectDescription,
	FileName:           TokenFileName,
	Customer:           TokenCustomer,
	Domain:             TokenDomain,
	Labels:             TokenLabels,
}

// substituteVariables resolves every token against the job. Languages are
// named rather than spelled as codes: "Austrian German (de-AT)" (see
// langcode.Label for why both halves go).
//
// A language code the label cannot name passes through untouched, which is
// also what makes this safe for the preview: with no job in hand the caller
// passes the token markers as the values, and they come out unchanged.
func substituteVariables(text, sourceLang, targetLang string, v PromptVars) string {
	return strings.NewReplacer(
		TokenSourceLang, langcode.Label(sourceLang),
		TokenTargetLang, langcode.Label(targetLang),
		TokenProjectName, v.ProjectName,
		TokenProjectDescription, v.ProjectDescription,
		TokenFileName, v.FileName,
		TokenCustomer, v.Customer,
		TokenDomain, v.Domain,
		TokenLabels, v.Labels,
		tokenLabelsAlias, v.Labels,
	).Replace(text)
}

// Output modes. A prompt's mode is stored as four output flags and derived by
// aiprompt.Mode; these are the slugs that derivation yields.
const (
	ModeMT    = "mt"
	ModeQE    = "qe"
	ModeAPE   = "ape"
	ModeQEAPE = "qe_ape"
	// ModeComment advises only: the model returns a comment per segment and
	// never a verdict, a score or a corrected translation.
	ModeComment = "comment"
)

// PromptPreview is one prompt, resolved the way a run would resolve it.
type PromptPreview struct {
	OutputFormat string `json:"output_format"`
	// Instruction is the tenant's own text (or the built-in stand-in when the
	// prompt is empty) — the editable half.
	Instruction string `json:"instruction"`
	// Appended is the platform-owned half, read-only for the tenant.
	Appended string `json:"appended"`
	// SystemPrompt is Instruction + Appended: the exact string that goes on the
	// wire as the system message.
	SystemPrompt string `json:"system_prompt"`
}

// AssemblePrompt resolves a prompt draft for the given mode and language pair.
// An unknown mode is treated as QE+APE, which is what an LLM engine row with a
// non-MT prompt runs (see aiprompt.Mode).
//
// sourceLang/targetLang are codes, resolved into names by substituteLanguages.
// A caller with no concrete job in hand passes the `<source_lang>` /
// `<target_lang>` markers instead and gets a readable shape back.
//
// schemaEnforced decides how much of the output contract the suffix still
// spells out — a model the provider will hold to a JSON schema is not told the
// shape twice; only a model known to take no schema gets the long form.
func AssemblePrompt(mode, promptText, sourceLang, targetLang string, schemaEnforced bool) PromptPreview {
	return AssemblePromptWithContext(mode, promptText, sourceLang, targetLang, schemaEnforced, nil, "")
}

// AssemblePromptWithContext is AssemblePrompt for a prompt whose per-segment
// context and document context are known. The segment context decides the
// body PreviewContext renders, not the appended contract — that is shape
// only; a document context adds the line that explains its message.
//
// The project and file tokens keep their marker form: a prompt is reused
// across projects, so there is no one value to show.
func AssemblePromptWithContext(mode, promptText, sourceLang, targetLang string, schemaEnforced bool, segmentContext []string, documentMode string) PromptPreview {
	var instruction string
	var formats promptFormats
	doc := Document{Mode: documentMode}
	if mode == ModeMT {
		cfg := TranslateConfig{
			SchemaEnforced: schemaEnforced,
			PromptText:     promptText, SourceLang: sourceLang, TargetLang: targetLang,
			SegmentContext: segmentContext,
			Vars:           PreviewVars, Document: doc,
		}
		instruction, formats = translateInstruction(cfg), translateFormats(cfg)
	} else {
		cfg := PredictConfig{
			SchemaEnforced: schemaEnforced,
			PromptText:     promptText, SourceLang: sourceLang, TargetLang: targetLang,
			SegmentContext: segmentContext,
			Mode:           mode,
			Vars:           PreviewVars, Document: doc,
		}
		instruction, formats = predictInstruction(cfg), predictFormats(cfg)
	}
	appended := formats.OutputFormat
	return PromptPreview{
		OutputFormat: formats.OutputFormat,
		Instruction:  instruction,
		Appended:     appended,
		SystemPrompt: instruction + appended,
	}
}

// PreviewContext uses the runtime context builder and batch envelope with example values.
func PreviewContext(mode string, keys []string) (json.RawMessage, error) {
	content := segmentprompt.Build(segmentprompt.FieldsFor(mode, keys), segmentprompt.Values{
		SourceText: "<source text>", TargetText: "<target text>",
		TMMatches: []segmentprompt.TMMatch{{Source: "<TM source>", Target: "<TM target>", Score: 85}},
		Terms: []segmentprompt.Term{{
			Source: "<source term>", Target: "<target term>", Status: "approved",
			Definition: "<definition>", Domain: "<domain>", Notes: "<notes>",
		}},
		QAFindings: []segmentprompt.QAFinding{{Check: "<check>", Severity: "<severity>", Message: "<message>"}},
	})
	body, err := batchUserMessage([]batchItem{{ID: "1", Content: content}})
	return json.RawMessage(body), err
}
