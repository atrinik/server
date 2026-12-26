package main

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/atrinik/server/internal/accounts"
	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/playserver"
	"github.com/atrinik/server/internal/saving"
)

// guest is somebody at the command line of the client, who reads what it says
// and types the next line.
type guest struct {
	t      *testing.T
	input  *io.PipeWriter
	ended  chan error
	output lockedBuffer
	// began is when the guest came.
	began time.Time
	// beaten counts the creatures, and deaths those of the guest.
	beaten, deaths int
	// dares is the most dangerous kind that the guest attacks.
	dares string
}

type lockedBuffer struct {
	mu   sync.Mutex
	data bytes.Buffer
}

func (buffer *lockedBuffer) Write(data []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.data.Write(data)
}

// news returns what was written since the last time.
func (buffer *lockedBuffer) news() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	fresh := buffer.data.String()
	buffer.data.Reset() // A guest who stays for hours says a lot.
	return fresh
}

// arrive starts the client. The first lines are secret, so nobody logs them.
func arrive(t *testing.T, address, name string, secrets ...string) *guest {
	reader, writer := io.Pipe()
	one := &guest{t: t, input: writer, ended: make(chan error, 1), began: time.Now(), dares: "yellow"}
	arguments := []string{"-server", "ws://" + address + playserver.Path, "-name", name}
	if len(secrets) > 1 {
		arguments = append(arguments, "-register")
	}
	go func() {
		err := run(arguments, reader, &one.output, &one.output)
		reader.CloseWithError(io.ErrClosedPipe) // Whoever types on finds out.
		one.ended <- err
	}()
	for _, secret := range secrets {
		one.write(secret)
	}
	one.write("")
	return one
}

func (guest *guest) write(line string) {
	guest.t.Helper()
	if _, err := io.WriteString(guest.input, line+"\n"); err != nil {
		guest.t.Fatal(guest.output.news(), "The client has ended: ", <-guest.ended)
	}
}

// do types a line, and returns all that the client says until it takes the next
// one, which is only after it is done with this one.
func (guest *guest) do(format string, values ...any) string {
	guest.t.Helper()
	line := fmt.Sprintf(format, values...)
	guest.write(line)
	guest.write("")
	said := guest.output.news()
	if strings.Contains(said, errBroke.Error()) {
		guest.t.Fatal(line, ": ", said) // Typing on would never end.
	}
	if testing.Verbose() {
		fmt.Printf("%6.1f > %s\n", time.Since(guest.began).Seconds(), line)
		for text := range strings.Lines(said) {
			if !isChatter.MatchString(text) {
				fmt.Print("         ", text)
			}
		}
	}
	return said
}

var isChatter = regexp.MustCompile(`walks past|stands at|is here:|goes, last seen|is in sight at|^Of all|^Around you|^(Hit|Miss):|^  [a-z]+(\.[a-z]+)*: -?\d+$|^$`)

// must is do, but the client has to say all this.
func (guest *guest) must(line string, wants ...string) string {
	guest.t.Helper()
	said := guest.do("%s", line)
	for _, want := range wants {
		if !strings.Contains(said, want) {
			guest.t.Fatalf("%s: no %q in %s", line, want, said)
		}
	}
	return said
}

// find returns the numbers in brackets of the first line that fits.
func find(said, pattern string) []int {
	var found []int
	if match := regexp.MustCompile("(?m)" + pattern).FindStringSubmatch(said); match != nil {
		for _, text := range match[1:] {
			number, _ := strconv.Atoi(text)
			found = append(found, number)
		}
	}
	return found
}

func (guest *guest) must1(said, pattern string) int {
	guest.t.Helper()
	found := find(said, pattern)
	if len(found) == 0 {
		guest.t.Fatalf("no %q in %s", pattern, said)
	}
	return found[0]
}

func (guest *guest) copper() int { return guest.must1(guest.do("items"), `^You carry (\d+) copper`) }

func (guest *guest) health() (now, most int) {
	said := guest.do("self")
	guest.must1(said, `^Health (\d+)`)
	both := find(said, `^Health (\d+) of (\d+)`)
	return both[0], both[1]
}

func (guest *guest) level() int { return guest.must1(guest.do("self"), `, level (\d+) with`) }

// at says where the guest is.
func (guest *guest) at() (level, x, y int) {
	said := guest.do("look")
	guest.must1(said, `^You are in ".*": overworld, level (-?\d+)`)
	all := find(said, `^You are in ".*": overworld, level (-?\d+), tile (-?\d+),(-?\d+)`)
	return all[0], all[1], all[2]
}

