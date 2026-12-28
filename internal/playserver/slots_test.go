package playserver

import (
	"slices"
	"strings"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/items"
)

// The numbers of the places go to browsers as they are.
func TestPlacesAreThoseOfTheProtocol(t *testing.T) {
	t.Parallel()
	for number, name := range playv1alpha1.Slot_name {
		if number == 0 {
			continue
		}
		if own := items.SlotsFor(items.Slot(number)); !slices.Contains(own, strings.ToLower(strings.TrimPrefix(name, "SLOT_"))) {
			t.Errorf("%s is %v here", name, own)
		}
	}
	if len(playv1alpha1.Slot_name) != int(items.Socks)+1 {
		t.Error("the protocol has", len(playv1alpha1.Slot_name)-1, "places")
	}
}
