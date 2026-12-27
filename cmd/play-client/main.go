// Command play-client is a small browser stand-in for trying the server: it
// logs in or registers, makes and chooses a character, fetches the world around the player, walks, cuts the line and comes
// back. Like a browser it foresees each step from what it was told.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/passwordinput"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
	"golang.org/x/sync/errgroup"
)

const patience = 15 * time.Second

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string, stdin io.Reader, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("play-client", flag.ContinueOnError)
	flags.SetOutput(stderr)
	server := flags.String("server", "ws://127.0.0.1:13327/v1/play", "server address")
	origin := flags.String("origin", "", "page to claim to be (default: the server's own address)")
	way := flags.String("way", "", "websocket or webtransport (default: WebTransport if it works, as browsers do)")
	name := flags.String("name", "", "account name")
	registers := flags.Bool("register", false, "create the account, with an invite code that is asked for")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if *name == "" || flags.NArg() != 0 || *way != "" && *way != overSocket && *way != overTransport {
		return errors.New("usage: play-client -name NAME [-register] [-server ADDRESS] [-origin PAGE] [-way websocket|webtransport]")
	}
	address, err := url.Parse(*server)
	if err != nil || (address.Scheme != "wss" && address.Scheme != "ws") {
		return errors.New("the server address must start with ws:// or wss://")
	}
	if ip := net.ParseIP(address.Hostname()); address.Scheme == "ws" && address.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errors.New("the password would cross the network unprotected; use wss://")
	}
	if *origin == "" {
		*origin = "http" + strings.TrimPrefix(address.Scheme, "ws") + "://" + address.Host
	}
	stdout = &lockedWriter{writer: stdout} // What others do is reported at any time.
	lines := bufio.NewReader(stdin)
	invite := ""
	if *registers {
		if invite, _, err = passwordinput.Read(stdin, lines, stderr, "Invite code: "); err != nil {
			return errors.New("the invite code could not be read")
		}
	}
	password, typed, err := passwordinput.Read(stdin, lines, stderr, "Password: ")
	if err != nil {
		return err
	}
	first := &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Login{Login: &playv1alpha1.Login{Name: *name, Password: password}}}
	if *registers {
		if typed {
			again, _, err := passwordinput.Read(stdin, lines, stderr, "Password again: ")
			if err != nil {
				return err
			}
			if again != password {
				return errors.New("the passwords differ")
			}
		}
		first = &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Register{Register: &playv1alpha1.Register{Invite: strings.TrimSpace(invite), Name: *name, Password: password}}}
	}

	pieces := *address
	pieces.Scheme = "http" + strings.TrimPrefix(address.Scheme, "ws")
	pieces.Path, pieces.RawQuery = "/v1/pieces/", ""
	client := &client{way: *way, address: address.String(), pieces: pieces.String(), origin: *origin, output: stdout, kept: make(map[twpiece.Name]*twpiece.Piece)}
	client.news = make(chan struct{}, 1)
	defer client.cut()
	if err := client.enter(first); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "Logged in.")
	if err := client.look(); err != nil {
		return err
	}
	const help = "Type go X Y, use, look, weather, cut, back or quit; at the list make LOOK NAME [OPTION=VALUE ...], name NUMBER NAME or enter NUMBER, and leave to get there. Type help for what to do with items, in fights and with people."
	fmt.Fprintln(stdout, help)
	for {
		line, err := lines.ReadString('\n')
		words := strings.Fields(line)
		command := ""
		if len(words) > 0 {
			command = words[0]
		}
		isChoice := false
		if command != "" {
			var refusal error
			if isChoice, refusal = client.choose(words); refusal != nil {
				fmt.Fprintln(stdout, "That does not work:", refusal)
			}
			if !isChoice {
				if isChoice, refusal = client.handle(words); refusal != nil {
					fmt.Fprintln(stdout, "That does not work:", refusal)
				}
			}
			if !isChoice {
				if isChoice, refusal = client.handleFight(words); refusal != nil {
					fmt.Fprintln(stdout, "That does not work:", refusal)
				}
			}
			if !isChoice {
				if isChoice, refusal = client.handleWeather(words); refusal != nil {
					fmt.Fprintln(stdout, "That does not work:", refusal)
				}
			}
			if !isChoice {
				if isChoice, refusal = client.handleTalk(words); !isChoice {
					isChoice, refusal = client.handleTrade(words)
				}
				if refusal != nil {
					fmt.Fprintln(stdout, "That does not work:", refusal)
				}
			}
		}
		switch command {
		case "go":
			var x, y int64
			if _, err := fmt.Sscan(strings.Join(words[1:], " "), &x, &y); err != nil {
				fmt.Fprintln(stdout, "Type go and a tile, such as go 36 1651.")
			} else if err := client.walkTo(x, y); err != nil {
				fmt.Fprintln(stdout, "You stay here:", err)
			}
		case "use":
			if err := client.useExit(); err != nil {
				fmt.Fprintln(stdout, "Nothing happens:", err)
			}
		case "look":
			if err := client.look(); err != nil {
				return err
			}
		case "cut":
			client.cut()
			fmt.Fprintln(stdout, "The line is cut. The character waits.")
		case "back":
			if err := client.enter(&playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Resume{
				Resume: &playv1alpha1.Resume{Token: client.token}}}); err != nil {
				return err
			}
			fmt.Fprintln(stdout, "Back again, without the password.")
			if err := client.look(); err != nil {
				return err
			}
		case "quit":
			return nil
		case "":
		default:
			if !isChoice {
				fmt.Fprintln(stdout, help)
			}
		}
		if err != nil {
			return nil // The input has ended.
		}
	}
}

