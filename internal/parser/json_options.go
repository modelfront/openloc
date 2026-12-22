package parser

import (
	"fmt"
	"regexp"
)

// JSONOptions are a JSON file's filter options.
type JSONOptions struct {
	// ExcludeKeys are regular expressions (RE2) matched against each
	// string's dotted key path, such as "@title.placeholders.count.type". A
	// string whose path one of them matches is not translated and is
	// exported as it is. ^@ leaves out the metadata of a Flutter .arb file.
	ExcludeKeys []string `json:"exclude_keys"`
}

// ValidateJSONKeyPattern checks one ExcludeKeys pattern: it compiles and does
// not match an empty key, which would leave out every string.
func ValidateJSONKeyPattern(pattern string) error {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("is not a valid regular expression: %w", err)
	}
	if re.MatchString("") {
		return fmt.Errorf("matches every key")
	}
	return nil
}

// jsonKeyFilter reports the key paths a JSON file leaves out of translation.
type jsonKeyFilter []*regexp.Regexp

func compileJSONKeyFilter(o *JSONOptions) (jsonKeyFilter, error) {
	if o == nil {
		return nil, nil
	}
	f := make(jsonKeyFilter, 0, len(o.ExcludeKeys))
	for i, p := range o.ExcludeKeys {
		if err := ValidateJSONKeyPattern(p); err != nil {
			return nil, fmt.Errorf("key pattern %d %w", i+1, err)
		}
		f = append(f, regexp.MustCompile(p))
	}
	return f, nil
}

func (f jsonKeyFilter) excluded(key string) bool {
	for _, re := range f {
		if re.MatchString(key) {
			return true
		}
	}
	return false
}
