package playserver

import (
	"slices"
	"strings"
	"testing"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/trade"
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
	if len(playv1alpha1.Slot_name) != int(items.Ankles)+1 {
		t.Error("the protocol has", len(playv1alpha1.Slot_name)-1, "places")
	}
	if serviceKinds[trade.Pierce] != playv1alpha1.Service_KIND_PIERCE || refusals[items.NotPierced].reason != playv1alpha1.Refused_REASON_NOT_PIERCED {
		t.Error("browsers are not told of piercings")
	}
}
