// Package config owns typed, bounded startup configuration.
package config

import (
	"errors"
	"net"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

const (
	maxQueueCapacity   = 65_536
	maxCommandsPerTick = 4_096
)

// artRelease also allows none.
var artRelease = regexp.MustCompile(`^(v[0-9]{1,9}\.[0-9]{1,9}\.[0-9]{1,9})?$`)

// Config is validated in full before any service starts.
type Config struct {
	ListenAddress   string        `json:"listen_address"`
	StateDirectory  string        `json:"state_directory"`
	LogFormat       string        `json:"log_format"`
	QueueCapacity   int           `json:"queue_capacity"`
	CommandsPerTick int           `json:"commands_per_tick"`
	ShutdownTimeout time.Duration `json:"shutdown_timeout"`
	AdminToken      string        `json:"-"`
	Play            PlayConfig    `json:"play"`
	World           WorldConfig   `json:"world"`
	Hosting         HostingConfig `json:"hosting"`
}

// WorldConfig names the world and the art that belongs to it.
type WorldConfig struct {
	// Pack is the file with the compiled world. It is only read.
	Pack string `json:"pack"`
	// ArtRelease is the release of atrinik/content that the pack was made
	// from. Pages compare it with that of their pictures.
	ArtRelease string `json:"art_release"`
	// Start is the tile where new characters begin, or empty for the ship at the
	// Deserted Island, or Brynknot in a world without it:
	// the plane, the level, x and y, with commas between them.
	Start string `json:"start"`
}

// StartTile reads Start. Without one it returns nil.
func (configuration WorldConfig) StartTile() (*twpiece.Tile, error) {
	if configuration.Start == "" {
		return nil, nil
	}
	parts := strings.Split(configuration.Start, ",")
	var numbers [3]int64
	isGood := len(parts) == 1+len(numbers) && parts[0] != ""
	for index := 0; isGood && index < len(numbers); index++ {
		var err error
		numbers[index], err = strconv.ParseInt(parts[index+1], 10, 32)
		isGood = err == nil
	}
	if !isGood {
		return nil, errors.New("the start must be a plane, a level and a tile, such as overworld,0,36,1651")
	}
	return &twpiece.Tile{Plane: parts[0], Layer: int32(numbers[0]), X: numbers[1], Y: numbers[2]}, nil
}

// RedactedConfig is safe for logs and operator output.
type RedactedConfig struct {
	ListenAddress   string        `json:"listen_address"`
	StateDirectory  string        `json:"state_directory"`
	LogFormat       string        `json:"log_format"`
	QueueCapacity   int           `json:"queue_capacity"`
	CommandsPerTick int           `json:"commands_per_tick"`
	ShutdownTimeout string        `json:"shutdown_timeout"`
	AdminToken      string        `json:"admin_token"`
	Play            PlayConfig    `json:"play"`
	World           WorldConfig   `json:"world"`
	Hosting         HostingConfig `json:"hosting"`
}

// Default returns conservative development defaults. Operators set the state
// directory for their deployment with -state.
func Default() Config {
	return Config{
		ListenAddress:   "127.0.0.1:13327",
		Hosting:         HostingConfig{WebTransport: true},
		StateDirectory:  "state",
		LogFormat:       "json",
		QueueCapacity:   1_024,
		CommandsPerTick: 256,
		ShutdownTimeout: 10 * time.Second,
		Play:            defaultPlay(),
	}
}

// Validate checks every field without touching the filesystem or network.
func (configuration Config) Validate() error {
	host, port, err := net.SplitHostPort(configuration.ListenAddress)
	portNumber, portErr := strconv.Atoi(port)
	if err != nil || host == "" || strings.TrimSpace(host) != host || portErr != nil || portNumber < 1 || portNumber > 65_535 {
		return errors.New("listen address must contain a host and port")
	}
	if err := configuration.Hosting.validate(configuration.ListenAddress, configuration.Play.AllowedOrigins); err != nil {
		return err
	}
	if configuration.StateDirectory == "" || len(configuration.StateDirectory) > 4_096 || strings.ContainsRune(configuration.StateDirectory, 0) || isPortableAbsolute(configuration.StateDirectory) || hasParentSegment(configuration.StateDirectory) {
		return errors.New("state directory must be a relative operator-owned path without traversal")
	}
	if configuration.LogFormat != "json" && configuration.LogFormat != "human" {
		return errors.New("log format must be json or human")
	}
	if configuration.QueueCapacity < 1 || configuration.QueueCapacity > maxQueueCapacity {
		return errors.New("queue capacity is outside supported bounds")
	}
	if configuration.CommandsPerTick < 1 || configuration.CommandsPerTick > maxCommandsPerTick || configuration.CommandsPerTick > configuration.QueueCapacity {
		return errors.New("commands per tick is outside supported bounds")
	}
	if configuration.ShutdownTimeout <= 0 || configuration.ShutdownTimeout > time.Minute {
		return errors.New("shutdown timeout is outside supported bounds")
	}
	if configuration.AdminToken != "" && (len(configuration.AdminToken) < 32 || len(configuration.AdminToken) > 4_096) {
		return errors.New("admin token is outside supported bounds")
	}
	world := configuration.World
	if len(world.Pack) > 4_096 || strings.ContainsRune(world.Pack, 0) {
		return errors.New("the path of the world pack is not usable")
	}
	if !artRelease.MatchString(world.ArtRelease) {
		return errors.New("the art release must look like v1.2.3")
	}
	if _, err := world.StartTile(); err != nil {
		return err
	}
	return configuration.Play.validate()
}

func isPortableAbsolute(path string) bool {
	if filepath.IsAbs(path) || strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\`) {
		return true
	}
	return len(path) >= 2 && ((path[0] >= 'A' && path[0] <= 'Z') || (path[0] >= 'a' && path[0] <= 'z')) && path[1] == ':'
}

func hasParentSegment(path string) bool {
	for _, segment := range strings.FieldsFunc(path, func(character rune) bool {
		return character == '/' || character == '\\'
	}) {
		if segment == ".." {
			return true
		}
	}
	return false
}

// Redacted returns a representation which never exposes credential material.
func (configuration Config) Redacted() RedactedConfig {
	redacted := "unset"
	if configuration.AdminToken != "" {
		redacted = "[redacted]"
	}
	play := configuration.Play
	play.AllowedOrigins = configuration.Origins()
	return RedactedConfig{
		ListenAddress: configuration.ListenAddress, StateDirectory: configuration.StateDirectory,
		LogFormat: configuration.LogFormat, QueueCapacity: configuration.QueueCapacity,
		CommandsPerTick: configuration.CommandsPerTick, ShutdownTimeout: configuration.ShutdownTimeout.String(),
		AdminToken: redacted, Play: play, World: configuration.World, Hosting: configuration.Hosting,
	}
}
