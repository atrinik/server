// Command atrinik-server is the clean-room authoritative Atrinik server shell.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/app"
	"github.com/atrinik/server/internal/buildinfo"
	"github.com/atrinik/server/internal/certificate"
	"github.com/atrinik/server/internal/config"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/passwordinput"
	"github.com/atrinik/server/internal/playserver"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string, stdin io.Reader, stdout, stderr io.Writer) error {
	usage := errors.New("usage: atrinik-server version|config|serve|account|invite|backup|secrets")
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
	case "invite":
		return addInvite(arguments[1:], stdout, stderr)
	case "backup":
		return backUp(arguments[1:], stdout, stderr)
	case "secrets":
		return listSecrets(arguments[1:], stdout)
	default:
		return fmt.Errorf("unknown command %q", arguments[0])
	}
}

func parseConfig(arguments []string, stderr io.Writer) (config.Config, error) {
	settings := config.Default()
	play := &settings.Play
	flags := flag.NewFlagSet("atrinik-server", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&settings.ListenAddress, "listen", settings.ListenAddress, "`address` and port for players; other computers can reach it only with a certificate or a proxy")
	flags.StringVar(&settings.StateDirectory, "state", settings.StateDirectory, "operator-owned mutable state directory (relative path)")
	flags.StringVar(&settings.LogFormat, "log-format", settings.LogFormat, "json or human")
	flags.IntVar(&settings.QueueCapacity, "queue-capacity", settings.QueueCapacity, "bounded simulation queue capacity")
	flags.IntVar(&settings.CommandsPerTick, "commands-per-tick", settings.CommandsPerTick, "bounded simulation work per tick")
	flags.DurationVar(&settings.ShutdownTimeout, "shutdown-timeout", settings.ShutdownTimeout, "bounded graceful shutdown deadline")
	flags.StringVar(&settings.Hosting.Certificate, "certificate", "", "`file` in PEM with the server's certificate and those between it and the authority; a renewed one is picked up")
	flags.StringVar(&settings.Hosting.CertificateKey, "certificate-key", "", "`file` in PEM with the key of the certificate")
	flags.Func("proxy", "IP `address` of the web proxy that encrypts instead of the server; only it may connect then; repeat if it has more", func(address string) error {
		settings.Hosting.Proxies = append(settings.Hosting.Proxies, address)
		return nil
	})
	flags.BoolVar(&settings.Hosting.WebTransport, "webtransport", settings.Hosting.WebTransport, "offer WebTransport, on the UDP port with the same number; never behind a proxy")
	flags.StringVar(&settings.Hosting.Page, "page", "", "`folder` with the built web client, to serve it from here")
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
	flags.IntVar(&play.StepsPerSecond, "steps-per-second", play.StepsPerSecond, "messages with steps a second from one browser; the rest is ignored; a flood ends the connection")
	flags.IntVar(&play.StepBurst, "step-burst", play.StepBurst, "messages with steps at once from one browser")
	flags.DurationVar(&play.LoginTimeout, "login-timeout", play.LoginTimeout, "time to log in after connecting")
	flags.DurationVar(&play.SilenceTimeout, "silence-timeout", play.SilenceTimeout, "end a connection that sends nothing for this long")
	flags.DurationVar(&play.AliveInterval, "alive-interval", play.AliveInterval, "how often to ask a browser whether it is there")
	flags.DurationVar(&play.WriteTimeout, "write-timeout", play.WriteTimeout, "end a connection that takes nothing for this long")
	flags.DurationVar(&play.ResumeWindow, "resume-window", play.ResumeWindow, "how long a character waits for its player after the connection broke")
	flags.IntVar(&play.PieceRequests, "piece-requests", play.PieceRequests, "requests at once for pieces of the world and files of the page from one address")
	flags.IntVar(&play.PieceRequestsPerSecond, "piece-requests-per-second", play.PieceRequestsPerSecond, "requests a second for pieces of the world and files of the page from one address")
	flags.StringVar(&play.RefusedNames, "refused-names", "", "`file` with words that no name of a new character may contain, one in each line")
	flags.StringVar(&settings.World.Pack, "pack", settings.World.Pack, "compiled world `file`, a Tilewright pack")
	flags.StringVar(&settings.World.ArtRelease, "art-release", settings.World.ArtRelease, "`release` of atrinik/content that the pack was made from, such as v1.2.3")
	flags.StringVar(&settings.World.Start, "start", settings.World.Start, "`tile` where new characters begin, as plane,level,x,y (default: the ship at the Deserted Island, or Brynknot in a world without it)")
	flags.StringVar(&settings.World.Date, "date", settings.World.Date, "`date` of the world's calendar at which the server starts, as year-month-day or year-month-day,hour:minute; only for trying out")
	flags.Func("weather", "weather that an area has all the time, as `AREA,RAIN,SNOW,FOG` with strengths from 0 to 100, and with a fifth number for how deep snow lies at the beginning; repeat for more areas; only for trying out", func(weather string) error {
		settings.World.Weather = append(settings.World.Weather, weather)
		return nil
	})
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
	if err := withStore(settings.StateDirectory, stderr, func(ctx context.Context, store *accounts.Store) error {
		return store.Add(ctx, flags.Arg(0), password)
	}); err != nil {
		return err
	}
	_, err = fmt.Fprintln(stdout, "The account was created.")
	return err
}

