package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	stepTime = time.Second / 20
	// repeated is how many steps go out in each message.
	repeated = 5
	// mostSearched bounds the search for a way.
	mostSearched = 100_000
	// late is when players begin to notice that an answer is missing.
	late = 100 * time.Millisecond
)

type tile struct {
	level int32
	x, y  int64
}

type step struct {
	number uint32
	x, y   int32
	after  spot // where the client foresaw it would end
	sent   time.Time
}

// picture is what the client knows from the server's messages, and the steps
// that it has foreseen.
type picture struct {
	mu      sync.Mutex
	arrived *playv1alpha1.Arrived
	place   *playv1alpha1.Place
	walker  walk.Walker
	speeds  []speed                 // that begin later
	chunks  map[tile][]twpiece.Name // by level and chunk
	tiles   map[tile]*playv1alpha1.Tile
	// opened has the doors that a step has opened which the server has not
	// confirmed yet.
	opened map[tile]bool

	spot             // where the character is, as far as foreseen
	base      spot   // and where the server last said it is
	last      uint32 // the last step that was sent
	confirmed uint32
	waiting   []step

	// others are the players and creatures in sight, by number, and names what
	// to call them.
	others map[uint32]spot
	names  map[uint32]string
	// heard has the newest tick of each. Positions can overtake each other.
	heard map[uint32]uint32
	// sights counts the messages about sight since the last arrival. Newer
	// positions of the character are kept until these have come too.
	sights uint32
	early  *playv1alpha1.Positions

	answers     []time.Duration // from sending a step until it was confirmed
	corrections int
	furthest    float64
	jumps       int // to another place, by an exit
}

func (picture *picture) forget() {
	picture.mu.Lock()
	defer picture.mu.Unlock()
	picture.arrived, picture.place = nil, nil
	picture.last, picture.confirmed, picture.waiting = 0, 0, nil
	picture.clear()
}

func (picture *picture) clear() {
	picture.chunks, picture.tiles = make(map[tile][]twpiece.Name), make(map[tile]*playv1alpha1.Tile)
	picture.opened = make(map[tile]bool)
	picture.others, picture.heard = make(map[uint32]spot), make(map[uint32]uint32)
	picture.names = make(map[uint32]string)
	picture.sights, picture.early = 0, nil
}