type lockedWriter struct {
	mu     sync.Mutex
	writer io.Writer
}

func (locked *lockedWriter) Write(data []byte) (int, error) {
	locked.mu.Lock()
	defer locked.mu.Unlock()
	return locked.writer.Write(data)
}

type client struct {
	way, address, pieces, origin string
	output                       io.Writer
	token                        []byte
	line                         line
	ended                        chan struct{}

	// kept is what the browser's cache would hold.
	kept map[twpiece.Name]*twpiece.Piece
	picture
	choice
	belongings
	arms
	tales
	looks
	shop
	climate
}

// look fetches the pieces around the character and says what is there.
func (client *client) look() error {
	size, fetched, err := client.fetchMissing()
	if err != nil {
		return err
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	if client.arrived == nil && client.list != nil {
		client.showList()
		return nil
	}
	if client.arrived == nil {
		fmt.Fprintln(client.output, "This server has no world.")
		return nil
	}
	at := client.at.Tile()
	fmt.Fprintf(client.output, "You are in %q: %s, level %d, tile %d,%d. The music is %q.\n", client.place.GetName(),
		client.arrived.GetPlane(), client.level, at.X, at.Y, client.place.GetMusic())
	things, seen := 0, make(map[twpiece.Name]bool)
	for _, names := range client.chunks {
		for _, name := range names {
			if !seen[name] {
				seen[name] = true
				things += len(client.kept[name].Things)
			}
		}
	}
	fmt.Fprintf(client.output, "Around you are %d chunks with %d different pieces and %d things in them. Fetched %d pieces, %d bytes.\n",
		len(client.chunks), len(seen), things, fetched, size)
	for _, id := range slices.Sorted(maps.Keys(client.others)) {
		client.report(id, "is in sight at")
	}
	return nil
}

// fetchMissing gets the listed pieces that were not kept.
func (client *client) fetchMissing() (size, count int, err error) {
	client.mu.Lock()
	seen := make(map[twpiece.Name]bool)
	var missing []twpiece.Name
	for _, names := range client.chunks {
		for _, name := range names {
			if !seen[name] && client.kept[name] == nil {
				missing = append(missing, name)
			}
			seen[name] = true
		}
	}
	client.mu.Unlock()
	if len(missing) == 0 {
		return 0, 0, nil
	}
	size, err = client.fetch(missing)
	return size, len(missing), err
}

// fetch gets pieces, a few at a time as browsers do, and checks them.
func (client *client) fetch(names []twpiece.Name) (size int, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	transport := &http.Transport{MaxConnsPerHost: 6, MaxIdleConnsPerHost: 6}
	defer transport.CloseIdleConnections()
	browser := &http.Client{Transport: transport}
	pieces := make([]*twpiece.Piece, len(names))
	sizes := make([]int, len(names))
	var group errgroup.Group
	group.SetLimit(6)
	for index, name := range names {
		group.Go(func() error {
			data, err := client.get(ctx, browser, name)
			if err != nil {
				return fmt.Errorf("piece %s: %w", name, err)
			}
			sizes[index] = len(data)
			pieces[index], err = twpiece.Decode(data)
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return 0, err
	}
	client.mu.Lock()
	defer client.mu.Unlock()
	for index, name := range names {
		client.kept[name] = pieces[index]
		size += sizes[index]
	}
	return size, nil
}

func (client *client) get(ctx context.Context, browser *http.Client, name twpiece.Name) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, client.pieces+name.String(), nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Origin", client.origin)
	response, err := browser.Do(request)
	if err != nil {
		return nil, errors.New("the server cannot be reached")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the server answers %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, twpiece.MaxPieceBytes+1))
	if err != nil {
		return nil, errors.New("the connection broke")
	}
	if twpiece.NameOf(data) != name {
		return nil, errors.New("this is not what the name stands for")
	}
	return data, nil
}

// cut ends the connection without a word, as a lost network does.
func (client *client) cut() {
	if client.line != nil {
		client.line.cut()
		<-client.ended
		client.line = nil
	}
}

// enter opens a new connection and logs in or comes back.
func (client *client) enter(way *playv1alpha1.ClientMessage) error {
	client.cut()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	line, err := client.connect(ctx)
	if err != nil {
		return err
	}
	entered, hasWorld := false, false
	client.forget()
	client.mu.Lock()
	client.forgetFights()
	client.forgetTales()
	client.mu.Unlock()
	client.carried, client.money, client.load, client.isWhole = make(map[uint32]*playv1alpha1.Item), nil, nil, false
	features := []playv1alpha1.Feature{playv1alpha1.Feature_FEATURE_WORLD, playv1alpha1.Feature_FEATURE_WALKING, playv1alpha1.Feature_FEATURE_CHARACTERS,
		playv1alpha1.Feature_FEATURE_ITEMS, playv1alpha1.Feature_FEATURE_FIGHTING, playv1alpha1.Feature_FEATURE_SPEED, playv1alpha1.Feature_FEATURE_TALKING,
		playv1alpha1.Feature_FEATURE_TRADE, playv1alpha1.Feature_FEATURE_FIGURES, playv1alpha1.Feature_FEATURE_RESTING, playv1alpha1.Feature_FEATURE_DYES,
		playv1alpha1.Feature_FEATURE_WEATHER, playv1alpha1.Feature_FEATURE_CHOICES}
	defer func() {
		if !entered {
			line.cut()
		}
	}()
	if err := write(ctx, line, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Hello{Hello: &playv1alpha1.ClientHello{
		Features: features}}}); err != nil {
		return err
	}
	for !entered {
		message, err := read(ctx, line)
		if err != nil {
			return err
		}
		switch kind := message.GetMessage().(type) {
		case *playv1alpha1.ServerMessage_Hello:
			hasWorld = slices.Contains(kind.Hello.GetFeatures(), playv1alpha1.Feature_FEATURE_WORLD)
			client.serverHasItems = slices.Contains(kind.Hello.GetFeatures(), playv1alpha1.Feature_FEATURE_ITEMS)
			client.serverHasResting = slices.Contains(kind.Hello.GetFeatures(), playv1alpha1.Feature_FEATURE_RESTING)
			client.serverHasFights = slices.Contains(kind.Hello.GetFeatures(), playv1alpha1.Feature_FEATURE_FIGHTING)
			client.serverHasTalks = slices.Contains(kind.Hello.GetFeatures(), playv1alpha1.Feature_FEATURE_TALKING)
			client.done = 0
			client.list, client.refused, client.request = nil, nil, 0
			err = write(ctx, line, way)
		case *playv1alpha1.ServerMessage_LoggedIn:
			client.token = kind.LoggedIn.GetToken()
			err = write(ctx, line, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_TokenReceived{TokenReceived: &playv1alpha1.TokenReceived{}}})
			entered = err == nil && !hasWorld
		case *playv1alpha1.ServerMessage_Sight, *playv1alpha1.ServerMessage_Characters:
			client.hear(message)
			entered = true
		case *playv1alpha1.ServerMessage_LoginRefused:
			if seconds := kind.LoginRefused.GetRetrySeconds(); seconds > 0 {
				return fmt.Errorf("refused: %s, try again in %d s", kind.LoginRefused.GetReason(), seconds)
			}
			return fmt.Errorf("refused: %s", kind.LoginRefused.GetReason())
		default:
			client.hear(message)
			err = answer(ctx, line, message)
		}
		if err != nil {
			return err
		}
	}
	client.line, client.ended = line, make(chan struct{})
	go client.stay(line, client.ended)
	return nil
}

