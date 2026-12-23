package cms

import (
	"errors"
	"fmt"
	"testing"

	"openloc/internal/extension"
)

// A connector from the Store whose access stopped says so, for the whole
// form of a key save (no field: the token is not at fault) and in a sync's
// message, instead of a vague failure.
func TestStoreStoppedNamesTheReason(t *testing.T) {
	stopped := fmt.Errorf("check_key: %w", &extension.StoreAccessError{Msg: "Store access has stopped."})

	var ie *InputError
	if err := keyRefusal("Acme", nil, "", stopped); !errors.As(err, &ie) || ie.Field != "" || ie.Msg != "Store access has stopped." {
		t.Errorf("key refusal = %#v, want the Store's message on no field", err)
	}
	if got := userMessage(stopped, "The sync failed."); got != "Store access has stopped." {
		t.Errorf("sync message = %q, want the Store's message", got)
	}
}