// hear takes in a message about the world.
func (client *client) hear(message *playv1alpha1.ServerMessage) {
	client.mu.Lock()
	defer client.mu.Unlock()
	defer func() {
		select {
		case client.news <- struct{}{}:
		default:
		}
	}()
	client.hearChoice(message)
	client.hearItems(message)
	client.hearFights(message)
	client.hearTales(message)
	client.hearTrade(message)
	client.hearLooks(message)
	client.hearWeather(message)
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Arrived:
		client.clear()
		client.lying, client.contents, client.open, client.speeds = make(map[uint32]*playv1alpha1.Thing), make(map[uint32]*playv1alpha1.Item), 0, nil
		client.last = max(client.last, kind.Arrived.GetSelf().GetLastStep())
		client.arrived = kind.Arrived
		rule := kind.Arrived.GetWalking()
		// The values were checked when the message was read.
		client.walker, _ = walk.New(walk.Body{Radius: rule.GetRadius(), Speed: rule.GetSpeed(), MaxClimb: rule.GetMaxClimb()})
		client.compare(kind.Arrived.GetSelf(), true)
	case *playv1alpha1.ServerMessage_Pieces:
		for _, chunk := range kind.Pieces.GetChunks() {
			at := tile{chunk.GetLevel(), int64(chunk.GetX()), int64(chunk.GetY())}
			delete(client.chunks, at)
			for _, name := range chunk.GetNames() {
				client.chunks[at] = append(client.chunks[at], twpiece.Name(name))
			}
			if len(chunk.GetNames()) == 0 {
				for known := range client.tiles {
					if (tile{known.level, known.x >> 5, known.y >> 5}) == at {
						delete(client.tiles, known)
					}
				}
			}
		}
	case *playv1alpha1.ServerMessage_Place:
		client.place = kind.Place
	case *playv1alpha1.ServerMessage_Sight:
		for _, told := range kind.Sight.GetTiles() {
			client.tiles[tile{told.GetLevel(), int64(told.GetX()), int64(told.GetY())}] = told
		}
		if change := kind.Sight.GetSpeed(); change != nil {
			rule := client.arrived.GetWalking()
			walker, _ := walk.New(walk.Body{Radius: rule.GetRadius(), Speed: change.GetSpeed(), MaxClimb: rule.GetMaxClimb()})
			client.speeds = append(client.speeds, speed{change.GetFromStep(), walker})
			fmt.Fprintf(client.output, "You walk %.2f tiles with each step now.\n", change.GetSpeed())
		}
		tick := kind.Sight.GetTick()
		for _, thing := range kind.Sight.GetThings() {
			if kind := thing.GetKind(); kind == playv1alpha1.Thing_KIND_ITEM || kind == playv1alpha1.Thing_KIND_CHEST || kind == playv1alpha1.Thing_KIND_CORPSE {
				client.lying[thing.GetId()] = thing
				continue
			}
			client.heard[thing.GetId()] = tick
			if thing.GetId() != client.arrived.GetOwnId() {
				client.others[thing.GetId()] = spotOf(thing.GetPosition())
				client.names[thing.GetId()] = nameOf(thing)
				client.report(thing.GetId(), "is here:")
			}
		}
		for _, id := range kind.Sight.GetGone() {
			delete(client.lying, id)
			if _, isKnown := client.others[id]; isKnown {
				client.report(id, "goes, last seen at")
				delete(client.others, id)
				delete(client.names, id)
			}
		}
		for _, moved := range kind.Sight.GetMoved() {
			client.heard[moved.GetId()] = tick
			if _, isOther := client.others[moved.GetId()]; isOther {
				client.others[moved.GetId()] = spotOf(moved.GetPosition())
				client.report(moved.GetId(), "stands at")
			}
			if moved.GetId() == client.arrived.GetOwnId() && len(client.waiting) == 0 {
				client.moveTo(spotOf(moved.GetPosition()), client.base, false)
			}
		}
		client.sights++
		if early := client.early; early != nil && early.GetSights() <= client.sights {
			client.early = nil
			client.compare(early.GetSelf(), false)
		}
	case *playv1alpha1.ServerMessage_Positions:
		if kind.Positions.GetArrival() != client.arrived.GetArrival() {
			return
		}
		for _, moved := range kind.Positions.GetMoved() {
			if before, isKnown := client.others[moved.GetId()]; isKnown && client.heard[moved.GetId()] <= kind.Positions.GetTick() {
				client.heard[moved.GetId()] = kind.Positions.GetTick()
				client.others[moved.GetId()] = spotOf(moved.GetPosition())
				// Not every step: only one in a few tiles.
				if client.others[moved.GetId()].at.Tile() != before.at.Tile() && (before.at.Tile().X+before.at.Tile().Y)%4 == 0 {
					client.report(moved.GetId(), "walks past")
				}
			}
		}
		switch self := kind.Positions.GetSelf(); {
		case self == nil:
		case kind.Positions.GetSights() <= client.sights:
			client.compare(self, false)
		case client.early.GetTick() <= kind.Positions.GetTick():
			client.early = kind.Positions
		}
	}
}

// nameOf says what to call a player or creature. The number tells those with
// the same name apart.
func nameOf(thing *playv1alpha1.Thing) string {
	if thing.GetKind() == playv1alpha1.Thing_KIND_PLAYER && thing.GetName() == "" {
		return fmt.Sprintf("Player %d", thing.GetId())
	}
	return fmt.Sprintf("%s (%d)", cmp.Or(thing.GetName(), "Something"), thing.GetId())
}

// report says something about another player or a creature.
func (client *client) report(id uint32, what string) {
	at := client.others[id]
	fmt.Fprintf(client.output, "%s %s tile %d,%d on level %d%s.\n", client.names[id], what, at.at.Tile().X, at.at.Tile().Y, at.level, client.distance(at))
}

// distance says how far away somebody is, if they are on the same level.
func (client *client) distance(from spot) string {
	if from.level != client.level {
		return ""
	}
	return fmt.Sprintf(", %.1f tiles away", math.Hypot(float64(from.at.X-client.at.X), float64(from.at.Y-client.at.Y))/walk.UnitsPerTile)
}

// spot is a place of the character.
type spot struct {
	level int32
	at    walk.Position
}

func spotOf(position *playv1alpha1.Position) spot {
	return spot{position.GetLevel(), walk.Position{X: int64(position.GetX()), Y: int64(position.GetY())}}
}

// compare goes on from where the server says the character is after a step. If
// that is not what the client foresaw, it counts as a correction.
func (client *client) compare(self *playv1alpha1.Self, isNew bool) {
	if self.GetLastStep() < client.confirmed {
		return
	}
	client.confirmed = self.GetLastStep()
	for len(client.speeds) > 0 && client.speeds[0].from <= client.confirmed+1 {
		client.walker, client.speeds = client.speeds[0].walker, client.speeds[1:]
	}
	expected := client.base
	for len(client.waiting) > 0 && client.waiting[0].number <= client.confirmed {
		expected = client.waiting[0].after
		client.answers = append(client.answers, time.Since(client.waiting[0].sent))
		client.waiting = client.waiting[1:]
	}
	client.moveTo(spotOf(self.GetPosition()), expected, isNew)
	// The steps that still wait touch their doors again. A door is solid for
	// the step that touches it.
	clear(client.opened)
	for index := range client.waiting {
		client.foresee(&client.waiting[index])
	}
}