// withStore does something with the accounts, also beside a running server.
func withStore(state string, stderr io.Writer, act func(context.Context, *accounts.Store) error) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, err := accounts.Open(ctx, state)
	if err != nil {
		return err
	}
	if copied := store.Upgraded(); copied != "" {
		fmt.Fprintln(stderr, "The accounts now have the form of this version. A copy of them as they were is", copied)
	}
	return errors.Join(act(ctx, store), store.Close())
}

// addInvite makes a code and shows it to the operator, once.
func addInvite(arguments []string, stdout, stderr io.Writer) error {
	usage := errors.New("usage: atrinik-server invite add [-state DIRECTORY] [-accounts NUMBER] [-days NUMBER]")
	if len(arguments) == 0 || arguments[0] != "add" {
		return usage
	}
	settings := config.Default()
	flags := flag.NewFlagSet("invite add", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&settings.StateDirectory, "state", settings.StateDirectory, "operator-owned mutable state directory (relative path)")
	count := flags.Int("accounts", 1, "how many accounts can be created with the code")
	days := flags.Int("days", 7, "for how many days the code works")
	if err := flags.Parse(arguments[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return usage
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	if *days < 1 || *days > 366 {
		return errors.New("an invite code works for 1 to 366 days")
	}
	code, ends := "", time.Now().Add(time.Duration(*days)*24*time.Hour)
	if err := withStore(settings.StateDirectory, stderr, func(ctx context.Context, store *accounts.Store) (err error) {
		code, err = store.AddInvite(ctx, *count, ends)
		return err
	}); err != nil {
		return err
	}
	_, err := fmt.Fprintf(stdout, "%s\nThis code creates %d account(s) until %s. It is not shown again.\n", code, *count, ends.Format("2006-01-02 15:04 MST"))
	return err
}

// backUp copies the accounts and characters, also beside a running server.
func backUp(arguments []string, stdout, stderr io.Writer) error {
	settings := config.Default()
	flags := flag.NewFlagSet("backup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&settings.StateDirectory, "state", settings.StateDirectory, "operator-owned mutable state directory (relative path)")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return errors.New("usage: atrinik-server backup [-state DIRECTORY] FILE")
	}
	if err := settings.Validate(); err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := accounts.Backup(ctx, settings.StateDirectory, flags.Arg(0)); err != nil {
		return err
	}
	_, err := fmt.Fprintln(stdout, "The accounts and characters were copied. The copy holds login names and hashes of passwords, so keep it as safe as the original.")
	return err
}

// finishSaving saves what is left, ends the saver and closes the store.
func finishSaving(ctx context.Context, saver *saving.Saver, stop func(), ended <-chan struct{}, store io.Closer, logger *observability.Logger) error {
	err := saver.Finish(ctx)
	if err != nil {
		logger.Event(ctx, slog.LevelError, "storage", "save.lost", "what the last players did could not be saved")
	}
	stop() // It also ends a save that waits, but not one that the disk itself holds up.
	select {
	case <-ended:
		return errors.Join(err, store.Close())
	case <-time.After(2 * time.Second): // The time for all may be over.
		return errors.Join(err, errors.New("a save did not end in time"))
	}
}

// readWords reads a file with a word in each line. Empty lines and those that
// begin with # do not count.
func readWords(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errors.New("the file with refused names cannot be read")
	}
	defer file.Close()
	const most = 1 << 20
	data, err := io.ReadAll(io.LimitReader(file, most+1))
	if err != nil || len(data) > most {
		return nil, errors.New("the file with refused names cannot be read, or is larger than 1 MiB")
	}
	var words []string
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			words = append(words, line)
		}
	}
	return words, nil
}

