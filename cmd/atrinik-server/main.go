// Command atrinik-server is the clean-room authoritative Atrinik server shell.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/app"
	"github.com/atrinik/server/internal/buildinfo"
	"github.com/atrinik/server/internal/config"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/passwordinput"
	"github.com/atrinik/server/internal/playserver"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string, stdin io.Reader, stdout, stderr io.Writer) error {
	usage := errors.New("usage: atrinik-server version|config|serve|account")
	if len(arguments) == 0 {
		return usage
	}
	switch arguments[0] {
	case "version":
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(buildinfo.Current())
	case "config":
		settings, err := parseConfig(arguments[1:], stderr)
		if err != nil {
			return err
		}
		encoder := json.NewEncoder(stdout)
		encoder.SetEscapeHTML(false)
		return encoder.Encode(settings.Redacted())
	case "serve":
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		return serve(ctx, arguments[1:], stdout, stderr)
	case "account":
		return addAccount(arguments[1:], stdin, stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q", arguments[0])
	}
}

func parseConfig(arguments []string, stderr io.Writer) (config.Config, error) {
	settings := config.Default()
	play := &settings.Play
	flags := flag.NewFlagSet("atrinik-server", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&settings.ListenAddress, "listen", settings.ListenAddress, "game listener address, on this computer only")
	flags.StringVar(&settings.StateDirectory, "state", settings.StateDirectory, "operator-owned mutable state directory (relative path)")
	flags.StringVar(&settings.LogFormat, "log-format", settings.LogFormat, "json or human")
	flags.IntVar(&settings.QueueCapacity, "queue-capacity", settings.QueueCapacity, "bounded simulation queue capacity")
	flags.IntVar(&settings.CommandsPerTick, "commands-per-tick", settings.CommandsPerTick, "bounded simulation work per tick")
	flags.DurationVar(&settings.ShutdownTimeout, "shutdown-timeout", settings.ShutdownTimeout, "bounded graceful shutdown deadline")
	flags.Func("allow-origin", "`page` that may connect, such as https://play.example.org; repeat for more (default: this computer at the listener's port)", func(origin string) error {
		play.AllowedOrigins = append(play.AllowedOrigins, origin)
		return nil
	})
	flags.IntVar(&play.MaxConnections, "max-connections", play.MaxConnections, "connections at once")
	flags.IntVar(&play.MaxPerAddress, "max-connections-per-address", play.MaxPerAddress, "connections at once from one address")
	flags.IntVar(&play.MaxWaitingPerAddress, "max-waiting-per-address", play.MaxWaitingPerAddress, "connections at once from one address that have not logged in")
	flags.IntVar(&play.FailedLoginsPerName, "failed-logins-per-name", play.FailedLoginsPerName, "failed logins a minute for one name from one address")
	flags.IntVar(&play.FailedLoginsPerAddress, "failed-logins-per-address", play.FailedLoginsPerAddress, "failed logins a minute from one address")
	flags.IntVar(&play.MaxMessageBytes, "max-message-bytes", play.MaxMessageBytes, "largest message from a browser")
	flags.IntVar(&play.MessagesPerSecond, "messages-per-second", play.MessagesPerSecond, "messages a second from one browser")
	flags.IntVar(&play.MessageBurst, "message-burst", play.MessageBurst, "messages at once from one browser")
	flags.DurationVar(&play.LoginTimeout, "login-timeout", play.LoginTimeout, "time to log in after connecting")
	flags.DurationVar(&play.SilenceTimeout, "silence-timeout", play.SilenceTimeout, "end a connection that sends nothing for this long")
	flags.DurationVar(&play.AliveInterval, "alive-interval", play.AliveInterval, "how often to ask a browser whether it is there")
	flags.DurationVar(&play.WriteTimeout, "write-timeout", play.WriteTimeout, "end a connection that takes nothing for this long")
	flags.DurationVar(&play.ResumeWindow, "resume-window", play.ResumeWindow, "how long a character waits for its player after the connection broke")
	settings.AdminToken = os.Getenv("ATRINIK_ADMIN_TOKEN")
	if err := flags.Parse(arguments); err != nil {
		return config.Config{}, err
	}
	if flags.NArg() != 0 {
		return config.Config{}, errors.New("unexpected positional arguments")
	}
	return settings, settings.Validate()
}

// addAccount runs beside a server that uses the same state, too.
func addAccount(arguments []string, stdin io.Reader, stdout, stderr io.Writer) error {
	usage := errors.New("usage: atrinik-server account add [-state DIRECTORY] NAME")
	if len(arguments) == 0 || arguments[0] != "add" {
		return usage
	}
	settings := config.Default()
	flags := flag.NewFlagSet("account add", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&settings.StateDirectory, "state", settings.StateDirectory, "operator-owned mutable state directory (relative path)")
	if err := flags.Parse(arguments[1:]); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return usage
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	lines := bufio.NewReader(stdin)
	password, typed, err := passwordinput.Read(stdin, lines, stderr, "Password: ")
	if err != nil {
		return err
	}
	if typed {
		again, _, err := passwordinput.Read(stdin, lines, stderr, "Password again: ")
		if err != nil {
			return err
		}
		if again != password {
			return errors.New("the passwords differ")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := accounts.Open(ctx, settings.StateDirectory)
	if err != nil {
		return err
	}
	if err := store.Add(ctx, flags.Arg(0), password); err != nil {
		return errors.Join(err, store.Close())
	}
	if err := store.Close(); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "The account was created.")
	return err
}

func serve(ctx context.Context, arguments []string, stdout, stderr io.Writer) (failure error) {
	settings, err := parseConfig(arguments, stderr)
	if err != nil {
		return err
	}
	logger, err := observability.NewLogger(stdout, settings.LogFormat)
	if err != nil {
		return err
	}
	store, err := accounts.Open(ctx, settings.StateDirectory)
	if err != nil {
		return err
	}
	runtime := app.New(settings, logger)
	play := settings.Play
	server := playserver.New(playserver.Options{
		Accounts: store, Origins: settings.Origins(), Logger: logger, Metrics: runtime.Metrics(),
		Limits: playserver.Limits{
			Connections: play.MaxConnections, ConnectionsPerAddress: play.MaxPerAddress, WaitingPerAddress: play.MaxWaitingPerAddress,
			FailedLoginsPerName: play.FailedLoginsPerName, FailedLoginsPerSource: play.FailedLoginsPerAddress,
			MessageBytes: play.MaxMessageBytes, MessagesPerSecond: play.MessagesPerSecond, MessageBurst: play.MessageBurst,
			Login: play.LoginTimeout, Silence: play.SilenceTimeout, AliveEvery: play.AliveInterval,
			Write: play.WriteTimeout, Resume: play.ResumeWindow,
		},
	})
	err = errors.Join(
		runtime.Register(app.StageAdmissionStop, app.HookFunc(server.StopAdmission)),
		runtime.Register(app.StageConnectionDrain, app.HookFunc(server.Drain)),
		runtime.Register(app.StagePersistenceCheckpoint, app.HookFunc(func(context.Context) error { return store.Close() })),
	)
	if err != nil {
		return errors.Join(err, store.Close())
	}
	listener, err := net.Listen("tcp", settings.ListenAddress)
	if err != nil {
		return errors.Join(errors.New("the listen address cannot be used"), store.Close())
	}
	if err := runtime.Start(ctx); err != nil {
		return errors.Join(err, listener.Close(), store.Close())
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	logger.Event(ctx, slog.LevelInfo, "lifecycle", "server.listening", "players can log in; there is no game world yet")
	select {
	case <-ctx.Done():
	case failure = <-served:
	}
	shutdownContext, stop := context.WithTimeout(context.Background(), settings.ShutdownTimeout)
	defer stop()
	return errors.Join(failure, runtime.Shutdown(shutdownContext))
}
