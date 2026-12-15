package translationmemory

import (
	"cmp"
	"time"
)

// An entry's stamps are who created it and when, and who changed it last and
// when. This file holds how an import reads them from a file.

// exportedNoUser is the creationid and changeid that TMX exports of older
// OpenLoc releases carry on every entry the editor wrote. It names nobody.
const exportedNoUser = "human"

// fileUser is the person a file's creationid or changeid names: the label, or
// "" for exportedNoUser.
func fileUser(label string) string {
	if label == exportedNoUser {
		return ""
	}
	return label
}

// unitUsers is who created the entry a unit makes and who changed it last,
// from the file's people (fileUser): a unit that names only its last editor
// has no creator, and one that names only its creator has the creator as last
// editor too. A unit that names nobody is the importer's (the label of the
// user who imports, or decides on it in the review; "" for no user).
func unitUsers(u importUnit, importer string) (createdBy, updatedBy string) {
	creator, changer := fileUser(u.Creator), fileUser(u.ChangeUser)
	if creator == "" && changer == "" {
		return importer, importer
	}
	return creator, cmp.Or(changer, creator)
}

// unitDates is when the entry a unit makes was created and last changed: the
// file's creation date, else its change date, else now; and the change date,
// else the creation.
func unitDates(u importUnit, now time.Time) (createdAt, updatedAt time.Time) {
	createdAt = parseTMXDate(u.CreationDate, parseTMXDate(u.ChangeDate, now))
	return createdAt, parseTMXDate(u.ChangeDate, createdAt)
}
