package tmsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/elastic/go-elasticsearch/v9/esapi"
)

// schemaVersion is the mapping below. Raise it with any change to the mapping
// or the analyzer: the server then rebuilds the index beside the live one and
// swaps it in by itself.
const schemaVersion = 3

// indexMeta is the index's _meta: the database it copies and its mapping.
// Filled is the mapping of the binary whose backfill filled the index, set
// when it swaps in: during a rolling deploy an older binary's backfill can
// fill and swap in an index the newer binary created, with documents of the
// older mapping, and leaves Filled unset.
type indexMeta struct {
	DBID   string `json:"db_id"`
	Schema int    `json:"schema"`
	Filled int    `json:"filled,omitempty"`
}

// newer reports a mapping a newer binary made: this one leaves its index
// alone, live or being built, so two binaries in a rollout never undo each
// other's rebuild.
func (m indexMeta) newer() bool { return m.Schema > schemaVersion }

// current reports a live index this binary's mapping made and filled.
func (m indexMeta) current() bool { return m.Schema == schemaVersion && m.Filled == schemaVersion }

// indexBody is a new physical index's settings and mapping.
//
// The analyzer reproduces pg_trgm's trigrams, so the index finds what the
// Go-side similarity (strdist.TrigramSimilarity) then filters and orders:
// words are runs of letters, digits and marks; each is lowercased, padded
// with two spaces before and one after, and cut into character 3-grams. One
// analyzer serves every language: a CJK or Thai run without spaces is one
// word, cut into trigrams the same way. `unique` keeps each gram once, as
// pg_trgm's sets do. Searches send the grams as terms (searchBody).
//
// source_text and target_text (the reverse lookup's field) are indexed but
// not stored: a document holds ids and language
// codes, and the rows come back from Postgres. Deletes keep their version for
// five minutes (gc_deletes), longer than any backfill batch takes, so a
// backfill never resurrects an entry deleted under it.
func indexBody(meta indexMeta, buildingAlias string) map[string]any {
	return map[string]any{
		"aliases": map[string]any{buildingAlias: map[string]any{}},
		"settings": map[string]any{
			"number_of_shards":   1,
			"number_of_replicas": 0,
			"refresh_interval":   "1s",
			"gc_deletes":         "5m",
			"analysis": map[string]any{
				"tokenizer": map[string]any{
					"tm_words": map[string]any{"type": "pattern", "pattern": wordSplitPattern},
				},
				"filter": map[string]any{
					"tm_pad":     map[string]any{"type": "pattern_replace", "pattern": "^(.*)$", "replacement": "  $1 "},
					"tm_3grams":  map[string]any{"type": "ngram", "min_gram": 3, "max_gram": 3},
					"tm_uniques": map[string]any{"type": "unique"},
				},
				"analyzer": map[string]any{
					"tm_trigram": map[string]any{
						"type":      "custom",
						"tokenizer": "tm_words",
						"filter":    []string{"lowercase", "tm_pad", "tm_3grams", "tm_uniques"},
					},
				},
			},
		},
		"mappings": map[string]any{
			"dynamic":    "strict",
			"_meta":      meta,
			"_source":    map[string]any{"excludes": []string{"source_text", "target_text"}},
			"properties": mappingProperties(),
		},
	}
}

// mappingProperties are the document fields. The mapping is strict: a
// document with a field it does not name is refused.
func mappingProperties() map[string]any {
	return map[string]any{
		"tenant_id":   map[string]any{"type": "long"},
		"tm_id":       map[string]any{"type": "long"},
		"src_base":    map[string]any{"type": "keyword"},
		"tgt_base":    map[string]any{"type": "keyword"},
		"status":      map[string]any{"type": "keyword"},
		"project_id":  map[string]any{"type": "long"},
		"source_text": map[string]any{"type": "text", "analyzer": "tm_trigram", "index_options": "docs"},
		"target_text": map[string]any{"type": "text", "analyzer": "tm_trigram", "index_options": "docs"},
		// The schemaVersion of the binary that wrote the document: during a
		// rolling deploy an older pod still writes documents without the
		// newer fields, and Check finds them by this.
		"doc_schema": map[string]any{"type": "integer"},
	}
}

// putMapping adds this binary's fields to an older index. A rebuild writes
// every change to the live index too, and its strict mapping would refuse a
// document with a field it lacks. Elasticsearch takes a new field; a changed
// one is refused, and that index then keeps its mapping.
func (c *Client) putMapping(ctx context.Context, index string) error {
	body, err := json.Marshal(map[string]any{"properties": mappingProperties()})
	if err != nil {
		return err
	}
	return c.do(ctx, adminTimeout, esapi.IndicesPutMappingRequest{Index: []string{index}, Body: bytes.NewReader(body)}, nil)
}

// wordSplitPattern splits text into words the way pg_trgm does: anything that
// is not a letter, a digit or a combining mark separates words. It must match
// strdist's trigram words.
const wordSplitPattern = `[^\p{L}\p{N}\p{M}]+`

// indexState is where the aliases point. Empty names: none.
type indexState struct {
	live, building         string
	liveMeta, buildingMeta indexMeta
	// buildingUUID is Elasticsearch's id of the building index: a name can
	// come back after its index was deleted, an id cannot.
	buildingUUID string
	// buildingSince is when the building index was created.
	buildingSince time.Time
	// all is every physical index of this alias, by name.
	all map[string]indexMeta
}

