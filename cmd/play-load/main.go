// Command play-load measures whether the server keeps its pace: it runs one
// with many simulated players, who connect as browsers do and walk, and says
// how long the ticks took. The players are a process of their own, so that
// their work does not count as the server's.
package main

import (
	"cmp"
	"context"
	crand "crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/config"
	"github.com/atrinik/server/internal/game"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/observability"
	"github.com/atrinik/server/internal/playserver"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/weather"
	"github.com/atrinik/server/internal/world"
)

const (
	origin = "http://localhost"
	// spreadTicks is how long everybody walks before the measurement, as fast
	// as the server can, because all begin on one spot.
	spreadTicks = 1200
	// settling is left out of the measurement, or less if that is shorter.
	// Everybody has just arrived.
	settling = 5 * time.Second
	// patience is how much longer a measurement may take until all that it is
	// about has happened.
	patience    = time.Minute
	mostPlayers = 5000
	// strongExperience is about level 10.
	strongExperience = 200_000
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type settings struct {
	pack    string
	start   string
	players int
	time    time.Duration
	crowd   bool
	items   bool
	fights  bool
	talks   bool
	trades  bool
	shots   bool
	gear    bool
	dress   bool
	dyes    bool
	looks   bool
	rests   bool
	weather bool
	snow    bool
	profile string
	connect string
	state   string
}

// talksTo says whether the player with this number, from 1, stands beside
// somebody and talks. One in five does.
func (settings settings) talksTo(number int) bool { return settings.talks && number%5 == 0 }

func run(ctx context.Context, arguments []string, stdout, stderr io.Writer) error {
	var settings settings
	flags := flag.NewFlagSet("play-load", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&settings.pack, "pack", "", "compiled world `file`")
	flags.StringVar(&settings.start, "start", "", "`tile` where everybody begins, as plane,level,x,y (default: Brynknot)")
	flags.IntVar(&settings.players, "players", 500, "simulated players")
	flags.DurationVar(&settings.time, "time", time.Minute, "how long to measure")
	flags.BoolVar(&settings.crowd, "crowd", false, "everybody stays on one spot, and walks there")
	flags.BoolVar(&settings.items, "items", false, "everybody also takes and drops something twice a second")
	flags.BoolVar(&settings.fights, "fights", false, "everybody stays beside a place where creatures appear, and attacks the nearest one")
	flags.BoolVar(&settings.talks, "talks", false, "one in five stays beside somebody, and says something twice a second")
	flags.BoolVar(&settings.trades, "trades", false, "like -talks with traders: they also buy or sell something twice a second")
	flags.BoolVar(&settings.shots, "shots", false, "like -fights, but they shoot arrows or cast spells twice a second instead")
	flags.BoolVar(&settings.gear, "gear", false, "everybody wears something everywhere, and sees what others wear")
	flags.BoolVar(&settings.dress, "dress", false, "like -gear, and everybody puts something on or takes it off twice a second")
	flags.BoolVar(&settings.dyes, "dyes", false, "like -gear, and everybody dyes something that is worn twice a second")
	flags.BoolVar(&settings.looks, "looks", false, "like -gear, and everybody has chosen all that can be chosen for a look")
	flags.BoolVar(&settings.rests, "rests", false, "everybody stands still, and sits down or stands up twice a second")
	flags.BoolVar(&settings.weather, "weather", false, "everybody is told of the weather, and a thunderstorm with fog is everywhere")
	flags.BoolVar(&settings.snow, "snow", false, "as -weather, with a snow storm and deep snow")
	flags.StringVar(&settings.profile, "cpuprofile", "", "write what the server spends its time on to a `file` for go tool pprof")
	flags.StringVar(&settings.state, "state", "", "`folder` on the disk to save to, for a while (default: that for temporary files)")
	flags.StringVar(&settings.connect, "connect", "", "only for play-load itself: be the players of this server")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 || settings.players < 1 || settings.players > mostPlayers || settings.time <= 0 || (settings.pack == "") == (settings.connect == "") {
		return errors.New("usage: play-load -pack FILE [-start TILE] [-players NUMBER] [-time DURATION] [-crowd] [-items] [-fights] [-talks] [-trades] [-shots] [-gear] [-dress] [-dyes] [-looks] [-rests] [-weather] [-snow] [-state FOLDER] [-cpuprofile FILE]")
	}
	settings.weather = settings.weather || settings.snow
	settings.talks = settings.talks || settings.trades
	settings.fights = settings.fights || settings.shots
	settings.gear = settings.gear || settings.dress || settings.dyes || settings.looks
	kinds := 0
	for _, is := range []bool{settings.fights, settings.talks, settings.dress, settings.dyes, settings.rests} {
		if is {
			kinds++
		}
	}
	if kinds > 1 || kinds == 1 && settings.items && !settings.talks {
		return errors.New("nobody does two of these: -items, -fights or -shots, -talks or -trades, -dress, -dyes, -rests; only -items goes with -talks and -trades, for those who do not talk")
	}
	if settings.shots && settings.players < 2 || settings.talks && settings.players < 5 {
		return errors.New("too few players: -shots needs 2, one with a bow and one with a spell, and -talks and -trades need 5, of whom one talks")
	}
	if settings.connect != "" {
		return playAll(ctx, settings)
	}
	return measure(ctx, settings, stdout, stderr)
}

// everybody may log in, as whom the name says. The rest is the real store.
type everybody struct{ *accounts.Store }

func (everybody) Authenticate(_ context.Context, name, _ string) (session.Account, error) {
	var number session.Account
	_, err := fmt.Sscan(name, &number)
	return number, err
}

// Characters gives each its own character, whosever that is in the store.
func (everybody) Characters(_ context.Context, account session.Account) ([]accounts.Character, error) {
	return []accounts.Character{{ID: session.Character(account), Name: fmt.Sprint("Player ", account)}}, nil
}

// openStore makes a store with so many characters, numbered from 1. They share
// a few accounts, because hashing passwords takes long.
func openStore(ctx context.Context, state string, players int) (store *accounts.Store, err error) {
	if store, err = accounts.Open(ctx, state); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, store.Close())
		}
	}()
	var account session.Account
	for number := range players {
		if number%accounts.MostCharacters == 0 {
			name, password := fmt.Sprint("load", number), crand.Text()
			if err := store.Add(ctx, name, password); err != nil {
				return nil, err
			}
			if account, err = store.Authenticate(ctx, name, password); err != nil {
				return nil, err
			}
		}
		if id, err := store.MakeCharacter(ctx, account, fmt.Sprint("Player ", number), "", nil); err != nil || id != session.Character(number+1) {
			return nil, errors.Join(errors.New("a character could not be made"), err)
		}
	}
	return store, nil
}

