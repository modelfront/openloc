package translationmemory

import (
	"testing"
	"time"

	"openloc/internal/tmx"
)

func TestUnitUsers(t *testing.T) {
	const importer = "Ivan Petrov <ivan@example.com>"
	for _, tc := range []struct {
		name, creator, changer  string
		wantCreated, wantUpdate string
	}{
		{"both named", "translator01", "reviewer02", "translator01", "reviewer02"},
		{"only the creator", "translator01", "", "translator01", "translator01"},
		{"only the last editor: no creator", "", "reviewer02", "", "reviewer02"},
		{"nobody: the importer", "", "", importer, importer},
		{"the marker is nobody", "human", "human", importer, importer},
		{"marker creator, named editor", "human", "reviewer02", "", "reviewer02"},
		{"named creator, marker editor", "translator01", "human", "translator01", "translator01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := importUnit{Entry: tmx.Entry{Creator: tc.creator, ChangeUser: tc.changer}}
			created, updated := unitUsers(u, importer)
			if created != tc.wantCreated || updated != tc.wantUpdate {
				t.Errorf("unitUsers = %q, %q; want %q, %q", created, updated, tc.wantCreated, tc.wantUpdate)
			}
		})
	}
}

func TestUnitDates(t *testing.T) {
	now := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	created := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	changed := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, creation, change   string
		wantCreated, wantUpdated time.Time
	}{
		{"both dates", "20250101T100000Z", "20250601T120000Z", created, changed},
		{"only the creation", "20250101T100000Z", "", created, created},
		{"only the change: created then too", "", "20250601T120000Z", changed, changed},
		{"no dates: now", "", "", now, now},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := importUnit{Entry: tmx.Entry{CreationDate: tc.creation, ChangeDate: tc.change}}
			c, upd := unitDates(u, now)
			if !c.Equal(tc.wantCreated) || !upd.Equal(tc.wantUpdated) {
				t.Errorf("unitDates = %v, %v; want %v, %v", c, upd, tc.wantCreated, tc.wantUpdated)
			}
		})
	}
}