// physicalPrefix is the name every physical index of the alias starts with.
func (c *Client) physicalPrefix() string { return c.alias + "-v" }

// state reads every physical index of the alias, its _meta and its aliases,
// in one request: two reads could see an index appear between them, with
// aliases but no _meta yet, and take it for another database's.
func (c *Client) state(ctx context.Context) (indexState, error) {
	st := indexState{all: map[string]indexMeta{}}
	var indices map[string]struct {
		Aliases  map[string]json.RawMessage `json:"aliases"`
		Mappings struct {
			Meta indexMeta `json:"_meta"`
		} `json:"mappings"`
		Settings struct {
			Index struct {
				UUID    string `json:"uuid"`
				Created int64  `json:"creation_date,string"`
			} `json:"index"`
		} `json:"settings"`
	}
	req := esapi.IndicesGetRequest{Index: []string{c.physicalPrefix() + "*"}}
	if err := c.do(ctx, adminTimeout, req, &indices); err != nil {
		return st, err
	}
	for name, ix := range indices {
		st.all[name] = ix.Mappings.Meta
		if _, ok := ix.Aliases[c.alias]; ok {
			st.live, st.liveMeta = name, ix.Mappings.Meta
		}
		if _, ok := ix.Aliases[c.buildingAlias()]; ok {
			st.building, st.buildingMeta, st.buildingUUID = name, ix.Mappings.Meta, ix.Settings.Index.UUID
			st.buildingSince = time.UnixMilli(ix.Settings.Index.Created)
		}
	}
	return st, nil
}

// staleBuilding reports an index being built that this binary drops: one of
// another database, or of an older mapping (an older binary started it,
// before or during a rolling deploy). A newer mapping's is left alone.
func (st indexState) staleBuilding(dbID string) bool {
	return st.building != "" && (st.buildingMeta.DBID != dbID || st.buildingMeta.Schema < schemaVersion)
}

// nextIndexName is the next unused physical name, <alias>-v<N>.
func (st indexState) nextIndexName(prefix string) string {
	n := 0
	for name := range st.all {
		if v, err := strconv.Atoi(strings.TrimPrefix(name, prefix)); err == nil && v > n {
			n = v
		}
	}
	return prefix + strconv.Itoa(n+1)
}

// markFilled records on the index that this binary's backfill filled it. The
// _meta is replaced whole, so meta carries the rest of it.
func (c *Client) markFilled(ctx context.Context, index string, meta indexMeta) error {
	meta.Filled = schemaVersion
	body, err := json.Marshal(map[string]any{"_meta": meta})
	if err != nil {
		return err
	}
	return c.do(ctx, adminTimeout, esapi.IndicesPutMappingRequest{Index: []string{index}, Body: bytes.NewReader(body)}, nil)
}

// createBuilding creates a new physical index under the building alias, in one
// request, so no physical index ever exists without an alias while it fills.
// A replica that loses the race to create the same name gets
// resource_already_exists, which is the same outcome.
func (c *Client) createBuilding(ctx context.Context, name string, meta indexMeta) error {
	body, err := json.Marshal(indexBody(meta, c.buildingAlias()))
	if err != nil {
		return err
	}
	err = c.do(ctx, adminTimeout, esapi.IndicesCreateRequest{Index: name, Body: bytes.NewReader(body)}, nil)
	var re *ResponseError
	if errors.As(err, &re) && re.Type == "resource_already_exists_exception" {
		return nil
	}
	return err
}

// aliasAction is one entry of an atomic _aliases call.
type aliasAction map[string]map[string]string

func addAlias(index, alias string) aliasAction {
	return aliasAction{"add": {"index": index, "alias": alias}}
}

func removeAlias(index, alias string) aliasAction {
	return aliasAction{"remove": {"index": index, "alias": alias}}
}

// updateAliases applies actions atomically: searches see either the old or
// the new index, never neither.
func (c *Client) updateAliases(ctx context.Context, actions ...aliasAction) error {
	body, err := json.Marshal(map[string]any{"actions": actions})
	if err != nil {
		return err
	}
	return c.do(ctx, adminTimeout, esapi.IndicesUpdateAliasesRequest{Body: bytes.NewReader(body)}, nil)
}

// deleteIndices drops physical indices of this alias by exact name.
func (c *Client) deleteIndices(ctx context.Context, names ...string) error {
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	for _, n := range names {
		if !strings.HasPrefix(n, c.physicalPrefix()) {
			return fmt.Errorf("tmsearch: refusing to delete %q, not an index of alias %q", n, c.alias)
		}
	}
	err := c.do(ctx, adminTimeout, esapi.IndicesDeleteRequest{Index: names}, nil)
	if IsNotFound(err) {
		return nil
	}
	return err
}

// writeTargets are the physical indices a change must reach: the live one
// and, during a rebuild, the one being filled.
func (st indexState) writeTargets() []string {
	var out []string
	if st.live != "" {
		out = append(out, st.live)
	}
	if st.building != "" && st.building != st.live {
		out = append(out, st.building)
	}
	return out
}