// measured collects what the loop reports.
type measured struct {
	mu                                              sync.Mutex
	on                                              bool
	walking, fights, creatures, paths, whole, items []time.Duration
	weather, copying, saving                        []time.Duration
	saved, failed                                   int
	awake, hunting                                  []int
	searches, places, waited                        int
}

func (measured *measured) ticked(ticked game.Ticked) {
	measured.mu.Lock()
	defer measured.mu.Unlock()
	if measured.on {
		measured.weather = append(measured.weather, ticked.Weather)
		measured.walking = append(measured.walking, ticked.Walking)
		measured.fights = append(measured.fights, ticked.Fights)
		measured.creatures = append(measured.creatures, ticked.Creatures)
		measured.paths = append(measured.paths, ticked.Paths)
		measured.items = append(measured.items, ticked.Items)
		measured.whole = append(measured.whole, ticked.All())
		measured.copying = append(measured.copying, ticked.Saving)
		measured.awake = append(measured.awake, ticked.Awake)
		measured.hunting = append(measured.hunting, ticked.Hunting)
		measured.searches += ticked.Searches
		measured.places += ticked.Places
		measured.waited += ticked.Waited
	}
}

func (measured *measured) reported(report saving.Report) {
	measured.mu.Lock()
	defer measured.mu.Unlock()
	if report.Err != nil {
		measured.failed++
	}
	if measured.on {
		measured.saving = append(measured.saving, report.Took)
		measured.saved += report.Characters
	}
}

func (measured *measured) turn(on bool) {
	measured.mu.Lock()
	defer measured.mu.Unlock()
	measured.on = on
}

// count returns how many ticks were measured.
func (measured *measured) count() uint64 {
	measured.mu.Lock()
	defer measured.mu.Unlock()
	return uint64(len(measured.whole))
}