// listSecrets shows what players must not know, to find mistakes in the world.
func listSecrets(arguments []string, stdout io.Writer) error {
	var settings config.WorldConfig
	flags := flag.NewFlagSet("atrinik-server secrets", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&settings.Start, "start", "", "")
	if err := flags.Parse(arguments); err != nil || flags.NArg() != 1 {
		return errors.New("usage: atrinik-server secrets [-start PLANE,LEVEL,X,Y] PACK")
	}
	beginning, err := settings.StartTile()
	if err != nil {
		return err
	}
	rooms, report, err := world.Secrets(context.Background(), flags.Arg(0), beginning)
	if err != nil {
		return err
	}
	output := bufio.NewWriter(stdout)
	fmt.Fprintf(output, "Places are PLANE,LEVEL,X,Y.\n\nHidden rooms, by one of their tiles: %d\n", len(rooms))
	for _, room := range rooms {
		note := ""
		if room.Open {
			note = ", can be seen from outside"
		}
		fmt.Fprintf(output, "  %s  %d tiles%s\n", placeName(room.First), room.Tiles, note)
	}
	for _, list := range []struct {
		title  string
		places []twpiece.Tile
	}{
		{"Secret passages that look like no ordinary wall", report.Telltales},
		{"Secret passages too thick to be seen in the middle", report.Gaps},
		{"Places under the open sky where players see a hole", report.Holes},
		{"Visible exits that cannot be used", report.BlockedExits},
	} {
		fmt.Fprintf(output, "\n%s: %d\n", list.title, len(list.places))
		for _, place := range list.places {
			fmt.Fprintf(output, "  %s\n", placeName(place))
		}
	}
	return output.Flush()
}

func placeName(tile twpiece.Tile) string {
	return fmt.Sprintf("%s,%d,%d,%d", tile.Plane, tile.Layer, tile.X, tile.Y)
}

// tellCertificate writes to the log what the operator should do.
func tellCertificate(logger *observability.Logger, news certificate.News) {
	left := observability.Int64("days-left", news.DaysLeft)
	switch {
	case news.Renewed:
		logger.Event(context.Background(), slog.LevelInfo, "network", "certificate.renewed", "a renewed certificate is in use", left)
	case news.Problem != "":
		logger.Event(context.Background(), slog.LevelError, "network", "certificate.unusable",
			"the files of the certificate cannot be used, so the old one stays in use", observability.String("reason", news.Problem), left)
	case news.DaysLeft < 0:
		logger.Event(context.Background(), slog.LevelError, "network", "certificate.expired", "the certificate has expired, so browsers refuse to connect", left)
	default:
		logger.Event(context.Background(), slog.LevelWarn, "network", "certificate.ending", "the certificate ends soon and was not renewed", left)
	}
}

