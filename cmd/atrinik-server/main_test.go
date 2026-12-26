package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/buildinfo"
	"github.com/atrinik/server/internal/certificate"
	"github.com/atrinik/server/internal/certificate/certificatetest"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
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
	// Whoever begins in the hidden room knows it.
	output.Reset()
	if err := run([]string{"secrets", "-start", "overworld,-1,63,1658", testPack}, nil, &output, io.Discard); err != nil || !strings.Contains(output.String(), "Hidden rooms, by one of their tiles: 0\n") {
		t.Fatal(err, output.String())
	}
	for _, arguments := range [][]string{{"secrets"}, {"secrets", "main.go"}, {"secrets", testPack, "more"}, {"secrets", "-start", "overworld", testPack}, {"secrets", "-other", testPack}} {
		output.Reset()
		if err := run(arguments, nil, &output, io.Discard); err == nil || output.Len() != 0 {
			t.Fatal(arguments, err, output.String())
		}
	}
}

// listenApart opens a port that programs beside this one are not given by
// chance, because the server also needs the UDP port with the same number.
func listenApart(t *testing.T) net.Listener {
	t.Helper()
	for range 100 {
		listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", 20_000+rand.IntN(10_000)))
		if err != nil {
			continue
		}
		packets, err := net.ListenPacket("udp", listener.Addr().String())
		if err == nil {
			_ = packets.Close()
			return listener
		}
		_ = listener.Close()
	}
	t.Fatal("no port is free")
	return nil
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

	listener := listenApart(t)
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
	taken, err := net.ListenPacket("udp", address)
	if err != nil {
		t.Fatal(err)
	}
	if err := serve(t.Context(), arguments, io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), "choose another port, or set -webtransport=false") {
		t.Fatal(err)
	}
	_ = taken.Close()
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
	if _, info := get("/v1/info"); !strings.Contains(info, "v4.5.6") || !strings.Contains(info, `"webtransport":{"certificate_sha256":["`) {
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
	if err := serve(t.Context(), arguments, io.Discard, io.Discard); !errors.Is(err, accounts.ErrInUse) {
		t.Fatal("two servers with one state:", err)
	}
	if err := run([]string{"backup", "-state", "data", "copy.db"}, nil, &output, &output); err != nil {
		t.Fatal(err)
	}
	cancel()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}

func TestInviteAndBackup(t *testing.T) {
	t.Chdir(t.TempDir())
	var output, problems bytes.Buffer
	command := func(arguments ...string) error {
		output.Reset()
		return run(arguments, nil, &output, &problems)
	}
	if err := command("backup", "-state", "data", "copy.db"); err == nil {
		t.Fatal("a backup of nothing")
	}
	if err := command("invite", "add", "-state", "data", "-accounts", "2", "-days", "3"); err != nil {
		t.Fatal(err)
	}
	code, rest, _ := strings.Cut(output.String(), "\n")
	if !regexp.MustCompile(`^([0-9A-HJKMNP-TV-Z]{4}-){3}[0-9A-HJKMNP-TV-Z]{4}$`).MatchString(code) || !strings.Contains(rest, "2 account(s)") {
		t.Fatal(rest)
	}
	store, err := accounts.Open(t.Context(), "data")
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(store.CheckInvite(t.Context(), code), store.Close()); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range [][]string{{"invite"}, {"invite", "list"}, {"invite", "add", "more"}, {"invite", "add", "-days", "0"}, {"invite", "add", "-accounts", "0"},
		{"invite", "add", "-state", "../data"}, {"backup"}, {"backup", "-state", "../data", "x.db"}, {"backup", "one", "two"}} {
		if err := command(wrong...); err == nil || output.Len() != 0 {
			t.Error(wrong, err)
		}
	}
	if err := command("backup", "-state", "data", "copy.db"); err != nil {
		t.Fatal(err)
	}
	if err := command("backup", "-state", "data", "copy.db"); err == nil || !strings.Contains(err.Error(), "exists already") {
		t.Fatal(err)
	}
	if err := os.WriteFile("names.txt", []byte("# not these\n\n Badword \r\nother"), 0o600); err != nil {
		t.Fatal(err)
	}
	if words, err := readWords("names.txt"); err != nil || !slices.Equal(words, []string{"Badword", "other"}) {
		t.Fatal(words, err)
	}
	if _, err := readWords("missing.txt"); err == nil {
		t.Fatal("a missing file is no problem")
	}
}

// neverSaves waits as long as it may, like a store that somebody else holds.
type neverSaves struct{ isClosed bool }

func (*neverSaves) Save(ctx context.Context, _ []saving.Saved) error { <-ctx.Done(); return ctx.Err() }
func (*neverSaves) Load(context.Context, session.Character) (character.State, error) {
	return character.State{}, nil
}
func (store *neverSaves) Close() error { store.isClosed = true; return nil }

func TestStopsWithoutBeingAbleToSave(t *testing.T) {
	var log bytes.Buffer
	logger, err := observability.NewLogger(&log, "json")
	if err != nil {
		t.Fatal(err)
	}
	store := &neverSaves{}
	saver := saving.New(saving.Options{Store: store, Reported: func(saving.Report) {}, Working: func(bool) {}})
	saves, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() { defer close(ended); saver.Run(saves) }()
	saver.Take([]saving.Saved{{ID: 1, State: character.State{Self: &character.Self{}}, Changed: character.All}})
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	err = finishSaving(ctx, saver, stop, ended, store, logger)
	if !errors.Is(err, saving.ErrNotSaved) || strings.Contains(err.Error(), "in time") || !store.isClosed || !strings.Contains(log.String(), "save.lost") {
		t.Fatal(err, store.isClosed, log.String())
	}
}