// storm is the weather with a thunderstorm in all areas, or nil if nobody asks for it.
func storm(places *world.World, settings settings) (*weather.Sky, error) {
	if !settings.weather {
		return nil, nil
	}
	calendar := places.Calendar(places.Start().Plane)
	if calendar == nil {
		return nil, errors.New("-weather needs a world with a calendar")
	}
	var forced []weather.Forced
	deepest := uint8(100)
	for _, area := range places.WeatherAreas() {
		wanted := weather.Forced{Area: area.ID, Strengths: [weather.Wind]uint8{weather.Rain: 100, weather.Fog: 100}}
		if settings.snow {
			wanted.Strengths, wanted.Depth = [weather.Wind]uint8{weather.Snow: 100, weather.Fog: 100}, &deepest
		}
		forced = append(forced, wanted)
	}
	return weather.New(places.WeatherAreas(), weather.Secret{}, calendar.When(weather.Date{Year: 3, Month: 1, Day: 5}), forced)
}

func measure(ctx context.Context, settings settings, stdout, stderr io.Writer) (failure error) {
	beginning, err := config.WorldConfig{Start: settings.start}.StartTile()
	if err != nil {
		return err
	}
	if beginning == nil {
		beginning = world.Brynknot()
	}
	places, err := world.LoadFrom(ctx, settings.pack, beginning)
	if err != nil {
		return err
	}
	logger, err := observability.NewLogger(stderr, "human")
	if err != nil {
		return err
	}
	ticks, panics, won, lost := &measured{}, atomic.Int64{}, atomic.Int64{}, atomic.Int64{}
	state, err := os.MkdirTemp(settings.state, "play-load-")
	if err != nil {
		return errors.New("no folder can be made for the characters")
	}
	defer func() { failure = errors.Join(failure, os.RemoveAll(state)) }()
	store, err := openStore(ctx, state, settings.players)
	if err != nil {
		return err
	}
	defer func() { failure = errors.Join(failure, store.Close()) }()
	saver := saving.New(saving.Options{Store: store, Reported: ticks.reported, Working: func(bool) {}})
	sky, err := storm(places, settings)
	if err != nil {
		return err
	}
	running := game.New(game.Options{World: places, Sky: sky, Save: saver.Take, Ticked: ticks.ticked, Panicked: func() { panics.Add(1) }, Fought: func(_ int64, isWon bool) {
		if isWon {
			won.Add(1)
		} else {
			lost.Add(1)
		}
	}})
	if err := spread(running, places, settings); err != nil {
		return err
	}

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return errors.New("no address is free on this computer")
	}
	metrics := observability.DefaultRegistry()
	server := playserver.New(playserver.Options{
		Accounts: everybody{store}, Saver: saver, World: places, Game: running, Origins: []string{origin}, Logger: logger, Metrics: metrics,
		// Those of the real server, except that all come from one address.
		Limits: playserver.Limits{
			Connections: settings.players, ConnectionsPerAddress: settings.players, WaitingPerAddress: settings.players,
			FailedLoginsPerName: 5, FailedLoginsPerSource: settings.players,
			MessageBytes: 4 << 10, MessagesPerSecond: 20, MessageBurst: 40, StepsPerSecond: 40, StepBurst: 80,
			Login: 30 * time.Second, Silence: 15 * time.Second, AliveEvery: 5 * time.Second, Write: 10 * time.Second, Resume: 30 * time.Second,
			PieceRequests: 500, PieceRequestsPerSecond: 50,
		},
	})
	loop, stopLoop := context.WithCancel(ctx)
	saves, stopSaves := context.WithCancel(context.Background())
	ended, savesEnded := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(savesEnded)
		saver.Run(saves)
	}()
	go func() {
		defer close(ended)
		running.Run(loop)
	}()
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	defer func() {
		closing, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		failure = errors.Join(failure, server.StopAdmission(closing), server.Drain(closing), <-served)
		stopLoop()
		<-ended
		failure = errors.Join(failure, saver.Finish(closing))
		stopSaves()
		<-savesEnded
	}()

	self, err := os.Executable()
	if err != nil {
		return err
	}
	others, stopPlayers := context.WithCancel(ctx)
	defer stopPlayers()
	command := exec.CommandContext(others, self, "-connect", listener.Addr().String(), "-players", fmt.Sprint(settings.players), fmt.Sprintf("-crowd=%t", settings.crowd), fmt.Sprintf("-items=%t", settings.items), fmt.Sprintf("-fights=%t", settings.fights), fmt.Sprintf("-talks=%t", settings.talks), fmt.Sprintf("-trades=%t", settings.trades), fmt.Sprintf("-shots=%t", settings.shots), fmt.Sprintf("-gear=%t", settings.gear), fmt.Sprintf("-dress=%t", settings.dress), fmt.Sprintf("-dyes=%t", settings.dyes), fmt.Sprintf("-looks=%t", settings.looks), fmt.Sprintf("-rests=%t", settings.rests), fmt.Sprintf("-weather=%t", settings.weather))
	command.Stdout, command.Stderr = stderr, stderr
	if err := command.Start(); err != nil {
		return err
	}
	playing := make(chan error, 1)
	go func() { playing <- command.Wait() }()
	wait := func(duration time.Duration) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-playing:
			return errors.Join(errors.New("the simulated players stopped early"), err)
		case <-time.After(duration):
			return nil
		}
	}
	for deadline := time.Now().Add(time.Minute); count(metrics, `atrinik_playing_clients`) < uint64(settings.players); {
		if time.Now().After(deadline) {
			return errors.New("not everybody could log in within a minute")
		}
		if err := wait(100 * time.Millisecond); err != nil {
			return err
		}
	}
	if err := wait(min(settling, settings.time)); err != nil {
		return err
	}

	// Each returns how many there were since now.
	told := func(kinds ...string) func() uint64 { return since(metrics, "atrinik_messages_sent_total", kinds) }
	asked := func(kinds ...string) func() uint64 { return since(metrics, "atrinik_messages_received_total", kinds) }
	done, refused := told("done", "dyed"), told("refused")
	speeches, journals, windows, trades := told("speech"), told("journal"), told("trade"), asked("accept", "sell")
	shots, casts := asked("shoot"), asked("cast")
	storms, flashes := told("weather"), told("lightning")
	const sent = `atrinik_packet_bytes_total{direction="out"}`
	before, start := count(metrics, sent), time.Now()
	if settings.profile != "" {
		file, err := os.Create(settings.profile)
		if err != nil {
			return err
		}
		defer file.Close()
		if err := pprof.StartCPUProfile(file); err != nil {
			return err
		}
		defer pprof.StopCPUProfile()
	}
	wonBefore, lostBefore := won.Load(), lost.Load()
	ticks.turn(true)
	var heap []uint64
	for part := range 11 {
		if part > 0 {
			if err := wait(settings.time / 10); err != nil {
				return err
			}
		}
		// Reading this stops the server for far less than a tick.
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		heap = append(heap, memory.HeapInuse)
	}
	// A second can be too short for a busy computer, and creatures that have been
	// shot take a while to come back.
	needed := map[string]func() uint64{
		"play for a tick":  ticks.count,
		"be told anything": func() uint64 { return count(metrics, sent) - before },
	}
	if settings.weather && !settings.snow {
		needed["see lightning"] = flashes
	}
	if settings.items || settings.shots || settings.dress || settings.dyes || settings.rests {
		needed["get anything done"] = done
	}
	switch {
	case settings.trades:
		needed["trade"], needed["open a trade window"] = trades, windows
	case settings.talks:
		needed["talk"] = speeches
	case settings.shots:
		needed["shoot"], needed["cast a spell"] = shots, casts
	}
	if err := waitForAll(needed, patience, wait); err != nil {
		return err
	}
	ticks.turn(false)
	took, bytes := time.Since(start), count(metrics, sent)-before

	expected := int(took / game.TickTime)
	fmt.Fprintf(stdout, "%d players for %s, %d ticks of %d\n", settings.players, took.Round(time.Second), len(ticks.whole), expected)
	fmt.Fprintf(stdout, "tick:      %s\nweather:   %s\nwalking:   %s\nfights:    %s\ncreatures: %s\npaths:     %s\nitems:     %s\ncopying:   %s\n", summary(ticks.whole), summary(ticks.weather), summary(ticks.walking), summary(ticks.fights), summary(ticks.creatures), summary(ticks.paths), summary(ticks.items), summary(ticks.copying))
	fmt.Fprintf(stdout, "saves beside the ticks: %d with %d characters, %s; %d failed\n", len(ticks.saving), ticks.saved, summary(ticks.saving), ticks.failed)
	fmt.Fprintf(stdout, "creatures awake: %s; after somebody: %s\n", between(ticks.awake), between(ticks.hunting))
	fmt.Fprintf(stdout, "searches for a way: %d, which looked at %d places; %d times one had to wait for the next tick\n", ticks.searches, ticks.places, ticks.waited)
	if settings.talks {
		fmt.Fprintf(stdout, "talks: %d speeches and %d changes of a journal\n", speeches(), journals())
	}
	if settings.trades {
		fmt.Fprintf(stdout, "trades: %d requests to buy or sell, %d messages about a trade window\n", trades(), windows())
	}
	if settings.shots {
		fmt.Fprintf(stdout, "shots: %d presses with bows, %d for spells, also those that came too early\n", shots(), casts())
	}
	if settings.items || settings.talks || settings.shots || settings.dress || settings.dyes || settings.rests {
		fmt.Fprintf(stdout, "requests: %d done, %d refused\n", done(), refused())
	}
	if settings.weather {
		fmt.Fprintf(stdout, "weather: %d messages, and %d about lightning\n", storms(), flashes())
	}
	if settings.fights {
		fmt.Fprintf(stdout, "fights: %d creatures and %d players have died\n", won.Load()-wonBefore, lost.Load()-lostBefore)
	}
	fmt.Fprintf(stdout, "to each player: %.1f kB/s\n", float64(bytes)/took.Seconds()/float64(settings.players)/1000)
	fmt.Fprintf(stdout, "memory in use, over time: %s MB\n", megabytes(heap))
	gone := settings.players - int(count(metrics, `atrinik_playing_clients`))
	fmt.Fprintf(stdout, "connections lost: %d, mistakes: %d\n", gone, panics.Load())
	return nil
}

