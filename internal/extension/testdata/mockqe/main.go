//go:build wasip1

// Command mockqe is a test extension. With no base_url it decides locally:
// a target containing "BAD" is rejected, "FIXME" is post-edited to "fixed"
// and approved, anything else is approved; a target "PRINT:<text>" writes
// the text to stdout and stderr, and "ERROR:<text>" fails with the text.
// With a base_url it forwards the rows to {base_url}/predict?token=… with
// the license key in X-License-Key and returns the server's answer.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"openloc/pkg/extsdk"
)

func main() {}

//go:wasmexport predict
func predict() int32 { return extsdk.Handle(runPredict) }

//go:wasmexport check_key
func checkKey() int32 { return extsdk.Handle(runCheckKey) }

func runPredict(in extsdk.PredictRequest) (extsdk.PredictResponse, error) {
	if base := in.Context.Settings[extsdk.SettingBaseURL]; base != "" {
		return remote(base, in)
	}
	out := extsdk.PredictResponse{Rows: make([]extsdk.PredictResult, 0, len(in.Rows))}
	for _, r := range in.Rows {
		if err := special(r.Target); err != nil {
			return out, err
		}
		res := extsdk.PredictResult{ID: r.ID, Approved: !strings.Contains(r.Target, "BAD")}
		if strings.Contains(r.Target, "FIXME") {
			pe := strings.ReplaceAll(r.Target, "FIXME", "fixed")
			ok := true
			res.Postedit, res.PosteditApproved = &pe, &ok
		}
		out.Rows = append(out.Rows, res)
	}
	return out, nil
}

// special runs the PRINT and ERROR targets.
func special(target string) error {
	if text, ok := strings.CutPrefix(target, "PRINT:"); ok {
		fmt.Fprintln(os.Stdout, "out "+text)
		fmt.Fprintln(os.Stderr, "err "+text)
	}
	if text, ok := strings.CutPrefix(target, "ERROR:"); ok {
		return errors.New(text)
	}
	return nil
}

func remote(base string, in extsdk.PredictRequest) (extsdk.PredictResponse, error) {
	var out extsdk.PredictResponse
	body, err := json.Marshal(in.Rows)
	if err != nil {
		return out, err
	}
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method:  "POST",
		URL:     base + "/predict?token=" + extsdk.SecretPlaceholder,
		Headers: map[string]string{"Content-Type": "application/json", "X-License-Key": extsdk.LicenseKeyPlaceholder},
		Body:    body,
	})
	if err != nil {
		return out, err
	}
	if resp.Status != 200 {
		return out, fmt.Errorf("predict: status %d", resp.Status)
	}
	return out, json.Unmarshal(resp.Body, &out)
}

func runCheckKey(in extsdk.CheckKeyRequest) (struct{}, error) {
	base := in.Context.Settings[extsdk.SettingBaseURL]
	if base == "" {
		return struct{}{}, nil
	}
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method: "GET", URL: base + "/check?token=" + extsdk.SecretPlaceholder,
		Headers: map[string]string{"X-License-Key": extsdk.LicenseKeyPlaceholder},
	})
	if err != nil {
		return struct{}{}, err
	}
	if resp.Status != 200 {
		return struct{}{}, errors.New("the token was rejected")
	}
	return struct{}{}, nil
}
