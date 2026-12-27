package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/config"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
)

func TestOpenSky(t *testing.T) {
	places, err := world.Load(t.Context(), "../../internal/world/testdata/weather.twpack")
	if err != nil {
		t.Fatal(err)
	}
	town, err := world.Load(t.Context(), "../../internal/world/testdata/town.twpack")
	if err != nil {
		t.Fatal(err)
	}
	state := t.TempDir()
	if err := os.Chmod(state, 0o700); err != nil {
		t.Fatal(err)
	}
	calendar := places.Calendar("overworld")
	now := calendar.Began.Add(100 * 24 * time.Hour)
	open := func(places *world.World, now time.Time, change func(*config.WorldConfig)) (*weather.Sky, string, error) {
		settings := config.Default()
		settings.StateDirectory = state
		if change != nil {
			change(&settings.World)
		}
		var log bytes.Buffer
		logger, err := observability.NewLogger(&log, "json")
		if err != nil {
			t.Fatal(err)
		}
		sky, err := openSky(t.Context(), places, settings, now, logger)
		return sky, log.String(), err
	}

	sky, log, err := open(places, now, nil)
	if err != nil || sky.Moment(0) != weather.Moment(100*24*3600*20) || log != "" {
		t.Fatal(sky, log, err)
	}
	path := filepath.Join(state, "weather", "secret")
	first, err := os.ReadFile(path)
	if err != nil || len(first) != 32 {
		t.Fatal(err)
	}
	sky, log, err = open(places, now, func(world *config.WorldConfig) {
		world.Date, world.Weather = "3-12-28,19:30", []string{"village,0,60,0"}
	})
	if err != nil || !strings.Contains(log, "weather.date") || !strings.Contains(log, "weather.forced") {
		t.Fatal(log, err)
	}
	if date := calendar.At(sky.Moment(0)); date.Year != 3 || date.Month != 12 || date.Day != 28 || date.Hour != 19 || date.Minute != 30 {
		t.Error(date)
	}
	if again, err := os.ReadFile(path); err != nil || !bytes.Equal(first, again) {
		t.Error("the secret does not stay", err)
	}

	// Even 400 years later time goes on.
	late, _, err := open(places, now.AddDate(400, 0, 0), nil)
	later, _, wrong := open(places, now.AddDate(400, 0, 1), nil)
	if err != nil || wrong != nil || later.Moment(0)-late.Moment(0) != 24*3600*20 {
		t.Error("the calendar stands still", err, wrong)
	}
	// A secret that cannot be written leaves nothing that looks like one.
	other := t.TempDir()
	if err := errors.Join(os.Chmod(other, 0o700), os.MkdirAll(filepath.Join(other, "weather", "secret.new"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, err := weatherSecret(other); err == nil {
		t.Error("written over a directory")
	}
	if _, err := os.Stat(filepath.Join(other, "weather", "secret")); !os.IsNotExist(err) {
		t.Error("something is there:", err)
	}

	// A world without a calendar has no weather.
	if sky, _, err := open(town, now, nil); sky != nil || err != nil {
		t.Error(sky, err)
	}
	for what, try := range map[string]func() error{
		"a clock before the first year": func() error { _, _, err := open(places, calendar.Began.Add(-time.Hour), nil); return err },
		"a date without a calendar": func() error {
			_, _, err := open(town, now, func(world *config.WorldConfig) { world.Date = "3-1-1" })
			return err
		},
		"a month too many": func() error {
			_, _, err := open(places, now, func(world *config.WorldConfig) { world.Date = "3-13-1" })
			return err
		},
		"an unknown area": func() error {
			_, _, err := open(places, now, func(world *config.WorldConfig) { world.Weather = []string{"nowhere,1,0,0"} })
			return err
		},
		"a damaged secret": func() error {
			if err := os.WriteFile(path, []byte("short"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, err := open(places, now, nil)
			return err
		},
	} {
		if err := try(); err == nil {
			t.Error("accepted:", what)
		}
	}
}