func serve(ctx context.Context, arguments []string, stdout, stderr io.Writer) (failure error) {
	settings, err := parseConfig(arguments, stderr)
	if err != nil {
		return err
	}
	if settings.World.Pack == "" {
		return errors.New("serve needs the world: -pack FILE")
	}
	logger, err := observability.NewLogger(stdout, settings.LogFormat)
	if err != nil {
		return err
	}
	hosting := settings.Hosting
	if hosting.Page != "" {
		if err := playserver.CheckPage(hosting.Page); err != nil {
			return err
		}
	}
	var files *certificate.Files
	var getCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	if hosting.Certificate != "" {
		if files, err = certificate.Open(hosting.Certificate, hosting.CertificateKey); err != nil {
			return err
		}
		getCertificate = files.Get
	}
	var webTransport *playserver.WebTransport
	if hosting.OffersWebTransport() {
		webTransport = &playserver.WebTransport{Certificate: getCertificate}
		if files == nil {
			own, err := certificate.NewOwn()
			if err != nil {
				return errors.New("no certificate could be made for WebTransport")
			}
			webTransport = &playserver.WebTransport{Certificate: own.Get, Fingerprints: own.Fingerprints}
		}
	}
	beginning, err := settings.World.StartTile()
	if err != nil {
		return err
	}
	places, err := world.LoadFrom(ctx, settings.World.Pack, beginning)
	if err != nil {
		return err
	}
	if beginning == nil && places.Beginning() == places.Start() {
		logger.Event(ctx, slog.LevelInfo, "world", "world.no-island", "the world has no Deserted Island, so new characters begin in Brynknot")
	}
	refusedNames, err := readWords(settings.Play.RefusedNames)
	if err != nil {
		return err
	}
	unlock, err := accounts.Lock(ctx, settings.StateDirectory)
	if err != nil {
		return err
	}
	defer func() { failure = errors.Join(failure, unlock()) }()
	store, err := accounts.Open(ctx, settings.StateDirectory)
	if err != nil {
		return err
	}
	store.RefuseNames(refusedNames)
	if store.Upgraded() != "" {
		logger.Event(ctx, slog.LevelWarn, "storage", "accounts.upgraded",
			"the accounts now have the form of this version, which older servers cannot read; a copy of them as they were is beside them, with accounts-version in its name")
	}
	sky, err := openSky(ctx, places, settings, time.Now(), logger)
	if err != nil {
		return errors.Join(err, store.Close())
	}
	runtime := app.New(settings, logger)
	saver := saving.New(saving.Options{Store: store, Reported: runtime.Saved, Working: runtime.Saving})
	play := settings.Play
	var seed [16]byte
	_, _ = rand.Read(seed[:]) // It never fails.
	world := game.New(game.Options{World: places, Sky: sky, Seed: [2]uint64{binary.LittleEndian.Uint64(seed[:8]), binary.LittleEndian.Uint64(seed[8:])}, Save: saver.Take, Unknown: runtime.Unknown, Fought: runtime.Fought, Dyed: runtime.Dyed, Changed: runtime.Changed, Ticked: runtime.Ticked, Panicked: func() {
		logger.Event(context.Background(), slog.LevelError, "simulation", "game.panic",
			"a character left the world because of a mistake in the server", observability.String("diagnostic-id", observability.PanicPlace()))
	}})
	server := playserver.New(playserver.Options{
		Accounts: store, Saver: saver, World: places, Game: world, ArtRelease: settings.World.ArtRelease, Origins: settings.Origins(), Logger: logger, Metrics: runtime.Metrics(),
		Certificate: getCertificate, WebTransport: webTransport, Proxies: hosting.ProxyAddresses(), Page: hosting.Page,
		Limits: playserver.Limits{
			Connections: play.MaxConnections, ConnectionsPerAddress: play.MaxPerAddress, WaitingPerAddress: play.MaxWaitingPerAddress,
			FailedLoginsPerName: play.FailedLoginsPerName, FailedLoginsPerSource: play.FailedLoginsPerAddress,
			MessageBytes: play.MaxMessageBytes, MessagesPerSecond: play.MessagesPerSecond, MessageBurst: play.MessageBurst,
			StepsPerSecond: play.StepsPerSecond, StepBurst: play.StepBurst,
			Login: play.LoginTimeout, Silence: play.SilenceTimeout, AliveEvery: play.AliveInterval,
			Write: play.WriteTimeout, Resume: play.ResumeWindow,
			PieceRequests: play.PieceRequests, PieceRequestsPerSecond: play.PieceRequestsPerSecond,
		},
	})
	running, stopGame := context.WithCancel(context.Background())
	saves, stopSaves := context.WithCancel(context.Background())
	gameEnded, savesEnded := make(chan struct{}), make(chan struct{})
	defer stopGame()
	defer stopSaves()
	err = errors.Join(
		runtime.Register(app.StageAdmissionStop, app.HookFunc(server.StopAdmission)),
		runtime.Register(app.StageConnectionDrain, app.HookFunc(server.Drain)),
		runtime.Register(app.StageSimulationQuiesce, app.HookFunc(func(ctx context.Context) error {
			stopGame()
			select {
			case <-gameEnded:
				return nil
			case <-ctx.Done():
				return errors.New("the game did not stop in time")
			}
		})),
		runtime.Register(app.StagePersistenceCheckpoint, app.HookFunc(func(ctx context.Context) error {
			return finishSaving(ctx, saver, stopSaves, savesEnded, store, logger)
		})),
	)
	if err != nil {
		return errors.Join(err, store.Close())
	}
	listener, err := net.Listen("tcp", settings.ListenAddress)
	if err != nil {
		return errors.Join(errors.New("the listen address cannot be used"), store.Close())
	}
	var packets []net.PacketConn
	if webTransport != nil {
		if packets, err = listenPackets(listener.Addr()); err != nil {
			return errors.Join(errors.New("the UDP port of the listen address cannot be used; choose another port, or set -webtransport=false to do without"), listener.Close(), store.Close())
		}
	}
	if err := runtime.Start(ctx); err != nil {
		for _, packets := range packets {
			_ = packets.Close()
		}
		return errors.Join(err, listener.Close(), store.Close())
	}
	go func() {
		defer close(savesEnded)
		saver.Run(saves)
	}()
	go func() {
		defer close(gameEnded)
		world.Run(running)
	}()
	if files != nil {
		go files.Watch(running, time.Minute, func(news certificate.News) { tellCertificate(logger, news) })
	}
	if len(hosting.Proxies) > 0 {
		logger.Event(ctx, slog.LevelWarn, "network", "server.unencrypted",
			"what the proxy and this server say to each other, passwords included, is not encrypted; the way between them must be private")
	}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener, packets...) }()
	logger.Event(ctx, slog.LevelInfo, "lifecycle", "server.listening", "players can log in and walk around")
	runtime.SetReady("players can walk around and see each other")
	select {
	case <-ctx.Done():
	case failure = <-served:
	}
	shutdownContext, stop := context.WithTimeout(context.Background(), settings.ShutdownTimeout)
	defer stop()
	return errors.Join(failure, runtime.Shutdown(shutdownContext))
}

// listenPackets opens the UDP port with the same number. For this computer
// alone it opens it for IPv4 and IPv6: of the two addresses of "localhost",
// Chrome uses only ::1 for WebTransport and Firefox only 127.0.0.1.
func listenPackets(address net.Addr) ([]net.PacketConn, error) {
	first, err := net.ListenPacket("udp", address.String())
	if err != nil {
		return nil, err
	}
	all := []net.PacketConn{first}
	listening, err := netip.ParseAddrPort(address.String())
	if err != nil {
		return all, nil
	}
	other := netip.IPv6Loopback()
	switch listening.Addr() {
	case netip.AddrFrom4([4]byte{127, 0, 0, 1}):
	case netip.IPv6Loopback():
		other = netip.AddrFrom4([4]byte{127, 0, 0, 1})
	default:
		return all, nil
	}
	// Without it, browsers that want this one use a WebSocket.
	if second, err := net.ListenPacket("udp", netip.AddrPortFrom(other, listening.Port()).String()); err == nil {
		all = append(all, second)
	}
	return all, nil
}