func TestServeForOthers(t *testing.T) {
	pack, err := filepath.Abs(testPack)
	if err != nil {
		t.Fatal(err)
	}
	folder, now := t.TempDir(), time.Now()
	t.Chdir(folder)
	trusted := certificatetest.Write(t, folder, 1, now.Add(-time.Hour), now.Add(time.Hour))
	if err := os.WriteFile("index.html", []byte("the page"), 0o600); err != nil {
		t.Fatal(err)
	}
	listener := listenApart(t)
	address := listener.Addr().String()
	_ = listener.Close()
	common := []string{"-state", "data", "-listen", address, "-pack", pack, "-allow-origin", "https://" + address}
	for want, wrong := range map[string][]string{
		"page's folder": {"-page", "missing"},
		"not there":     {"-certificate", "missing.pem", "-certificate-key", "key.pem"},
		"damaged":       {"-certificate", "index.html", "-certificate-key", "key.pem"},
		"one IP":        {"-proxy", "proxy.example"},
	} {
		if err := serve(t.Context(), append(slices.Clone(common), wrong...), io.Discard, io.Discard); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", want, err)
		}
	}

	roots := x509.NewCertPool()
	roots.AddCert(trusted)
	encrypted := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
	for name, check := range map[string]struct {
		client    *http.Client
		scheme    string
		event     string
		arguments []string
	}{
		"certificate": {encrypted, "https://", "server.listening", []string{"-certificate", "certificate.pem", "-certificate-key", "key.pem"}},
		"proxy":       {http.DefaultClient, "http://", "server.unencrypted", []string{"-proxy", "127.0.0.1", "-start", "overworld,0,36,1651"}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var output bytes.Buffer
			served := make(chan error, 1)
			go func() {
				served <- serve(ctx, append(append(slices.Clone(common), "-page", "."), check.arguments...), &output, io.Discard)
			}()
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
				request, err := http.NewRequest(http.MethodGet, check.scheme+address+"/", nil)
				if err != nil {
					t.Fatal(err)
				}
				request.Header.Set("X-Forwarded-For", "192.0.2.1")
				if response, err := check.client.Do(request); err == nil {
					body, _ := io.ReadAll(response.Body)
					_ = response.Body.Close()
					if string(body) != "the page" {
						t.Fatal(response.Status, string(body))
					}
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the server does not answer")
				}
			}
			cancel()
			if err := <-served; err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(output.String(), check.event) {
				t.Error(output.String())
			}
			// The world of the test has no island, which matters only if nothing says where to begin.
			if strings.Contains(output.String(), "world.no-island") == slices.Contains(check.arguments, "-start") {
				t.Error(output.String())
			}
		})
	}
}

func TestTellCertificate(t *testing.T) {
	var output bytes.Buffer
	logger, err := observability.NewLogger(&output, "json")
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		news certificate.News
		want string
	}{
		{certificate.News{Renewed: true, DaysLeft: 89}, `"event":"certificate.renewed"`},
		{certificate.News{Problem: "not-yet-valid", DaysLeft: 5}, `"reason":"not-yet-valid"`},
		{certificate.News{DaysLeft: -1}, `"event":"certificate.expired"`},
		{certificate.News{DaysLeft: 0}, `"event":"certificate.ending"`},
	} {
		output.Reset()
		tellCertificate(logger, check.news)
		if text := output.String(); !strings.Contains(text, check.want) || !strings.Contains(text, fmt.Sprintf(`"days-left":%d`, check.news.DaysLeft)) {
			t.Error(text)
		}
	}
}

func TestListenForPackets(t *testing.T) {
	t.Parallel()
	open := func(address string) []string {
		t.Helper()
		listening, err := net.ResolveUDPAddr("udp", address)
		if err != nil {
			t.Fatal(err)
		}
		packets, err := listenPackets(listening)
		if err != nil {
			t.Fatal(err)
		}
		var at []string
		for _, packets := range packets {
			host, port, _ := net.SplitHostPort(packets.LocalAddr().String())
			at = append(at, host)
			if _, err := net.ListenPacket("udp", net.JoinHostPort(host, port)); err == nil {
				t.Error("the port is still free")
			}
			_ = packets.Close()
		}
		return at
	}
	free, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(free.LocalAddr().String())
	if _, err := listenPackets(free.LocalAddr()); err == nil {
		t.Fatal("the port is taken")
	}
	_ = free.Close()
	want := []string{"127.0.0.1"}
	if six, err := net.ListenPacket("udp", "[::1]:"+port); err == nil {
		_ = six.Close()
		want = append(want, "::1")
		if got := open("[::1]:" + port); !slices.Equal(got, []string{"::1", "127.0.0.1"}) {
			t.Error(got)
		}
	}
	if got := open("127.0.0.1:" + port); !slices.Equal(got, want) {
		t.Error(got)
	}
	// Nothing more than what was asked for.
	if got := open("127.0.0.2:" + port); !slices.Equal(got, []string{"127.0.0.2"}) {
		t.Error(got)
	}
}