func (client *client) moveTo(now, expected spot, isNew bool) {
	away := math.Hypot(float64(now.at.X-expected.at.X), float64(now.at.Y-expected.at.Y)) / walk.UnitsPerTile
	switch {
	case isNew || now.level != expected.level || away > 2:
		client.jumps++
	case away > 0:
		client.corrections++
		client.furthest = max(client.furthest, away)
	}
	client.base, client.spot = now, now
}

// foresee makes a step by the shared rule.
func (client *client) foresee(step *step) {
	after, touched := client.walkerFor(step.number).Step(client, client.at, step.x, step.y)
	client.at = after
	step.after = client.spot
	for _, at := range touched {
		door := tile{client.level, at.X, at.Y}
		if told := client.tiles[door]; told.GetDoor() == playv1alpha1.Tile_DOOR_CLOSED && !told.GetBlocked() {
			client.opened[door] = true
		}
	}
}

// WalkTile says what stops the player, by the rules of the protocol.
func (client *client) WalkTile(x, y int64) walk.Tile {
	return client.tileAt(x, y, false)
}

// tileAt is WalkTile, but can take every door that is not blocked as open.
func (client *client) tileAt(x, y int64, openDoors bool) walk.Tile {
	at := tile{client.level, x, y}
	told := client.tiles[at]
	isOpened := client.opened[at]
	isOpen := openDoors || isOpened || told.GetDoor() == playv1alpha1.Tile_DOOR_OPEN
	index := uint16(y&31*32 + x&31)
	found := walk.Tile{Solid: true}
	for _, name := range client.chunks[tile{client.level, x >> 5, y >> 5}] {
		piece := client.kept[name]
		if piece == nil {
			continue
		}
		ground, solid, holds := false, false, false
		var radius int32
		add := func(look twpiece.Look) {
			holds = true
			ground = ground || look.Tag == "ground"
			if look.Tag == "door" && isOpen {
				return
			}
			solid = solid || look.Body == twpiece.BodySquare
			if look.Body == twpiece.BodyRound {
				radius = int32(client.arrived.GetWalking().GetThingRadius())
			}
		}
		for _, grid := range piece.Ground {
			if look := grid[index]; look != 0 {
				add(piece.Looks[look-1])
				ground = true
			}
		}
		first, _ := slices.BinarySearchFunc(piece.Things, index, func(thing twpiece.Thing, index uint16) int { return int(thing.Tile) - int(index) })
		for _, thing := range piece.Things[first:] {
			if thing.Tile != index {
				break
			}
			add(piece.Looks[thing.Look])
		}
		if holds {
			found = walk.Tile{Height: piece.Heights[index], Solid: solid || !ground, Radius: radius}
		}
	}
	if told.GetBlocked() || told.GetDoor() == playv1alpha1.Tile_DOOR_CLOSED && !isOpen {
		found.Solid = true
	}
	return found
}

// isWay says whether the client may plan a way over a tile: also through doors
// that will open, or that it has not seen yet.
func (client *client) isWay(x, y int64) (height int32, ok bool) {
	found := client.tileAt(x, y, true)
	return found.Height, !found.Solid && found.Radius == 0
}

// findWay returns the tiles from here to there, without this one. It does not
// lead over an exit that takes players along, unless that is where to go.
func (client *client) findWay(to walk.TileXY) []walk.TileXY {
	from := client.at.Tile()
	came := map[walk.TileXY]walk.TileXY{from: from}
	for queue := []walk.TileXY{from}; len(queue) > 0 && len(came) < mostSearched; queue = queue[1:] {
		at := queue[0]
		if at == to {
			var way []walk.TileXY
			for ; at != from; at = came[at] {
				way = append(way, at)
			}
			slices.Reverse(way)
			return way
		}
		height, _ := client.isWay(at.X, at.Y)
		for _, side := range [...]walk.TileXY{{X: 1}, {X: -1}, {Y: 1}, {Y: -1}} {
			next := walk.TileXY{X: at.X + side.X, Y: at.Y + side.Y}
			if _, seen := came[next]; seen || next != to && client.tiles[tile{client.level, next.X, next.Y}].GetTakesAlong() {
				continue
			}
			if rises, ok := client.isWay(next.X, next.Y); ok && rises-height <= int32(client.arrived.GetWalking().GetMaxClimb()) {
				came[next] = at
				queue = append(queue, next)
			}
		}
	}
	return nil
}

