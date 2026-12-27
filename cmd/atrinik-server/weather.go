package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/atrinik/server/internal/config"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/privatedir"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
)

// openSky works out the weather from now on. A world without a calendar has none, and
// then it is nil.
func openSky(ctx context.Context, places *world.World, settings config.Config, now time.Time, logger *observability.Logger) (*weather.Sky, error) {
	calendar := places.Calendar(places.Start().Plane)
	date, err := settings.World.StartDate()
	if err != nil {
		return nil, err
	}
	forced, err := settings.World.ForcedWeather()
	if err != nil {
		return nil, err
	}
	if calendar == nil {
		if date != nil || len(forced) > 0 {
			return nil, errors.New("this world has no calendar, so there is neither a date nor weather to choose")
		}
		return nil, nil
	}
	// Not by a time.Duration, which ends after 292 years.
	begins := weather.Moment((now.UnixMilli() - calendar.Began.UnixMilli()) / game.TickTime.Milliseconds())
	if date != nil {
		if date.Month > len(calendar.Months) {
			return nil, fmt.Errorf("a year of this world has only %d months", len(calendar.Months))
		}
		begins = calendar.When(*date)
		logger.Event(ctx, slog.LevelWarn, "world", "weather.date", "the calendar begins at the date of -date, which is only for trying out")
	}
	if begins < 0 {
		return nil, errors.New("the clock of this computer shows a time before the first year of the world's calendar")
	}
	for range forced {
		logger.Event(ctx, slog.LevelWarn, "world", "weather.forced", "an area has the weather of -weather all the time, which is only for trying out")
	}
	secret, err := weatherSecret(settings.StateDirectory)
	if err != nil {
		return nil, err
	}
	return weather.New(places.WeatherAreas(), secret, begins, forced)
}

// weatherSecret reads what the weather to come follows from, or makes it once. The
// caller has the lock of the state directory.
func weatherSecret(state string) (secret weather.Secret, err error) {
	directory := filepath.Join(state, "weather")
	if err := privatedir.Ensure(directory); err != nil {
		return secret, fmt.Errorf("open the directory of the weather: %w", err)
	}
	path := filepath.Join(directory, "secret")
	switch data, err := os.ReadFile(path); {
	case err == nil && len(data) == len(secret):
		return weather.Secret(data), nil
	case err == nil:
		return secret, errors.New("the secret of the weather in the state directory is damaged; without the file the server makes a new one, and the weather is another one then")
	case !errors.Is(err, fs.ErrNotExist):
		return secret, errors.New("the secret of the weather in the state directory cannot be read")
	}
	_, _ = rand.Read(secret[:]) // It never fails.
	// Under another name first, so that nothing half written gets the right one.
	err = write(path+".new", secret[:])
	if err == nil {
		err = os.Rename(path+".new", path)
	}
	if err != nil {
		return secret, errors.New("the secret of the weather cannot be written to the state directory")
	}
	return secret, nil
}

// write returns once everything is on the disk.
func write(path string, data []byte) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}