// walk goes to a tile, or that close to it. The client finds a way only through
// what is in sight, so the guest goes on to whatever is nearest and new.
func (guest *guest) walk(x, y int, near float64) {
	guest.t.Helper()
	tried := map[[2]int]bool{}
	for {
		_, atX, atY := guest.at()
		away := func(to [2]int) float64 { return math.Hypot(float64(to[0]-x), float64(to[1]-y)) }
		if away([2]int{atX, atY}) <= near {
			return
		}
		next := [][2]int{{x, y}}
		for turn := range 16 {
			sin, cos := math.Sincos(float64(turn) * math.Pi / 8)
			for _, far := range []float64{4, 8, 12} {
				next = append(next, [2]int{atX + int(math.Round(far*cos)), atY + int(math.Round(far*sin))})
			}
		}
		slices.SortStableFunc(next, func(one, two [2]int) int { return cmp.Compare(away(one), away(two)) })
		if !slices.ContainsFunc(next, func(to [2]int) bool {
			if tried[to] {
				return false
			}
			tried[to] = true
			return !strings.Contains(guest.do("go %d %d", to[0], to[1]), "You stay here")
		}) || len(tried) > 1000 {
			guest.t.Fatal("no way to", x, y)
		}
	}
}

// talk begins a talk with somebody and gives these answers.
func (guest *guest) talk(name string, answers ...string) string {
	guest.t.Helper()
	said := guest.do("talk %d", guest.must1(guest.do("people"), `^  (\d+): `+name))
	for _, answer := range answers {
		said = guest.do("answer %d", guest.must1(said, `^  (\d+)\) `+answer))
	}
	return said
}

var dangers = []string{"unspecified", "grey", "green", "blue", "yellow", "orange", "red", "purple"}

// foe is somebody in sight who can be fought.
type foe struct {
	id, name string
	danger   int
	away     float64
}

var foeLine = regexp.MustCompile(`(?m)^  (\d+): (.*), (\w+), health \d+ %, ([\d.]+) tiles away`)

func (guest *guest) foes() []foe {
	var all []foe
	for _, one := range foeLine.FindAllStringSubmatch(guest.do("foes"), -1) {
		away, _ := strconv.ParseFloat(one[4], 64)
		all = append(all, foe{id: one[1], name: one[2], danger: slices.Index(dangers, one[3]), away: away})
	}
	slices.SortFunc(all, func(one, two foe) int {
		return cmp.Or(cmp.Compare(one.danger, two.danger), cmp.Compare(one.away, two.away))
	})
	return all
}

// hunt beats the creatures near a ladder that are not too dangerous, and takes
// what they leave, until enough says so. Whoever is not well, or sees somebody
// dangerous close by, goes up the ladder and rests.
func (guest *guest) hunt(ladder [2]int, places [][2]int, enough func() bool) {
	guest.t.Helper()
	worst := slices.Index(dangers, guest.dares)
	up := func() {
		for try := 0; try < 10; try++ {
			if level, _, _ := guest.at(); level == 0 {
				return
			}
			guest.do("go %d %d", ladder[0], ladder[1])
			guest.do("use")
		}
		guest.t.Fatal("no way out of the sewers")
	}
	for next := 0; !enough(); {
		if level, _, _ := guest.at(); level == 0 {
			guest.walk(ladder[0], ladder[1], 0)
			guest.do("rest")
			guest.must("use", "level -1")
		}
		foes := guest.foes()
		// Whoever is too dangerous must not be on the way.
		safe := 15.0
		for _, foe := range foes {
			if foe.danger > worst {
				safe = min(safe, foe.away-1)
			}
		}
		if now, most := guest.health(); now*3 < most*2 || safe < 2 {
			up()
			continue
		}
		best := slices.IndexFunc(foes, func(foe foe) bool { return foe.danger <= worst && foe.away < safe })
		if best < 0 {
			guest.do("go %d %d", places[next][0], places[next][1])
			next = (next + 1) % len(places)
			continue
		}
		said := guest.do("fight %s 25", foes[best].id)
		switch {
		case strings.Contains(said, "You died"):
			guest.deaths++
		case strings.Contains(said, "is gone."):
			guest.beaten++
			guest.gather()
		}
	}
	up()
}

// gather takes all from the corpses that lie close by.
func (guest *guest) gather() {
	corpse := regexp.MustCompile(`(?m)^  (\d+): corpse .* at tile (-?\d+),(-?\d+) on level -?\d+, ([\d.]+) tiles away`)
	for _, one := range corpse.FindAllStringSubmatch(guest.do("things"), -1) {
		if away, _ := strconv.ParseFloat(one[4], 64); away > 4 {
			continue
		}
		guest.do("go %s %s", one[2], one[3])
		said := guest.do("open %s", one[1])
		if strings.Contains(said, "REASON_TRAPPED") {
			said = guest.do("open %s", one[1]) // It hurts, but not much.
		}
		if strings.Contains(said, "Done.") {
			if len(find(said, `^Open is \d+, with ([1-9]\d*) items`)) > 0 {
				guest.do("takeall %s", one[1])
			}
			guest.do("close")
		}
	}
}