// outfit is what shows most in each slot, with magic, of all that a new character
// can put on beside the rest, take off, and put on again.
func outfit(places *world.World) []character.Item {
	catalog, looks := places.Items(), places.ItemLooks()
	choices := make(map[string][]character.Item)
	bytes := make(map[string]int)
	for _, id := range catalog.Wearable() {
		for _, slot := range items.SlotsFor(catalog.Look(id).Fits) {
			one := character.Item{Definition: id, Count: 1, Slot: slot, Fields: character.Fields{"is_identified": true, "enchantment": json.Number("1"), "weight_kg": json.Number("0.1")}}
			bytes[id] = looks.Figure(items.Bring(catalog, &character.Items{List: []character.Item{one}}, 0, 1000)).Bytes
			if bytes[id] > 0 {
				choices[slot] = append(choices[slot], one)
			}
		}
	}
	var gear []character.Item
	for _, slot := range slices.Sorted(maps.Keys(choices)) {
		slices.SortStableFunc(choices[slot], func(a, b character.Item) int { return bytes[b.Definition] - bytes[a.Definition] })
		for _, one := range choices[slot] {
			if with := append(slices.Clone(gear), one); staysOn(catalog, with) {
				gear = with
				break
			}
		}
	}
	return gear
}

// pots are so many of each dye that they last for as long as it takes.
func pots(places *world.World) []character.Item {
	var all []character.Item
	for _, id := range places.Items().Pots() {
		all = append(all, character.Item{Definition: id, Count: 100_000, Fields: character.Fields{"weight_kg": json.Number("0"), "is_identified": true}})
	}
	return all
}

