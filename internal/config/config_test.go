package config

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/weather"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

func TestRedactedNeverContainsToken(t *testing.T) {
	t.Parallel()
	configuration := Default()
	configuration.AdminToken = "top-secret-token"
	if got := configuration.Redacted().AdminToken; got != "[redacted]" {
		t.Fatalf("redacted token = %q", got)
	}
	if strings.Contains(configuration.Redacted().AdminToken, configuration.AdminToken) {
		t.Fatal("redacted configuration contains token")
	}
}

func TestRejectsTraversalAndUnboundedWork(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"../state", "state/../other", "/tmp/state", `C:\state`, `\\server\state`} {
		configuration := Default()
		configuration.StateDirectory = path
		if err := configuration.Validate(); err == nil {
			t.Fatalf("accepted unsafe state path %q", path)
		}
	}
	configuration := Default()
	configuration.CommandsPerTick = configuration.QueueCapacity + 1
	if err := configuration.Validate(); err == nil {
		t.Fatal("accepted commands-per-tick above queue capacity")
	}
	configuration = Default()
	configuration.AdminToken = "weak"
	if err := configuration.Validate(); err == nil {
		t.Fatal("accepted weak diagnostics token")
	}
}

func TestListensOnThisComputerOnly(t *testing.T) {
	t.Parallel()
	for address, allowed := range map[string]bool{
		"127.0.0.1:1": true, "127.8.9.1:1": true, "[::1]:1": true, "localhost:1": true,
		"0.0.0.0:1": false, "[::]:1": false, "192.0.2.1:1": false, "example.org:1": false, "localhost.example.org:1": false, ":1": false, "127.0.0.1:0": false,
	} {
		configuration := Default()
		configuration.ListenAddress = address
		if err := configuration.Validate(); (err == nil) != allowed {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestWorldSettings(t *testing.T) {
	t.Parallel()
	for release, allowed := range map[string]bool{"": true, "v1.2.3": true, "1.2.3": false, "v1.2": false, "v1.2.3\n": false, "main": false} {
		configuration := Default()
		configuration.World.ArtRelease = release
		if err := configuration.Validate(); (err == nil) != allowed {
			t.Errorf("%q: %v", release, err)
		}
	}
	configuration := Default()
	configuration.World.Pack = "a\x00b"
	if configuration.Validate() == nil {
		t.Error("accepted a path that no file can have")
	}
	configuration.World = WorldConfig{Pack: "/srv/world.twpack", ArtRelease: "v1.2.3"}
	if !reflect.DeepEqual(configuration.Redacted().World, configuration.World) {
		t.Error("the world is not shown")
	}
}

func TestPlaySettings(t *testing.T) {
	t.Parallel()
	configuration := Default()
	if err := configuration.Validate(); err != nil {
		t.Fatal(err)
	}
	if origins := configuration.Origins(); !slices.Equal(origins, []string{"http://localhost:13327", "http://127.0.0.1:13327", "http://[::1]:13327"}) {
		t.Fatal(origins)
	}
	configuration.ListenAddress = "127.0.0.1:80"
	if origins := configuration.Origins(); origins[0] != "http://localhost" {
		t.Fatal(origins)
	}
	configuration.Play.AllowedOrigins = []string{"https://play.example.org", "http://[::1]:5173"}
	if err := configuration.Validate(); err != nil || len(configuration.Origins()) != 2 {
		t.Fatal(err, configuration.Origins())
	}
	for index, mutate := range []func(*PlayConfig){
		func(play *PlayConfig) { play.MaxConnections = 0 },
		func(play *PlayConfig) { play.MaxPerAddress = play.MaxConnections + 1 },
		func(play *PlayConfig) { play.MaxWaitingPerAddress = play.MaxPerAddress + 1 },
		func(play *PlayConfig) { play.FailedLoginsPerName = 0 },
		func(play *PlayConfig) { play.PieceRequests = 0 },
		func(play *PlayConfig) { play.PieceRequestsPerSecond = 0 },
		func(play *PlayConfig) { play.FailedLoginsPerAddress = 1_001 },
		func(play *PlayConfig) { play.MaxMessageBytes = 4_095 },
		func(play *PlayConfig) { play.MaxMessageBytes = 65_537 },
		func(play *PlayConfig) { play.MessagesPerSecond = 0 },
		func(play *PlayConfig) { play.MessageBurst = 0 },
		func(play *PlayConfig) { play.StepsPerSecond = 19 },
		func(play *PlayConfig) { play.StepBurst = 0 },
		func(play *PlayConfig) { play.LoginTimeout = 1500 * time.Millisecond },
		func(play *PlayConfig) { play.ResumeWindow = 0 },
		func(play *PlayConfig) { play.SilenceTimeout = 2 * time.Hour },
		func(play *PlayConfig) { play.AliveInterval = 8 * time.Second },
		func(play *PlayConfig) { play.WriteTimeout = 0 },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"*"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"https://*.example.org"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"null"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"https://play.example.org/"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"https://Play.example.org"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"https://user@play.example.org"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"https://play.example.org:443"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"http://play.example.org:80"} },
		func(play *PlayConfig) { play.AllowedOrigins = []string{"http://play.example.org:"} },
		func(play *PlayConfig) { play.AllowedOrigins = make([]string, 33) },
	} {
		invalid := Default()
		mutate(&invalid.Play)
		if err := invalid.Validate(); err == nil {
			t.Errorf("setting %d was accepted", index)
		}
	}
}

func TestShowsWhatIsInForce(t *testing.T) {
	t.Parallel()
	shown, err := json.Marshal(Default().Redacted())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"http://localhost:13327"`, `"login_timeout":"30s"`, `"write_timeout":"10s"`, `"max_connections":1000`} {
		if !strings.Contains(string(shown), want) {
			t.Error(want, "is missing in", string(shown))
		}
	}
}

func TestStartTile(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]*twpiece.Tile{
		"": nil, "overworld,0,36,1651": {Plane: "overworld", X: 36, Y: 1651}, "a.b,-1,-3,-4": {Plane: "a.b", Layer: -1, X: -3, Y: -4},
	} {
		if tile, err := (WorldConfig{Start: text}).StartTile(); err != nil || !reflect.DeepEqual(tile, want) {
			t.Errorf("%q: %v, %v", text, tile, err)
		}
	}
	for _, text := range []string{",0,1,2", "overworld", "overworld,0,1", "overworld,0,1,2,3", "overworld,0,x,2", "overworld,0,1,9999999999", "overworld,0, 1,2", ",,,"} {
		if tile, err := (WorldConfig{Start: text}).StartTile(); err == nil {
			t.Errorf("%q: %v", text, tile)
		}
	}
}

func TestDateAndWeather(t *testing.T) {
	for text, want := range map[string]*weather.Date{"": nil, "2-12-24": {Year: 2, Month: 12, Day: 24}, "13-1-1,06:05": {Year: 13, Month: 1, Day: 1, Hour: 6, Minute: 5}} {
		if date, err := (WorldConfig{Date: text}).StartDate(); err != nil || !reflect.DeepEqual(date, want) {
			t.Error(text, date, err)
		}
	}
	for _, text := range []string{"0-1-1", "1-0-1", "1-1-29", "1-1", "1-1-1,24:00", "1-1-1,1", "tomorrow", " 1-1-1"} {
		if date, err := (WorldConfig{Date: text}).StartDate(); err == nil {
			t.Error(text, date)
		}
	}
	forced, err := (WorldConfig{Weather: []string{"brynknot,0,60,100", "asteria,1,0,0,0"}}).ForcedWeather()
	if err != nil || !reflect.DeepEqual(forced, []weather.Forced{{Area: "brynknot", Strengths: [weather.Wind]uint8{0, 60, 100}}, {Area: "asteria", Strengths: [weather.Wind]uint8{1, 0, 0}, Depth: new(uint8)}}) {
		t.Error(forced, err)
	}
	for _, text := range []string{"", "brynknot", "brynknot,1,2", "brynknot,1,2,101", "brynknot,1,2,-3", "brynknot,1,2,3,101", "brynknot,1,2,3,4,5", ",1,2,3"} {
		if forced, err := (WorldConfig{Weather: []string{text}}).ForcedWeather(); err == nil {
			t.Error(text, forced)
		}
	}
}