// sellAll sells to whoever trades now all that they take, but what is worn.
func (guest *guest) sellAll() {
	guest.t.Helper()
	line := regexp.MustCompile(`(?m)^  buys (\d+): `)
	carried := guest.do("items")
	for _, one := range line.FindAllStringSubmatch(guest.do("offers"), -1) {
		if number, _ := strconv.Atoi(one[1]); len(find(carried, fmt.Sprintf(`^  (%d): .*worn: `, number))) == 0 {
			guest.do("sell %s", one[1])
		}
	}
}

// leave goes back to the list. After a fight that takes half a minute.
func (guest *guest) leave() {
	guest.t.Helper()
	said := guest.do("leave")
	for try := 0; !strings.Contains(said, "1: "); try++ {
		if try == 45 {
			guest.t.Fatal("does not leave: ", said)
		}
		time.Sleep(time.Second)
		said = guest.do("look")
	}
}

// give changes what is saved of the guest, who leaves the world for it and
// enters again.
func (guest *guest) give(store *accounts.Store, change func(*character.State)) {
	guest.t.Helper()
	guest.leave()
	time.Sleep(3 * time.Second) // Until the server has saved it.
	state, err := store.Load(guest.t.Context(), 1)
	if err != nil || state.Self == nil {
		guest.t.Fatal(state, err)
	}
	change(&state)
	if err := store.Save(guest.t.Context(), []saving.Saved{{ID: 1, State: state, Changed: character.All}}); err != nil {
		guest.t.Fatal(err)
	}
	guest.must("enter 1", "You are in")
}

// buy buys what fits from somebody, and returns what it cost.
func (guest *guest) buy(pattern string) int {
	guest.t.Helper()
	before, said := guest.copper(), guest.do("offers")
	guest.must(fmt.Sprintf("buy %d", guest.must1(said, `^  (\d+): `+pattern)), "Done.")
	return before - guest.copper()
}

// Where the easiest rats are, each alone, around another ladder.
var (
	firstLadder = [2]int{10, 1653}
	firstRats   = [][2]int{{14, 1652}, {11, 1654}, {9, 1649}, {11, 1654}}
)