// stay takes in what the server says until the connection ends.
func (client *client) stay(line line, ended chan struct{}) {
	defer close(ended)
	for {
		message, err := read(context.Background(), line)
		if err == nil {
			client.hear(message)
			err = answer(context.Background(), line, message)
		}
		if err != nil {
			if goodbye := new(goodbyeError); errors.As(err, &goodbye) {
				fmt.Fprintln(client.output, goodbye)
			}
			return
		}
	}
}

type goodbyeError struct{ reason playv1alpha1.Goodbye_Reason }

func (goodbye *goodbyeError) Error() string {
	return fmt.Sprintf("the server said goodbye: %s", goodbye.reason)
}

func answer(ctx context.Context, line line, message *playv1alpha1.ServerMessage) error {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_AliveCheck:
		return write(ctx, line, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Alive{Alive: &playv1alpha1.Alive{Number: kind.AliveCheck.GetNumber()}}})
	case *playv1alpha1.ServerMessage_Goodbye:
		return &goodbyeError{kind.Goodbye.GetReason()}
	}
	return nil
}

func write(ctx context.Context, line line, message *playv1alpha1.ClientMessage) error {
	data, err := play.EncodeClient(message, play.MinimumClientMessageBytes)
	if err != nil {
		return err
	}
	if err := line.write(ctx, data, play.IsLatestFromClient(message)); err != nil {
		return errBroke
	}
	return nil
}

func read(ctx context.Context, line line) (*playv1alpha1.ServerMessage, error) {
	data, err := line.read(ctx)
	if errors.Is(err, play.ErrMalformed) {
		return nil, err
	}
	if err != nil {
		return nil, errBroke
	}
	return play.DecodeServer(data)
}
