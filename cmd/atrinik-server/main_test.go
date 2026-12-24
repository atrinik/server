package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/buildinfo"
)

func TestVersionAndRedactedConfigCommands(t *testing.T) {
	t.Setenv("ATRINIK_ADMIN_TOKEN", strings.Repeat("s", 32))
	var output bytes.Buffer
	if err := run([]string{"version"}, nil, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var version buildinfo.Info
	if err := json.Unmarshal(output.Bytes(), &version); err != nil {
		t.Fatal(err)
	}
	if version.Version == "" || version.Revision == "" || version.GoVersion == "" || version.Target == "" || version.ProtocolContract == "" || version.ContentFormatRange == "" {
		t.Fatalf("incomplete version response: %+v", version)
	}

	output.Reset()
	if err := run([]string{"config", "-queue-capacity=64", "-commands-per-tick=16"}, nil, &output, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), strings.Repeat("s", 32)) {
		t.Fatal("config command exposed diagnostics token")
	}
	var settings struct {
		AdminToken      string `json:"admin_token"`
		QueueCapacity   int    `json:"queue_capacity"`
		CommandsPerTick int    `json:"commands_per_tick"`
	}
	if err := json.Unmarshal(output.Bytes(), &settings); err != nil {
		t.Fatal(err)
	}
	if settings.AdminToken != "[redacted]" || settings.QueueCapacity != 64 || settings.CommandsPerTick != 16 {
		t.Fatalf("unexpected redacted config: %+v", settings)
	}
}

func TestCommandErrorsAreExplicit(t *testing.T) {
	t.Parallel()
	for _, arguments := range [][]string{nil, {"unknown"}, {"config", "extra"}, {"config", "-queue-capacity=0"}} {
		if err := run(arguments, nil, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Fatalf("arguments %q unexpectedly succeeded", arguments)
		}
	}
}

const testPack = "../../internal/world/testdata/town.twpack"

func TestListSecrets(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	if err := run([]string{"secrets", testPack}, nil, &output, io.Discard); err != nil {
		t.Fatal(err)
	}
	if text := output.String(); !strings.Contains(text, "Hidden rooms, by one of their tiles: 1\n  overworld,-1,62,1657  15 tiles, can be seen from outside\n") || strings.Count(text, ": 0\n") != 3 || !strings.Contains(text, "cannot be used: 1\n  overworld,0,54,1654\n") {
		t.Fatal(text)
	}
	for _, arguments := range [][]string{{"secrets"}, {"secrets", "main.go"}, {"secrets", testPack, "more"}} {
		output.Reset()
		if err := run(arguments, nil, &output, io.Discard); err == nil || output.Len() != 0 {
			t.Fatal(arguments, err, output.String())
		}
	}
}

func TestAddAccountAndServe(t *testing.T) {
	pack, err := filepath.Abs(testPack)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	var output bytes.Buffer
	add := func(name, password string) error {
		return run([]string{"account", "add", "-state", "data", name}, strings.NewReader(password+"\n"), &output, &output)
	}
	if err := add("Someone", "a long password"); err != nil {
		t.Fatal(err)
	}
	for _, failure := range []error{
		add("someone", "a long password"), add("other", "short"), add("other", ""),
		run([]string{"account"}, nil, &output, &output),
		run([]string{"account", "add"}, nil, &output, &output),
		run([]string{"account", "add", "-state", "../data", "other"}, strings.NewReader("a long password"), &output, &output),
	} {
		if failure == nil || strings.Contains(failure.Error(), "a long password") {
			t.Fatal("unexpected result:", failure)
		}
	}
	if strings.Contains(output.String(), "a long password") {
		t.Fatal("the password was shown")
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	for _, wrong := range [][]string{{"-state", "data", "-listen", address}, {"-state", "data", "-listen", address, "-pack", "missing.twpack"}} {
		if err := serve(t.Context(), wrong, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "world") {
			t.Fatal(err)
		}
	}
	arguments := []string{"-state", "data", "-listen", address, "-pack", pack, "-art-release", "v4.5.6", "-piece-requests", "3", "-piece-requests-per-second", "1"}
	if err := serve(t.Context(), arguments, io.Discard, io.Discard); err == nil {
		t.Fatal("served on an address in use")
	}
	_ = listener.Close()
	ctx, cancel := context.WithCancel(t.Context())
	served := make(chan error, 1)
	go func() { served <- serve(ctx, arguments, io.Discard, io.Discard) }()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if response, err := http.Get("http://" + address + "/v1/play"); err == nil {
			_ = response.Body.Close()
			if response.StatusCode != http.StatusForbidden {
				t.Fatal(response.Status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the server does not answer")
		}
	}
	get := func(path string) (int, string) {
		request, err := http.NewRequest(http.MethodGet, "http://"+address+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Origin", "http://"+address)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(body)
	}
	if _, info := get("/v1/info"); !strings.Contains(info, "v4.5.6") {
		t.Fatal(info)
	}
	for range 3 {
		if status, _ := get("/v1/pieces/" + strings.Repeat("0", 32)); status != http.StatusNotFound {
			t.Fatal(status)
		}
	}
	if err := add("Another", "a long password"); err != nil { // Beside the running server.
		t.Fatal(err)
	}
	cancel()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}