// TestPlayBrynknot plays the whole of Brynknot at the command line in the pack
// that ATRINIK_TEST_PACK names, as somebody who is new does: rats, trade, a
// spell, a death and its cure, and the quest with the treant. Nothing is faster
// than for players. Only the hours in which they save money and learn are left
// out, unless ATRINIK_SAVE_UP says for how long at most the guest does that.
func TestPlayBrynknot(t *testing.T) {
	pack := os.Getenv("ATRINIK_TEST_PACK")
	if pack == "" {
		t.Skip("no pack")
	}
	savesUp, _ := time.ParseDuration(os.Getenv("ATRINIK_SAVE_UP"))
	var log bytes.Buffer
	address, store, stop := serveOnce(t, t.TempDir(), pack, &log)
	defer stop()
	code, err := store.AddInvite(t.Context(), 1, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	new := arrive(t, address, "newcomer", code, "a long password", "a long password")
	time.Sleep(time.Second)
	said := new.do("look")
	new.must(fmt.Sprintf("make %d Mira", new.must1(said, `(\d+) human male`)), "1: Mira")
	new.must("enter 1", "Brynknot")
	note := func(text string) {
		t.Helper()
		t.Logf("after %3.0f min: %s; %d creatures beaten, %d deaths, level %d, %d copper", time.Since(new.began).Minutes(), text, new.beaten, new.deaths, new.level(), new.copper())
	}
	until := time.Now().Add(savesUp)
	// sell brings what was found to the smith.
	sell := func() {
		new.walk(22, 1667, 2)
		new.talk("Conbran")
		new.sellAll()
	}
	// earn beats rats and sells what they had, until the guest has so much.
	earn := func(copper int) {
		for trip := 0; trip == 0 || new.copper() < copper && time.Now().Before(until); trip++ {
			if trip > 0 {
				new.do("leaveshop")
				new.do("bye")
			}
			beaten, limit := new.beaten+1, time.Now().Add(10*time.Minute)
			if savesUp > 0 {
				beaten += 9
			}
			new.hunt(firstLadder, firstRats, func() bool { return new.beaten >= beaten || time.Now().After(limit) })
			sell()
			note("has sold what was found")
		}
	}

	// With bare hands, and then with a sword.
	earn(350)
	if new.beaten == 0 {
		t.Fatal("no rat was beaten with bare hands")
	}
	if new.copper() < 350 || savesUp == 0 {
		new.do("leaveshop")
		new.do("bye")
		new.give(store, func(state *character.State) { state.Self.Money += 8000 })
		sell()
	}
	new.buy(`shortsword`)
	new.must(fmt.Sprintf("wear %d", new.must1(new.do("items"), `^  (\d+): .*shortsword`)), "Done.")
	new.do("leaveshop")
	new.do("bye")
	note("has a sword")
	earn(600)
	new.do("leaveshop")
	new.do("bye")

	// The first spell.
	new.walk(36, 1659, 2)
	new.talk("Feldain")
	cost := new.buy(`.*magic bullet`)
	new.do("leaveshop")
	new.do("bye")
	new.must("spells", "magic bullet")
	note(fmt.Sprintf("has learned magic bullet for %d copper", cost))
	for try := 0; ; try++ {
		if try == 20 {
			t.Fatal("no rat for the spell")
		}
		if level, _, _ := new.at(); level == 0 {
			new.walk(firstLadder[0], firstLadder[1], 0)
			new.must("use", "level -1")
		}
		place := firstRats[try%len(firstRats)]
		new.do("go %d %d", place[0], place[1])
		if foes := new.foes(); len(foes) > 0 && foes[0].danger <= slices.Index(dangers, "yellow") && foes[0].away < 10 {
			if said := new.do("cast %d %s", new.must1(new.do("spells"), `^  (\d+): magic bullet`), foes[0].id); strings.Contains(said, "Done.") {
				break
			}
		}
	}
	new.do("fight")
	new.gather()

	// Too many rats, and what comes after. An earlier death must be over.
	for strings.Contains(new.do("self"), "effect weakness") {
		if level, _, _ := new.at(); level < 0 {
			new.walk(firstLadder[0], firstLadder[1], 0)
			new.do("use") // No rat bites upstairs.
		}
		time.Sleep(10 * time.Second)
	}
	for try := 0; !strings.Contains(new.do("self"), "effect weakness"); try++ {
		if try == 20 {
			t.Fatal("nothing kills the guest")
		}
		if level, _, _ := new.at(); level == 0 {
			new.walk(29, 1653, 0) // There is no way up again close by.
			new.do("use")
		}
		new.do("go 40 1646")
		new.do("go 46 1640")
		time.Sleep(10 * time.Second)
	}
	new.deaths++
	if level, x, y := new.at(); level != 0 || x != 36 || y != 1651 {
		t.Fatal("woke up at", level, x, y)
	}
	new.do("rest")
	_, weak := new.health()
	new.walk(49, 1638, 2)
	new.talk("Conuld Burch")
	cost = new.buy(`.*[Rr]emoval of depletion`)
	new.do("leaveshop")
	new.do("bye")
	if said := new.do("self"); strings.Contains(said, "effect weakness") {
		t.Fatal(said)
	}
	if _, most := new.health(); most <= weak {
		t.Fatal(most, "health, and", weak, "when weak")
	}
	note(fmt.Sprintf("has died, and was cured for %d copper", cost))

	// The quest. Nobody of a low level beats a treant.
	new.dares = "orange"
	for new.level() < 6 && time.Now().Before(until) {
		earn(1 << 30)
	}
	if new.level() < 6 {
		new.give(store, func(state *character.State) {
			state.Skills.List = append(slices.DeleteFunc(state.Skills.List, func(skill character.Skill) bool { return skill.Name == "skill_slash_weapons" }),
				character.Skill{Name: "skill_slash_weapons", Experience: 40_000})
		})
	}
	if level := new.level(); level < 6 {
		t.Fatal("still level", level)
	}
	new.walk(30, 1627, 2)
	new.talk("Melanye", "Why are you asking", "How did you know", "Your enchanted", "Sure")
	new.do("bye")
	new.must("journal", "Melanye")
	new.walk(82, 1646, 2)
	new.do("rest")
	for try := 0; !strings.Contains(new.do("items"), "Walking Stick"); try++ {
		if try == 10 {
			t.Fatal("the stick is not found")
		}
		for _, foe := range new.foes() {
			if foe.name == "evil treant" && foe.away < 4 {
				new.do("rest")
				if strings.Contains(new.do("fight %s", foe.id), "is gone.") {
					new.beaten++
				}
				break
			}
		}
		new.gather()
		time.Sleep(5 * time.Second)
	}
	new.walk(30, 1627, 2)
	before := new.copper()
	new.talk("Melanye", "Here it is")
	new.do("bye")
	if after := new.copper(); after != before+1000 { // ten silver coins
		t.Fatal("thanks:", after-before, "copper")
	}
	new.do("journal")
	note("has brought back the stick")

	// All of it is there the next time.
	level, copper := new.level(), new.copper()
	new.leave()
	new.must("enter 1", "You are in")
	new.must("spells", "magic bullet")
	new.must("items", "shortsword")
	if new.level() != level || new.copper() != copper {
		t.Error("something is lost")
	}
}
