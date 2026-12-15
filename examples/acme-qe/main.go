//go:build wasip1

package main

import (
	"encoding/json"
	"fmt"

	"openloc/pkg/extsdk"
)

func main() {}

const api = "https://api.acme.example.com/v1"

//go:wasmexport predict
func predict() int32 { return extsdk.Handle(runPredict) }

//go:wasmexport check_key
func checkKey() int32 { return extsdk.Handle(runCheckKey) }

type acmeRow struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
}

type acmeVerdict struct {
	ID       string  `json:"id"`
	Score    int     `json:"score"`
	Postedit *string `json:"postedit"`
}

func runPredict(in extsdk.PredictRequest) (extsdk.PredictResponse, error) {
	var out extsdk.PredictResponse
	rows := make([]acmeRow, len(in.Rows))
	for i, r := range in.Rows {
		rows[i] = acmeRow{r.ID, r.Source, r.Target}
	}
	body, err := json.Marshal(map[string]any{
		"source_lang": in.Context.SourceLang,
		"target_lang": in.Context.TargetLang,
		"rows":        rows,
	})
	if err != nil {
		return out, err
	}
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method: "POST",
		URL:    api + "/score",
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + extsdk.SecretPlaceholder,
		},
		Body: body,
	})
	if err != nil {
		return out, err
	}
	if err := vendorError(resp); err != nil {
		return out, err
	}
	var verdicts []acmeVerdict
	if err := json.Unmarshal(resp.Body, &verdicts); err != nil {
		return out, err
	}
	for _, v := range verdicts {
		score := v.Score
		res := extsdk.PredictResult{ID: v.ID, Approved: score >= 90, Score: &score}
		if v.Postedit != nil {
			ok := false // a post-edit goes to a person
			res.Postedit, res.PosteditApproved = v.Postedit, &ok
		}
		out.Rows = append(out.Rows, res)
	}
	return out, nil
}

func runCheckKey(extsdk.CheckKeyRequest) (struct{}, error) {
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method:  "GET",
		URL:     api + "/account",
		Headers: map[string]string{"Authorization": "Bearer " + extsdk.SecretPlaceholder},
	})
	if err != nil {
		return struct{}{}, err
	}
	return struct{}{}, vendorError(resp)
}

// vendorError turns a vendor status into an error kind.
func vendorError(resp extsdk.HTTPResponse) error {
	switch {
	case resp.Status == 200:
		return nil
	case resp.Status == 401 || resp.Status == 403:
		return &extsdk.Error{Kind: extsdk.ErrorAuth, Message: "Acme refused the API key"}
	case resp.Status == 429:
		return &extsdk.Error{Kind: extsdk.ErrorRateLimit, Message: "Acme rate limit"}
	}
	return &extsdk.Error{Kind: extsdk.ErrorProvider, Message: fmt.Sprintf("Acme answered %d", resp.Status)}
}
