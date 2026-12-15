package extsign

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"
)

// Limits caps what ReadFiles unpacks, whatever the zip headers claim.
type Limits struct {
	PerFile int64
	Total   int64
}

// ReadFiles unpacks every entry of a zip. Duplicate names are refused, so
// the digest and the host always see the same bytes for a name.
func ReadFiles(data []byte, lim Limits) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("the file is not a zip")
	}
	files := make(map[string][]byte, len(zr.File))
	var total int64
	for _, f := range zr.File {
		if _, dup := files[f.Name]; dup {
			return nil, fmt.Errorf("the zip holds %s twice", f.Name)
		}
		b, err := readEntry(f, lim.PerFile)
		if err != nil {
			return nil, err
		}
		total += int64(len(b))
		if total > lim.Total {
			return nil, fmt.Errorf("the zip unpacks to more than %d MB", lim.Total>>20)
		}
		files[f.Name] = b
	}
	return files, nil
}

func readEntry(f *zip.File, limit int64) ([]byte, error) {
	if f.UncompressedSize64 > uint64(limit) {
		return nil, fmt.Errorf("%s is too large", f.Name)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.Name, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", f.Name, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is too large", f.Name)
	}
	return b, nil
}

// WriteZip writes files plus signature.json (replacing any already there)
// as a zip with sorted entries and fixed times, so the same input gives the
// same bytes.
func WriteZip(files map[string][]byte, sig Signature) ([]byte, error) {
	raw, err := json.MarshalIndent(sig, "", "  ")
	if err != nil {
		return nil, err
	}
	all := make(map[string][]byte, len(files)+1)
	for k, v := range files {
		all[k] = v
	}
	all[SignatureFile] = append(raw, '\n')
	names := make([]string, 0, len(all))
	for k := range all {
		names = append(names, k)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	epoch := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range names {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: epoch})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(all[name]); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ReadSignature returns the parsed signature.json of files, or nil.
func ReadSignature(files map[string][]byte) (*Signature, error) {
	raw, ok := files[SignatureFile]
	if !ok {
		return nil, nil
	}
	var sig Signature
	if err := json.Unmarshal(raw, &sig); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON", SignatureFile)
	}
	return &sig, nil
}
