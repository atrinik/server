package game

import (
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"testing"

	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/sight"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

func takesAlong(updates []Update, x, y int32) bool {
	state := said(updates, x, y)
	return state != nil && state.TakesAlong
}

func TestExitsAreToldWhenSeen(t *testing.T) {
	t.Parallel()
	player := enter(t)
	if !takesAlong(player.seen, 48, 1651) {
		t.Error("the pad in sight is not told")
	}
	for name, at := range map[string][2]int32{"a hidden pad": {54, 1651}, "a ladder, which has to be used": {38, 1658}} {
		player.put("overworld", 0, float64(at[0])-1.5, float64(at[1])+0.5)
		if takesAlong(player.seen, at[0], at[1]) {
			t.Error("told of", name)
		}
	}
	// The other pad is just too far away, then not. A wall is in between, then
	// not.
	for _, test := range []struct {
		x, y float64
		want bool
	}{{35.5, 1654.5, false}, {54.5, 1636.5, true}, {54.5, 1635.5, false}, {44.5, 1637.5, false}, {53.5, 1654.5, true}} {
		player.me().view.arrives = true
		if player.put("overworld", 0, test.x, test.y); takesAlong(player.seen, 54, 1654) != test.want {
			t.Errorf("from %v,%v it is told: %v", test.x, test.y, !test.want)
		}
	}
	// What was told stays, so it is not told again.
	player.walk(1, -127, 0)
	if said(player.seen, 54, 1654) != nil {
		t.Error("told twice")
	}
}

// ownGame is a game whose world the test may change.
func ownGame(t *testing.T) *player {
	t.Helper()
	town, err := world.Load(t.Context(), "../world/testdata/town.twpack")
	if err != nil {
		t.Fatal(err)
	}
	player := &player{T: t, game: New(Options{World: town})}
	player.visit = player.game.enter(1, 1)
	player.tick()
	return player
}

var automatic = []world.Exit{{To: world.Position{Plane: "hall"}, Automatic: true}}

func TestAnExitBehindADoorIsToldOnceItIsOpen(t *testing.T) {
	t.Parallel()
	player := ownGame(t)
	door := player.game.options.World.Level("overworld", 0).Spot(36, 1654)
	door.Exits = automatic
	player.me().view.arrives = true
	if player.tick(); said(player.seen, 36, 1654) == nil || takesAlong(player.seen, 36, 1654) {
		t.Fatal("the closed door is not told, or what it hides is")
	}
	player.game.open(door)
	player.me().view.hasMore = true // Look again.
	if player.tick(); !takesAlong(player.seen, 36, 1654) || !said(player.seen, 36, 1654).Open {
		t.Fatal("not told of the exit in the open door")
	}
	// The browser remembers it when the door is closed again.
	delete(player.game.doors, door)
	player.me().view.hasMore = true
	if player.tick(); !takesAlong(player.seen, 36, 1654) || said(player.seen, 36, 1654).Open {
		t.Fatal("forgotten")
	}
}

func TestSecretExitsStayUntold(t *testing.T) {
	t.Parallel()
	player := ownGame(t)
	cellar := player.game.options.World.Level("overworld", -1)
	// In the wall that lets people pass, and in the room behind it.
	wall, room := cellar.Spot(60, 1659), cellar.Spot(65, 1657)
	wall.Exits, room.Exits = automatic, automatic
	player.game.doors[room] = 1 << 30 // Open, so that no door hides it.
	for x := 57.5; x < 66; x += 0.5 {
		me := player.me()
		me.found, me.view.arrives = nil, true
		player.put("overworld", -1, x, 1658.5)
		if takesAlong(player.seen, 60, 1659) {
			t.Error("told of the exit in the wall from", x)
		}
		if told, isFound := takesAlong(player.seen, 65, 1657), len(player.me().found) > 0; told && !isFound || x == 63.5 && !told {
			t.Errorf("from %v the exit in the room is told: %v", x, told)
		}
	}
}

func TestAnExitInARoomShowsOnlyOnceItIsFound(t *testing.T) {
	t.Parallel()
	grid := newGame(t).gridOf("overworld")
	exit := &world.Spot{Plane: "overworld", Level: -1, X: 64, Y: 1658}
	eye := sight.Center(-1, 66, 1658)
	if grid.showsExit(eye, exit, nil) || !grid.showsExit(eye, exit, []int{0}) {
		t.Error("the room does not count")
	}
}

// TestExitsOfAWorld looks around from many places near every exit of a world,
// and compares what is told with the pack itself, read here once more. It
// takes the world that ATRINIK_TEST_PACK names, or else the town.
func TestExitsOfAWorld(t *testing.T) {
	t.Parallel()
	pack := cmp.Or(os.Getenv("ATRINIK_TEST_PACK"), "../world/testdata/town.twpack")
	places, err := world.LoadFrom(t.Context(), pack, world.Brynknot())
	if err != nil {
		t.Fatal(err)
	}
	exits := readExits(t, pack)
	player := &player{T: t, game: New(Options{World: places})}
	player.visit = player.game.enter(1, 1)
	player.tick()
	random := rand.New(rand.NewPCG(1, 2))
	told := make(map[exitTile]bool)
	looks := 0
	inOrder := slices.SortedFunc(maps.Values(exits), func(a, b *packExit) int {
		return cmp.Or(cmp.Compare(a.at.plane, b.at.plane), cmp.Compare(a.at.Level, b.at.Level), cmp.Compare(a.at.Y, b.at.Y), cmp.Compare(a.at.X, b.at.X))
	})
	for _, exit := range inOrder {
		level := places.Level(exit.at.plane, exit.at.Level)
		for look := range int32(60) {
			// The exit's own tile and those beside it, then any in reach.
			x, y := exit.at.X+look%3-1, exit.at.Y+look/3-1
			if look >= 9 {
				reach := 2 + random.Int32N(sightTiles-1)
				x, y = exit.at.X+random.Int32N(2*reach+1)-reach, exit.at.Y+random.Int32N(2*reach+1)-reach
			}
			if cell := level.Cell(int64(x), int64(y)); !cell.Ground || cell.Solid {
				continue
			}
			looks++
			me := player.me()
			me.found, me.view.arrives = nil, true
			player.put(exit.at.plane, exit.at.Level, float64(x)+0.5, float64(y)+0.5)
			pictures := make(map[Tile][]*twpiece.Piece)
			for _, update := range player.seen {
				for _, chunk := range update.Chunks {
					for _, name := range chunk.Names {
						pictures[Tile{chunk.Level, chunk.X, chunk.Y}] = append(pictures[Tile{chunk.Level, chunk.X, chunk.Y}], pieceOf(t, places, name))
					}
				}
			}
			for _, update := range player.seen {
				if update.Sight == nil {
					continue
				}
				for _, state := range update.Sight.Tiles {
					if !state.TakesAlong {
						continue
					}
					at := exitTile{exit.at.plane, state.Tile}
					known := exits[at]
					switch {
					case known == nil || known.pictures == nil:
						t.Fatalf("from %d,%d: told of %+v, where no visible exit works by itself", x, y, at)
					case known.isInPassage:
						t.Fatalf("from %d,%d: told of %+v in a wall that lets people pass", x, y, at)
					case !hasPicture(pictures[chunkOf(state.Tile)], state.Tile, known.pictures):
						t.Fatalf("from %d,%d: told of %+v, but no piece shows it", x, y, at)
					case !sight.Clear(player.game.gridOf(at.plane), sight.Center(exit.at.Level, int64(x), int64(y)), sight.Center(at.Level, int64(at.X), int64(at.Y))):
						t.Fatalf("from %d,%d: told of %+v, which is out of sight", x, y, at)
					}
					told[at] = true
				}
			}
		}
	}
	visible, untold := 0, 0
	for _, exit := range exits {
		switch {
		case exit.pictures == nil || exit.isInPassage:
			untold++
		case places.Level(exit.at.plane, exit.at.Level).Cell(int64(exit.at.X), int64(exit.at.Y)).Solid:
		case !told[exit.at]:
			t.Errorf("never told of %+v", exit.at)
		default:
			visible++
		}
	}
	t.Logf("%d looks: %d exits are told, %d must not be and are not", looks, visible, untold)
	if visible == 0 || untold == 0 {
		t.Error("the world does not have both")
	}
}

type exitTile struct {
	plane string
	Tile
}

// packExit is a tile with exits that work by themselves.
type packExit struct {
	at exitTile
	// pictures are those of the visible ones.
	pictures    []string
	isInPassage bool
}

func pieceOf(t *testing.T, places *world.World, name world.Name) *twpiece.Piece {
	t.Helper()
	stored, found := places.Piece(name)
	if !found {
		t.Fatal("a piece is missing")
	}
	piece, err := twpiece.Decode(stored.Plain)
	if err != nil {
		t.Fatal(err)
	}
	return piece
}

func hasPicture(pieces []*twpiece.Piece, tile Tile, pictures []string) bool {
	index := uint16(tile.Y&31*32 + tile.X&31)
	return slices.ContainsFunc(pieces, func(piece *twpiece.Piece) bool {
		return slices.ContainsFunc(piece.Things, func(thing twpiece.Thing) bool {
			picture, _ := piece.Looks[thing.Look].Fields["image"].(string)
			return thing.Tile == index && slices.Contains(pictures, picture)
		})
	})
}

// readExits reads the exits that work by themselves from a pack, without the
// code of the server.
func readExits(t *testing.T, path string) map[exitTile]*packExit {
	t.Helper()
	ctx := context.Background()
	pack, err := twpack.Open(ctx, path, twpack.Limits{MaxPackBytes: 1 << 30, MaxDecodedBytes: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	defer pack.Close()
	text := func(id uint32) string {
		text, found, err := pack.String(ctx, id)
		if err != nil || !found {
			t.Fatal("a text is missing", err)
		}
		return text
	}
	documents := make(map[string]map[string]any)
	var definition func(id string) map[string]any
	definition = func(id string) map[string]any {
		if known := documents[id]; known != nil {
			return known
		}
		row, found, err := pack.Definition(ctx, "proto", id)
		if err != nil || !found {
			t.Fatal("a definition is missing", err)
		}
		var document struct{ Fields map[string]any }
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			t.Fatal(err)
		}
		all := make(map[string]any)
		if base, _ := document.Fields["base"].(string); base != "" {
			for name, value := range definition(base) {
				all[name] = value
			}
		}
		for name, value := range document.Fields {
			all[name] = value
		}
		documents[id] = all
		return all
	}
	exits := make(map[exitTile]*packExit)
	for plane, err := range pack.Planes(ctx) {
		if err != nil {
			t.Fatal(err)
		}
		for number, err := range pack.Layers(ctx, plane.ID) {
			if err != nil {
				t.Fatal(err)
			}
			for key, err := range pack.ChunkKeys(ctx, plane.ID, number) {
				if err != nil {
					t.Fatal(err)
				}
				chunk, _, err := pack.Chunk(ctx, plane.ID, number, key.CX, key.CY)
				if err != nil {
					t.Fatal(err)
				}
				passages := make(map[uint16]bool)
				here := make(map[uint16]*packExit)
				for index := range chunk.Objects {
					object := &chunk.Objects[index]
					base := definition(text(object.Proto))
					own := make(map[string]any)
					for _, field := range object.Fields {
						switch field.Kind {
						case twpack.FieldBool:
							own[text(field.Name)] = field.Bool
						case twpack.FieldInteger:
							own[text(field.Name)] = float64(field.Integer)
						case twpack.FieldNumber:
							own[text(field.Name)] = field.Number
						case twpack.FieldString:
							own[text(field.Name)] = text(field.String)
						}
					}
					get := func(name string) any {
						if value, isOwn := own[name]; isOwn {
							return value
						}
						return base[name]
					}
					is := func(name string) bool { return get(name) == true }
					kind := get("kind")
					if (kind == "wall" || kind == "misc") && is("blocks_view") && !is("blocks_movement") {
						passages[object.Tile] = true
					}
					rate, _ := get("actions_per_second").(float64)
					if kind != "exit" || object.Portal == nil || !is("works_when_walked_on") && rate <= 0 {
						continue
					}
					if here[object.Tile] == nil {
						here[object.Tile] = &packExit{at: exitTile{plane.ID, Tile{number,
							int32(key.CX*32) + int32(object.Tile%32), int32(key.CY*32) + int32(object.Tile/32)}}}
					}
					if !is("is_invisible") && !is("is_secret") && !is("is_hidden_from_players") {
						picture, _ := get("image").(string)
						here[object.Tile].pictures = append(here[object.Tile].pictures, picture)
					}
				}
				for tile, exit := range here {
					exit.isInPassage = passages[tile]
					exits[exit.at] = exit
				}
			}
		}
	}
	return exits
}