// walkTo walks to the middle of a tile, with twenty steps a second. It stops
// where an exit takes the character along.
func (client *client) walkTo(x, y int64) error {
	if client.line == nil {
		return errors.New("the line is cut")
	}
	client.mu.Lock()
	if client.arrived == nil {
		client.mu.Unlock()
		return errors.New("you are not in the world")
	}
	way := client.findWay(walk.TileXY{X: x, Y: y})
	start, jumps, corrections := client.last, client.jumps, client.corrections
	isThere := client.at.Tile() == (walk.TileXY{X: x, Y: y})
	client.mu.Unlock()
	if way == nil && !isThere {
		return errors.New("there is no way that you can see")
	}
	ticker := time.NewTicker(stepTime)
	defer ticker.Stop()
	began := time.Now()
	stuck := 0
	for len(way) > 0 {
		client.mu.Lock()
		aimX, aimY := way[0].X*walk.UnitsPerTile+walk.UnitsPerTile/2-client.at.X, way[0].Y*walk.UnitsPerTile+walk.UnitsPerTile/2-client.at.Y
		before, jumped := client.at, client.jumps != jumps
		client.mu.Unlock()
		if jumped {
			break
		}
		away := math.Hypot(float64(aimX), float64(aimY))
		if away < walk.UnitsPerTile/5 {
			way = way[1:]
			continue
		}
		longest := max(aimX, -aimX, aimY, -aimY)
		if err := client.sendStep(int32(aimX*127/longest), int32(aimY*127/longest)); err != nil {
			return err
		}
		<-ticker.C
		client.mu.Lock()
		if stuck++; client.at != before {
			stuck = 0
		}
		client.mu.Unlock()
		if stuck > 20 {
			break
		}
		if _, _, err := client.fetchMissing(); err != nil {
			return err
		}
	}
	if err := client.stop(ticker); err != nil {
		return err
	}
	took := time.Since(began)
	client.mu.Lock()
	what := "You walked"
	if client.jumps != jumps {
		what = "An exit took you along after"
	} else if len(way) > 0 {
		what = "Something is in the way after"
	}
	fmt.Fprintf(client.output, "%s %d steps, %.1f s. The server corrected %d of them; the furthest correction so far is %.2f tiles.\n",
		what, client.last-start, took.Seconds(), client.corrections-corrections, client.furthest)
	if answers := slices.Sorted(slices.Values(client.answers)); len(answers) > 0 {
		onTime, _ := slices.BinarySearch(answers, answers[0]+late+1)
		fmt.Fprintf(client.output, "Of all %d answers, half came within %v and the last after %v; %d came more than %v after the fastest.\n",
			len(answers), answers[len(answers)/2].Round(time.Millisecond), answers[len(answers)-1].Round(time.Millisecond), len(answers)-onTime, late)
	}
	client.mu.Unlock()
	return client.look()
}

// stop repeats that the character stands still until the server knows.
func (client *client) stop(ticker *time.Ticker) error {
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); {
		if err := client.sendStep(0, 0); err != nil {
			return err
		}
		<-ticker.C
		client.mu.Lock()
		stands := len(client.waiting) == 0 || !slices.ContainsFunc(client.waiting, func(step step) bool { return step.x != 0 || step.y != 0 })
		if stands && client.confirmed > 0 {
			client.waiting = nil // Those that follow stand still too.
			client.mu.Unlock()
			return nil
		}
		client.mu.Unlock()
	}
	return errors.New("the server does not answer")
}

func (client *client) sendStep(x, y int32) error {
	client.mu.Lock()
	client.last++
	next := step{number: client.last, x: x, y: y, sent: time.Now()}
	client.foresee(&next)
	client.waiting = append(client.waiting, next)
	message := &playv1alpha1.Steps{Last: client.last}
	for _, step := range client.waiting[max(0, len(client.waiting)-repeated):] {
		message.Steps = append(message.Steps, &playv1alpha1.Step{X: step.x, Y: step.y})
	}
	client.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	return write(ctx, client.line, &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Steps{Steps: message}})
}

// useExit asks for the stair or portal under the character.
func (client *client) useExit() error {
	if client.line == nil {
		return errors.New("the line is cut")
	}
	client.mu.Lock()
	if client.arrived == nil {
		client.mu.Unlock()
		return errors.New("you are not in the world")
	}
	at, jumps := client.at.Tile(), client.jumps
	message := &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_UseExit{UseExit: &playv1alpha1.UseExit{
		Arrival: client.arrived.GetArrival(), Level: client.level, X: int32(at.X), Y: int32(at.Y)}}}
	before := tile{client.level, client.at.X, client.at.Y}
	client.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	defer cancel()
	if err := write(ctx, client.line, message); err != nil {
		return err
	}
	for range 20 {
		time.Sleep(stepTime)
		client.mu.Lock()
		moved := client.jumps != jumps || before != (tile{client.level, client.at.X, client.at.Y})
		client.mu.Unlock()
		if moved {
			return client.look()
		}
	}
	return errors.New("there is no exit for you here")
}
