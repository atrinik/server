package items

import "testing"

func TestOnlyScrollsCallTheWeather(t *testing.T) {
	for kind, calls := range map[string]string{"potion": "rain", "scroll": "hail"} {
		if _, err := NewCatalog(map[string]Definition{"i": {All: Fields{"kind": kind, "group": "magic", "calls_weather": calls}}}, nil, nil); err == nil {
			t.Error(kind, calls)
		}
	}
	if _, err := NewCatalog(map[string]Definition{"i": {All: Fields{"kind": "scroll", "group": "magic", "calls_weather": "rain"}}}, nil, nil); err != nil {
		t.Error(err)
	}
}
