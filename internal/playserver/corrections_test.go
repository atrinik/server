package playserver

import (
	"slices"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/observability"
)

func corrections(tiny, small, large, huge uint32) *playv1alpha1.ClientMessage {
	return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Corrections{
		Corrections: &playv1alpha1.Corrections{Tiny: tiny, Small: small, Large: large, Huge: huge}}}
}

func (harness *harness) corrected() [4]int {
	harness.Helper()
	var counts [4]int
	for index, size := range observability.CorrectionSizes {
		counts[index] = harness.metric(`atrinik_corrections_total{size="` + size + `"}`)
	}
	return counts
}

// reporting is a browser in the world that reports corrections.
func (harness *harness) reporting() *browser {
	harness.Helper()
	browser := harness.connect()
	browser.send(hello(featureWorld, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CORRECTIONS))
	if features := browser.next().GetHello().GetFeatures(); !slices.Contains(features, playv1alpha1.Feature_FEATURE_CORRECTIONS) {
		harness.Fatal(features)
	}
	return browser
}

// settle waits until the server has handled everything sent so far.
func (browser *browser) settle() {
	browser.Helper()
	sent := browser.metric(`atrinik_messages_sent_total{kind="positions"}`)
	browser.send(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Steps{
		Steps: &playv1alpha1.Steps{Last: 1, Steps: []*playv1alpha1.Step{{}}}}})
	browser.waitFor("an answer", func() bool { return browser.metric(`atrinik_messages_sent_total{kind="positions"}`) > sent })
}

func TestCorrectionsAreCounted(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	harness.server.reportsEvery = 0
	player := harness.reporting()
	player.login("one")
	player.arrives()
	player.send(corrections(40, 3, 2, 1))
	player.send(corrections(0, 0, 0, 1200))
	player.settle()
	if counts := harness.corrected(); counts != [4]int{40, 3, 2, 1201} {
		t.Error(counts)
	}
}

func TestReportsTooSoonDoNotCount(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	harness.server.reportsEvery = time.Hour
	player := harness.reporting()
	player.login("one")
	player.arrives()
	// Not even the first one, or coming back again and again would count each time.
	player.send(corrections(1, 1, 1, 1))
	player.settle() // The connection goes on.
	if counts := harness.corrected(); counts != [4]int{} {
		t.Error(counts)
	}
}

func TestCorrectionsAtTheWrongTime(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	early := harness.reporting()
	early.send(corrections(1, 0, 0, 0))
	early.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)

	unasked := harness.seeing()
	unasked.login("one")
	unasked.arrives()
	unasked.send(corrections(1, 0, 0, 0))
	unasked.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
	if counts := harness.corrected(); counts != [4]int{} {
		t.Error(counts)
	}
}
