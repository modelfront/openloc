package parser

import (
	"regexp"
	"strconv"
	"strings"
)

// machineUnitID matches the ids CAT tools number their units with: digits,
// or a GUID. Such an id names nothing for the translator.
var machineUnitID = regexp.MustCompile(`^(\d+|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})$`)

// stringID is the unit's resource name: resname, else an id a developer
// wrote (Xcode and Angular key units by it); "" for a CAT tool's numbering.
func (tu *transUnit) stringID() string {
	if tu.resname != "" {
		return tu.resname
	}
	if machineUnitID.MatchString(tu.id) {
		return ""
	}
	return tu.id
}

// maxLength is the unit's limit in characters: its maxwidth when size-unit
// is char, else 0. XLIFF's default size-unit is the pixel, and a byte limit
// is no character count.
func (tu *transUnit) maxLength() int {
	if tu.sizeUnit != "char" {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(tu.maxWidth))
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
