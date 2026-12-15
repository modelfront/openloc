package listsort

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"openloc/internal/httputil"
)

// A page's cursor names the order it was made for and holds the last row's
// raw value of every compared column. The next page starts after those
// values, so a row that changes between two pages neither repeats nor hides
// the rest of the list.
type cursorBody struct {
	Sort   string `json:"s"`
	Values []any  `json:"v"`
}

// EncodeCursor is the cursor after row in this order; the client passes it
// back as an opaque string. A timestamptz value is Unix microseconds, the
// database's precision, so the round trip is exact.
func EncodeCursor[R any](sig string, order []Ordered[R], row R) (string, error) {
	values := make([]any, len(order))
	for i, p := range order {
		values[i] = p.Value(row)
	}
	raw, err := json.Marshal(cursorBody{Sort: sig, Values: values})
	if err != nil {
		return "", fmt.Errorf("encode list cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// DecodeCursor reads a cursor from the client into the query's values, one
// per compared column; nil is the first page. A cursor made for another
// order, or not by this server, is a client error.
func DecodeCursor[R any](raw, sig string, order []Ordered[R]) ([]any, error) {
	if raw == "" {
		return nil, nil
	}
	invalid := httputil.NewClientError("Invalid cursor. Load the list again.")
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, invalid
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var body cursorBody
	if err := dec.Decode(&body); err != nil || body.Sort != sig || len(body.Values) != len(order) {
		return nil, invalid
	}
	values := make([]any, len(order))
	for i, p := range order {
		v, ok := cursorValue(body.Values[i], p.Cast, p.Nullable)
		if !ok {
			return nil, invalid
		}
		values[i] = v
	}
	return values, nil
}

// cursorValue is one decoded value as the query parameter for its column's
// type: a time for timestamptz (sent as Unix microseconds), an int64 for
// bigint, a string for text. nil passes for text, and for the other types
// when the part is nullable.
func cursorValue(v any, cast string, nullable bool) (any, bool) {
	if v == nil {
		return nil, cast == "text" || nullable
	}
	switch cast {
	case "text":
		s, ok := v.(string)
		return s, ok
	case "bigint", "timestamptz":
		n, ok := v.(json.Number)
		if !ok {
			return nil, false
		}
		i, err := n.Int64()
		if err != nil {
			return nil, false
		}
		if cast == "timestamptz" {
			return time.UnixMicro(i), true
		}
		return i, true
	}
	return nil, false
}
