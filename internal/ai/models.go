package ai

// Model is a selectable provider model. ID is the provider's API model id;
// Label is the human name shown in the dropdown; Params is the settings the
// model takes, then the batch limits. The integration of the vendor lists the
// models with their parameters (catalog.go).
type Model struct {
	ID     string     `json:"id"`
	Label  string     `json:"label"`
	Params []ParamDef `json:"params"`

	// structured says the model holds its reply to a JSON schema, so the
	// prompt leaves out the prose that describes the same shape.
	structured bool
	// deprecated is a model the vendor retires: not offered, still valid.
	deprecated bool
}