// staysOn says whether the last one goes off and on again, and all others stay.
func staysOn(catalog *items.Catalog, gear []character.Item) bool {
	var keys items.NewKeys
	carried := items.Bring(catalog, &character.Items{List: gear}, 0, 1000)
	carried.Number(&keys)
	last := carried.Stacks[len(gear)-1]
	carried, off := carried.TakeOff(last.Key)
	carried, on := carried.Wear(&keys, last.Key, last.Slot, 1)
	return off == items.None && on == items.None && !slices.ContainsFunc(carried.Stacks, func(stack items.Stack) bool { return stack.Slot == items.NoSlot })
}

// spread puts everybody into the world, before they have a connection.
func spread(running *game.Game, places *world.World, settings settings) error {
	random := rand.New(rand.NewPCG(1, 2))
	// So strong that most survive the creatures around them for a while.
	skills := &character.Skills{List: []character.Skill{{Name: "skill_unarmed", Experience: strongExperience}}}
	look := places.PlayerLook("")
	var gear []character.Item
	if settings.gear {
		if gear = outfit(places); len(gear) == 0 {
			return errors.New("nothing in this world shows when it is worn")
		}
		if settings.dyes {
			all := pots(places)
			if len(all) < 2 {
				return errors.New("this world has too few dyes")
			}
			gear = append(gear, all...)
		}
	}
	if settings.looks && !look.People.CanChoose() {
		return errors.New("nothing can be chosen for a look in this world")
	}
	visits, walkers := make([]*game.Visit, settings.players), make([]walker, settings.players)
	var dens, people []world.Position
	if settings.fights {
		dens = nearest(places, func(creature world.Creature) bool { return creature.Fighter != nil })
	}
	if settings.talks {
		people = nearest(places, func(creature world.Creature) bool {
			return creature.Talk != "" && (!settings.trades || creature.Trade != "")
		})
	}
	for index := range visits {
		state := &character.State{Skills: skills}
		if len(dens) > 0 {
			state.Self = &character.Self{At: character.Place(dens[index%len(dens)])}
		}
		if settings.shots {
			bow, arrow, spell := shooting(places)
			// Enough of all for as long as it takes.
			state.Skills = &character.Skills{List: append(slices.Clone(skills.List), character.Skill{Name: "skill_wizardry_spells", Experience: strongExperience})}
			state.Items = &character.Items{List: []character.Item{{Definition: bow, Count: 1, Slot: "ranged"}, {Definition: arrow, Count: 5000, Slot: "ammunition"}}}
			state.Spells = &character.Spells{List: []character.Spell{{Name: spell}}}
		}
		if settings.gear {
			state.Items = &character.Items{List: gear}
		}
		if settings.talksTo(index+1) && len(people) > 0 {
			state.Self = &character.Self{At: character.Place(people[index/5%len(people)]), Money: 10_000_000}
		}
		if settings.looks {
			self := state.Self
			if self == nil {
				self = game.Newborn(places)
			}
			self.Fields = chosen(look.People, index).Save(self.Fields)
			state.Self = self
		}
		// Every connection has a seat with a higher number, and takes over.
		visits[index] = running.Enter(game.Entry{ID: session.Character(index + 1), State: state, Fighter: look.Fighter, Look: look.Look, Strength: look.Strength, StartingItems: look.StartingItems, People: look.People})
		walkers[index].crowd = settings.crowd || settings.fights || settings.talksTo(index+1)
	}
	ticks := spreadTicks
	if settings.crowd || settings.fights {
		ticks = 1
	}
	for tick := range ticks {
		for index, visit := range visits {
			visit.Steps(uint32(tick+1), []game.Direction{walkers[index].next(random)})
			if _, err := visit.Take(); err != nil {
				return err
			}
		}
		running.Tick()
	}
	return nil
}

