package mcp

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectarchive"
)

// A write tool whose input names a project, a file, a job, a segment or a
// filtered view is refused while that project is archived, as the app's
// routes refuse it. The target is read from the input's id fields by their
// JSON names, so a write tool added later is covered without opting in. toolSpec.archivedOpen keeps
// a write open on an archived project.

// toolErrCodeArchived is the audit code of a call refused on an archived
// project.
const toolErrCodeArchived = projectarchive.Code

// archiveIDFields are the JSON names of the id fields that reach a project,
// and where each one goes in the target.
var archiveIDFields = map[string]func(*projectarchive.Target, ...int64){
	"project_id":     func(t *projectarchive.Target, ids ...int64) { t.ProjectIDs = append(t.ProjectIDs, ids...) },
	"file_id":        func(t *projectarchive.Target, ids ...int64) { t.FileIDs = append(t.FileIDs, ids...) },
	"job_id":         func(t *projectarchive.Target, ids ...int64) { t.JobIDs = append(t.JobIDs, ids...) },
	"job_ids":        func(t *projectarchive.Target, ids ...int64) { t.JobIDs = append(t.JobIDs, ids...) },
	"translation_id": func(t *projectarchive.Target, ids ...int64) { t.TranslationIDs = append(t.TranslationIDs, ids...) },
	"view_id":        func(t *projectarchive.Target, ids ...int64) { t.ViewIDs = append(t.ViewIDs, ids...) },
}

// archiveField is one id field of a tool's input.
type archiveField struct {
	index []int
	add   func(*projectarchive.Target, ...int64)
}

var (
	int64Type      = reflect.TypeFor[int64]()
	int64PtrType   = reflect.TypeFor[*int64]()
	int64SliceType = reflect.TypeFor[[]int64]()
)

// archiveFieldsOf lists the id fields of In that reach a project. It panics
// on such a field of a type it cannot read, so the server never starts with a
// write tool the check would skip.
func archiveFieldsOf[In any](tool string) []archiveField {
	t := reflect.TypeFor[In]()
	if t.Kind() != reflect.Struct {
		return nil
	}
	var out []archiveField
	for _, f := range reflect.VisibleFields(t) {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		add, ok := archiveIDFields[name]
		if !ok || !f.IsExported() {
			continue
		}
		if f.Type != int64Type && f.Type != int64PtrType && f.Type != int64SliceType {
			panic("mcp: tool " + tool + " has a " + name + " of type " + f.Type.String())
		}
		out = append(out, archiveField{index: f.Index, add: add})
	}
	return out
}

// archiveTarget reads the ids of fields from in.
func archiveTarget(fields []archiveField, in any) projectarchive.Target {
	var t projectarchive.Target
	v := reflect.ValueOf(in)
	for _, f := range fields {
		fv, err := v.FieldByIndexErr(f.index)
		if err != nil {
			continue
		}
		switch x := fv.Interface().(type) {
		case int64:
			if x != 0 {
				f.add(&t, x)
			}
		case *int64:
			if x != nil {
				f.add(&t, *x)
			}
		case []int64:
			f.add(&t, x...)
		}
	}
	return t
}

// CheckArchived refuses a write to an archived project of the caller's
// organization with projectarchive.ErrArchived. A caller the tool would not
// let reach the target (an unassigned linguist) gets errNotFound instead, so
// the archive state tells them nothing.
func (b *directBackend) CheckArchived(ctx context.Context, t projectarchive.Target) error {
	tenantID, _ := scope(ctx)
	err := projectarchive.Check(ctx, b.q, tenantID, t)
	if !errors.Is(err, projectarchive.ErrArchived) {
		return err
	}
	ok, aerr := b.mayReach(ctx, t)
	if aerr != nil {
		return fmt.Errorf("check access to an archived target: %w", aerr)
	}
	if !ok {
		return errNotFound
	}
	return err
}

// mayReach runs the linguist assignment gate of the job and translation
// helpers on every file, job and segment of t. Project ids need no check:
// the tools that take one are manager tools.
func (b *directBackend) mayReach(ctx context.Context, t projectarchive.Target) (bool, error) {
	checks := []struct {
		ids []int64
		may func(context.Context, db.Querier, int64) (bool, error)
	}{
		{t.FileIDs, auth.LinguistMayAccessFile},
		{t.JobIDs, auth.LinguistMayAccessJob},
		{t.TranslationIDs, auth.LinguistMayAccessTranslation},
	}
	for _, c := range checks {
		for _, id := range c.ids {
			if ok, err := c.may(ctx, b.q, id); err != nil || !ok {
				return false, err
			}
		}
	}
	return true, nil
}
