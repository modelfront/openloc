package workflow

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

// Each reader of a vendor's task sees the dates that are theirs to see.
func TestDueDates(t *testing.T) {
	ts := func(d int) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: time.Date(2026, 11, d, 12, 0, 0, 0, time.UTC), Valid: true}
	}
	none := pgtype.Timestamptz{}
	vendor, other := int64(7), int64(8)
	client, vendorOwn := ts(20), ts(18)

	for _, tc := range []struct {
		name             string
		viewer           DueDateViewer
		task             *int64
		vendorDue        pgtype.Timestamptz
		wantDue, wantOwn pgtype.Timestamptz
	}{
		{"the client", DueDateViewer{}, &vendor, vendorOwn, client, none},
		{"another vendor's manager", DueDateViewer{VendorID: other, Manager: true}, &vendor, vendorOwn, client, none},
		{"the vendor's manager", DueDateViewer{VendorID: vendor, Manager: true}, &vendor, vendorOwn, client, vendorOwn},
		{"the vendor's linguist", DueDateViewer{VendorID: vendor}, &vendor, vendorOwn, vendorOwn, none},
		{"the vendor's linguist, no vendor date", DueDateViewer{VendorID: vendor}, &vendor, none, client, none},
		{"an in-house task", DueDateViewer{VendorID: vendor, Manager: true}, nil, none, client, none},
	} {
		due, own := tc.viewer.DueDates(tc.task, client, tc.vendorDue)
		if due != tc.wantDue || own != tc.wantOwn {
			t.Errorf("%s: got %v / %v, want %v / %v", tc.name, due, own, tc.wantDue, tc.wantOwn)
		}
	}
}