// chosen has something for every option, and not the same for everybody.
func chosen(people *looks.People, number int) looks.Choices {
	var choices looks.Choices
	for _, offer := range people.Offers {
		value := uint32(1<<24 | number)
		if count := len(offer.Values); count > 0 {
			value = offer.Values[number%count]
		}
		choices = append(choices, looks.Choice{Option: offer.Option, Value: value})
	}
	slices.SortFunc(choices, func(a, b looks.Choice) int { return cmp.Compare(a.Option, b.Option) })
	return choices
}

// shooting returns a bow, its arrows and a spell that flies, of the real world or
// of the one for tests.
func shooting(places *world.World) (bow, arrow, spell string) {
	bow, arrow, spell = "bow_short", "arrow", "spell_magic_bullet"
	if places.Items().Spell(spell) == nil {
		bow, spell = "bow", "secret_magic_dart"
	}
	return bow, arrow, spell
}

// nearest returns the places near the start where such creatures appear: as many
// as the players can fill with some company.
func nearest(places *world.World, isOne func(world.Creature) bool) []world.Position {
	const most = 100
	startX, startY := places.Start().Tile()
	away := func(at world.Position) int64 {
		x, y := at.Tile()
		return int64(x-startX)*int64(x-startX) + int64(y-startY)*int64(y-startY)
	}
	var found []world.Position
	for _, spawn := range places.Spawns() {
		if spawn.At.Plane == places.Start().Plane && slices.ContainsFunc(spawn.Creatures, isOne) {
			found = append(found, spawn.At)
		}
	}
	slices.SortStableFunc(found, func(one, two world.Position) int { return cmp.Compare(away(one), away(two)) })
	return found[:min(len(found), most)]
}

