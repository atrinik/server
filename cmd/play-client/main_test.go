package main

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/playserver"
	"github.com/atrinik/server/internal/world"
)

// The real accounts, the real server and the real client together.
func TestLogInCutTheLineAndComeBack(t *testing.T) {
	t.Parallel()
	store, err := accounts.Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.Add(t.Context(), "someone", "a long password"); err != nil {
		t.Fatal(err)
	}
	town, err := world.Load(t.Context(), "../../internal/world/testdata/town.twpack")
	if err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	logger, err := observability.NewLogger(&log, "json")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	server := playserver.New(playserver.Options{
		Accounts: store, World: town, Logger: logger, Metrics: observability.DefaultRegistry(), Origins: []string{"http://" + address},
		Limits: playserver.Limits{
			Connections: 10, ConnectionsPerAddress: 10, WaitingPerAddress: 10, FailedLoginsPerName: 5, FailedLoginsPerSource: 20,
			MessageBytes: 4096, MessagesPerSecond: 20, MessageBurst: 40, Login: 10 * time.Second, Silence: 10 * time.Second,
			AliveEvery: time.Second, Write: 10 * time.Second, Resume: 10 * time.Second,
			PieceRequests: 500, PieceRequestsPerSecond: 50,
		},
	})
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	try := func(input string, arguments ...string) (string, error) {
		var output bytes.Buffer
		err := run(append([]string{"-server", "ws://" + address + playserver.Path}, arguments...), strings.NewReader(input), &output, &output)
		return output.String(), err
	}
	output, err := try("a long password\ncut\nback\nback\nquit\n", "-name", "Someone")
	if err != nil || strings.Count(output, "Back again") != 2 ||
		!strings.Contains(output, `You are in "Test Town": overworld, level 0, tile 36,1651. The music is "calm.ogg".`) ||
		strings.Count(output, "Fetched 3 pieces") != 1 || strings.Count(output, "Fetched 0 pieces") != 2 {
		t.Fatal(output, err)
	}
	for name, arguments := range map[string][]string{
		"WRONG_NAME_OR_PASSWORD": {"-name", "nobody"},
		"does not let this page": {"-name", "someone", "-origin", "http://other.example"},
		"use wss://":             {"-name", "someone", "-server", "ws://192.0.2.1/v1/play"},
		"must start with":        {"-name", "someone", "-server", "http://127.0.0.1/"},
		"usage":                  {},
	} {
		if output, err := try("a long password\n", arguments...); err == nil || !strings.Contains(err.Error(), name) || strings.Contains(output+err.Error(), "a long password") {
			t.Fatal(name, output, err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.StopAdmission(ctx); err != nil {
		t.Fatal(err)
	}
	if err := server.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
}
