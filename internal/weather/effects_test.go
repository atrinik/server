package weather

import "testing"

func TestSight(t *testing.T) {
	for _, test := range []struct {
		here Here
		want int64
	}{
		{Here{}, 18}, {Here{Fog: 40}, 18}, {Here{Fog: 46}, 18}, {Here{Fog: 47}, 17}, {Here{Fog: 60}, 15}, {Here{Fog: 80}, 12}, {Here{Fog: 100}, 9},
		{Here{Rain: 74}, 18}, {Here{Rain: 80}, 15}, {Here{Snow: 100}, 12}, {Here{Snow: 100, Fog: 100}, 9}, {Here{Snow: 100, Fog: 60}, 12},
	} {
		if got := test.here.Sight(); got != test.want {
			t.Errorf("%+v: %d tiles, not %d", test.here, got, test.want)
		}
	}
}

func TestSnowSteps(t *testing.T) {
	for depth, want := range map[int64][5]int{ // on bare ground, soil, a road and old snow
		0: {0, 0, 0, 2}, 29_999: {0, 0, 0, 2}, 30_000: {0, 2, 0, 2}, 59_999: {0, 2, 0, 2}, 60_000: {0, 3, 2, 3}, 84_999: {0, 3, 2, 3},
		85_000: {0, 5, 2, 5}, MostGround: {0, 5, 2, 5},
	} {
		here := Here{Depth: depth}
		for floor := Bare; floor <= Snowy; floor++ {
			if got := here.SnowSteps(floor); got != want[floor] {
				t.Errorf("%d deep on floor %d: %d steps, not %d", depth, floor, got, want[floor])
			}
		}
	}
}

func TestChill(t *testing.T) {
	for _, test := range []struct {
		here    Here
		warmth  int64
		goal    int
		seconds float64
	}{
		{Here{Degrees: 0}, 0, 0, 5}, {Here{Degrees: -1}, 0, 10, 5}, {Here{Degrees: -7}, 8, 0, 5},
		// The examples of decision 0010: a new character in Brynknot's coldest night with
		// snow, and warm clothes in the mountains, both without a storm and in one.
		{Here{Degrees: -7, Snow: 60}, 8, 40, 5}, {Here{Degrees: -29, Snow: 60}, 30, 40, 5},
		{Here{Degrees: -7, Snow: 75}, 8, 100, 2.5}, {Here{Degrees: -29, Snow: 80}, 30, 100, 2.5},
		{Here{Degrees: 2, Rain: 20}, 0, 30, 5}, {Here{Degrees: 2, Rain: 19}, 0, 0, 5}, {Here{Degrees: 2, Rain: 100}, 0, 30, 5}, {Here{Degrees: -40}, 0, 100, 5},
	} {
		if goal, seconds := test.here.Chill(test.warmth); goal != test.goal || seconds != test.seconds {
			t.Errorf("%+v with %d: %d in steps of %v s", test.here, test.warmth, goal, seconds)
		}
	}
}

func TestHarm(t *testing.T) {
	for _, test := range []struct {
		here Here
		want [3]int64
	}{
		{Here{Rain: 29, Snow: 29}, [3]int64{}}, {Here{Rain: 30}, [3]int64{-6, 0, 3}}, {Here{Rain: 100}, [3]int64{-20, 0, 10}},
		{Here{Snow: 30}, [3]int64{-3, 3, 0}}, {Here{Snow: 100}, [3]int64{-10, 10, 0}},
	} {
		if fire, frost, lightning := test.here.Harm(); [3]int64{fire, frost, lightning} != test.want || test.here.PutsOutFlames() != (test.here.Rain >= 30) {
			t.Errorf("%+v: %d %d %d", test.here, fire, frost, lightning)
		}
	}
}