// walker decides where somebody goes.
type walker struct {
	crowd bool
	still bool
	steps int
	way   game.Direction
}

func (walker *walker) next(random *rand.Rand) game.Direction {
	if walker.still {
		return game.Direction{}
	}
	switch number := walker.steps; {
	case walker.crowd && number%4 == 2:
		// Back again, so that all stay on the spot.
		walker.way = game.Direction{X: -walker.way.X, Y: -walker.way.Y}
	case walker.crowd && number%4 == 0, !walker.crowd && (number == 0 || random.IntN(20) == 0):
		walker.way = game.Direction{X: int8(random.IntN(255) - 127), Y: int8(random.IntN(255) - 127)}
	}
	walker.steps++
	return walker.way
}

func summary(took []time.Duration) string {
	if len(took) == 0 {
		return "none"
	}
	sorted := slices.Sorted(slices.Values(took))
	over := func(limit time.Duration) int {
		index, _ := slices.BinarySearch(sorted, limit+1)
		return len(sorted) - index
	}
	at := func(part int) float64 { return sorted[min(len(sorted)*part/1000, len(sorted)-1)].Seconds() * 1000 }
	return fmt.Sprintf("half within %.1f ms, 99 of 100 within %.1f ms, 999 of 1000 within %.1f ms, longest %.1f ms; %d over 10 ms, %d over 50 ms",
		at(500), at(990), at(999), at(1000), over(10*time.Millisecond), over(game.TickTime))
}

func between(counts []int) string {
	if len(counts) == 0 {
		return "none"
	}
	sorted := slices.Sorted(slices.Values(counts))
	return fmt.Sprintf("%d to %d, half the time at least %d", sorted[0], sorted[len(sorted)-1], sorted[len(sorted)/2])
}

func megabytes(all []uint64) string {
	var text strings.Builder
	for _, one := range all {
		fmt.Fprintf(&text, "%d ", one>>20)
	}
	return strings.TrimSpace(text.String())
}

// waitForAll waits until all of this has happened, but not for longer than most.
// Without that, a measurement says nothing.
func waitForAll(needed map[string]func() uint64, most time.Duration, wait func(time.Duration) error) error {
	begun := time.Now()
	for _, what := range slices.Sorted(maps.Keys(needed)) {
		for needed[what]() == 0 {
			if time.Since(begun) >= most {
				return errors.New("nothing was measured: nobody could " + what)
			}
			if err := wait(50 * time.Millisecond); err != nil {
				return err
			}
		}
	}
	return nil
}

// since returns how to ask how many messages of these kinds there were since now.
func since(metrics *observability.Registry, name string, kinds []string) func() uint64 {
	sum := func() (all uint64) {
		for _, kind := range kinds {
			all += count(metrics, fmt.Sprintf("%s{kind=%q}", name, kind))
		}
		return all
	}
	before := sum()
	return func() uint64 { return sum() - before }
}

// count reads one line of the metrics.
func count(metrics *observability.Registry, line string) uint64 {
	text, err := metrics.OpenMetrics(1 << 20)
	if err != nil {
		return 0
	}
	for found := range strings.Lines(string(text)) {
		if value, ok := strings.CutPrefix(found, line+" "); ok {
			var number uint64
			_, _ = fmt.Sscan(value, &number)
			return number
		}
	}
	return 0
}

// isPositions says whether a message only has positions. The simulated players
// do not read those, because that is most of the work.
func isPositions(data []byte) bool {
	tag, _ := binary.Uvarint(data)
	return tag>>3 == positionsNumber
}
