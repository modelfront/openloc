// Package engineproviders names the providers behind a router's engines, so a
// page can show their logos: an MT engine's provider is its type, an AI
// engine's is each of its rows' providers.
package engineproviders

import (
	"slices"

	db "openloc/internal/database/sqlcgen"
)

// Engine is one provider a router may use, with the name of the engine that
// brings it.
type Engine struct {
	Provider string `json:"provider"`
	Name     string `json:"name"`
}

// Index holds the providers of one tenant's switched-on engines, by engine id.
type Index struct {
	mt map[int64]Engine
	ai map[int64][]Engine
}

// New indexes a tenant's engines. A switched-off or deleted engine has no
// providers: a router does not use it.
func New(mtEngines []db.MtEngine, aiEngines []db.AiEngine, aiRows []db.AiEngineRow) Index {
	ix := Index{mt: map[int64]Engine{}, ai: map[int64][]Engine{}}
	for _, e := range mtEngines {
		if e.Enabled && !e.DeletedAt.Valid {
			ix.mt[e.ID] = Engine{Provider: e.EngineType, Name: e.Name}
		}
	}
	names := map[int64]string{}
	for _, e := range aiEngines {
		if e.Enabled && !e.DeletedAt.Valid {
			names[e.ID] = e.Name
		}
	}
	for _, r := range aiRows {
		name, ok := names[r.EngineID]
		if !ok || r.Provider == nil || *r.Provider == "" {
			continue
		}
		ix.ai[r.EngineID] = append(ix.ai[r.EngineID], Engine{Provider: *r.Provider, Name: name})
	}
	return ix
}

// Of returns the providers of the given MT and AI engines, in that order,
// each provider once: an org may run several engines of one vendor. Never
// nil, so it encodes as a list.
func (ix Index) Of(mtIDs, aiIDs []int64) []Engine {
	out := []Engine{}
	add := func(e Engine) {
		if !slices.ContainsFunc(out, func(o Engine) bool { return o.Provider == e.Provider }) {
			out = append(out, e)
		}
	}
	for _, id := range mtIDs {
		if e, ok := ix.mt[id]; ok {
			add(e)
		}
	}
	for _, id := range aiIDs {
		for _, e := range ix.ai[id] {
			add(e)
		}
	}
	return out
}
