package playserver

import (
	"slices"
	"strings"
	"testing"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/server/internal/observability"
)

const (
	featureWalking     = playv1alpha1.Feature_FEATURE_WALKING
	featureCorrections = playv1alpha1.Feature_FEATURE_CORRECTIONS
	reportsRefused     = `atrinik_limits_reached_total{limit="corrections"}`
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

// offering is a browser with these features, and those that the server took.
func (harness *harness) offering(features ...playv1alpha1.Feature) (*browser, []playv1alpha1.Feature) {
	harness.Helper()
	browser := harness.connect()
	browser.send(hello(features...))
	browser.leavesOutLists, browser.plays = true, true
	return browser, browser.next().GetHello().GetFeatures()
}

// reporting is a browser in the world that reports corrections.
func (harness *harness) reporting() *browser {
	harness.Helper()
	browser, features := harness.offering(featureWorld, featureWalking, featureCorrections)
	if !slices.Contains(features, featureCorrections) {
		harness.Fatal(features)
	}
	browser.login("one")
	browser.arrives()
	return browser
}

func TestCorrectionsAreCounted(t *testing.T) { bothWays(t, testCorrectionsAreCounted) }
func testCorrectionsAreCounted(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	harness.server.reportsEvery = 0
	player := harness.reporting()
	player.send(corrections(40, 3, 2, 1))
	player.send(corrections(0, 0, 0, 1200))
	harness.waitFor("both are counted", func() bool { return harness.corrected() == [4]int{40, 3, 2, 1201} })
}

func TestReportsTooSoonDoNotCount(t *testing.T) { bothWays(t, testReportsTooSoonDoNotCount) }
func testReportsTooSoonDoNotCount(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	player := harness.reporting()
	// Not even the first one, or coming back again and again would count each time.
	// The connection goes on after it.
	player.send(corrections(1, 1, 1, 1))
	player.send(corrections(1, 1, 1, 1))
	harness.waitFor("both are refused", func() bool { return harness.metric(reportsRefused) == 2 })
	if counts := harness.corrected(); counts != [4]int{} {
		t.Error(counts)
	}
}

func TestOneReportCountsInAWhile(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	arrived := time.Now()
	connection := &connection{server: harness.server, reported: arrived}
	for _, step := range []struct {
		after          time.Duration
		count, refused int
	}{
		{30*time.Second - 1, 0, 1},
		{30 * time.Second, 1, 1}, // A refused one did not start the time again.
		{30*time.Second + 1, 1, 2},
		{60*time.Second - 1, 1, 3},
		{60 * time.Second, 2, 3},
	} {
		connection.countCorrections(corrections(1, 0, 0, 0).GetCorrections(), arrived.Add(step.after))
		if count, refused := harness.corrected()[0], harness.metric(reportsRefused); count != step.count || refused != step.refused {
			t.Error(step, count, refused)
		}
	}
}

func TestCorrectionsAtTheWrongTime(t *testing.T) { bothWays(t, testCorrectionsAtTheWrongTime) }
func testCorrectionsAtTheWrongTime(t *testing.T, way string) {
	harness := start(t, nil).over(way)
	harness.server.reportsEvery = 0
	early, _ := harness.offering(featureWorld, featureWalking, featureCorrections)
	early.send(corrections(1, 0, 0, 0))
	early.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)

	for _, offered := range [][]playv1alpha1.Feature{
		{featureWorld, featureWalking},
		{featureWorld, featureCorrections}, // It foresees nothing that could be corrected.
	} {
		unasked, features := harness.offering(offered...)
		if slices.Contains(features, featureCorrections) {
			t.Error(features)
		}
		unasked.login("one")
		unasked.arrives()
		unasked.send(corrections(1, 0, 0, 0))
		unasked.goodbye(playv1alpha1.Goodbye_REASON_BAD_MESSAGE)
	}
	if counts := harness.corrected(); counts != [4]int{} {
		t.Error(counts)
	}
}

// A size that has not come up yet is 0, not missing, so that the first one shows.
func TestCorrectionsStartAtZero(t *testing.T) {
	t.Parallel()
	harness := start(t, nil)
	text, err := harness.server.options.Metrics.OpenMetrics(1 << 18)
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range observability.CorrectionSizes {
		if line := `atrinik_corrections_total{size="` + size + `"} 0`; !strings.Contains(string(text), line+"\n") {
			t.Error("missing:", line)
		}
	}
}
