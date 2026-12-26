package world

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

const testPack = "testdata/town.twpack"

func loadTown(t *testing.T) *World {
	t.Helper()
	world, err := Load(t.Context(), testPack)
	if err != nil {
		t.Fatal(err)
	}
	return world
}

func at(plane string, level int32, x, y int64) Position {
	return Position{Plane: plane, Level: level, X: middle(x), Y: middle(y)}
}

type place struct{ level, x, y int32 }

func places(chunks []Chunk) []place {
	var all []place
	for _, chunk := range chunks {
		all = append(all, place{chunk.Level, chunk.X, chunk.Y})
	}
	return all
}

func TestStart(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	if want := (Position{Plane: "overworld", X: 36*1024 + 512, Y: 1651*1024 + 512}); world.Start() != want {
		t.Fatal(world.Start())
	}
	// The name is the town's, and the music that of the island around it.
	if place := world.PlaceAt(world.Start()); place != (Place{"Test Town", "calm.ogg"}) {
		t.Fatal(place)
	}
}

func TestAround(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	meadow := []place{{0, 1, 51}, {-1, 1, 51}, {0, 2, 51}}
	for name, test := range map[string]struct {
		position Position
		want     []place
	}{
		// The chunk with nothing but the hidden room is not there at all.
		"the start":          {world.Start(), meadow},
		"the cellar":         {at("overworld", -1, 56, 1658), []place{{-1, 1, 51}, {0, 1, 51}, {0, 2, 51}}},
		"the false wall":     {at("overworld", -1, 60, 1658), []place{{-1, 1, 51}, {0, 1, 51}, {0, 2, 51}}},
		"the hidden room":    {at("overworld", -1, 62, 1658), []place{{-1, 1, 51}, {-1, 2, 51}, {0, 1, 51}, {0, 2, 51}}},
		"its other chunk":    {at("overworld", -1, 65, 1658), []place{{-1, 2, 51}, {-1, 1, 51}, {0, 2, 51}, {0, 1, 51}}},
		"above it":           {at("overworld", 0, 65, 1658), []place{{0, 2, 51}, {0, 1, 51}, {-1, 1, 51}}},
		"two chunks away":    {at("overworld", 0, 127, 1651), []place{{0, 2, 51}, {0, 1, 51}, {-1, 1, 51}}},
		"three chunks away":  {at("overworld", 0, 128, 1651), []place{{0, 2, 51}, {0, 6, 51}}},
		"west and north":     {at("overworld", 0, -1, 1599), []place{{0, 1, 51}, {-1, 1, 51}}},
		"six levels up":      {at("overworld", 6, 36, 1651), []place{{0, 1, 51}, {0, 2, 51}}},
		"seven levels up":    {at("overworld", 7, 36, 1651), nil},
		"another plane":      {at("hall", 0, 36, 1651), []place{{0, 1, 51}}},
		"an unknown plane":   {at("nowhere", 0, 36, 1651), nil},
		"the edge of it all": {Position{Plane: "overworld", X: -1 << 31, Y: 1<<31 - 1}, nil},
	} {
		if got := places(world.Around(test.position, world.RoomsAt(test.position))); !slices.Equal(got, test.want) {
			t.Errorf("%s: %v, want %v", name, got, test.want)
		}
	}
}

func TestHiddenRoomIsNotToldElsewhere(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	if len(world.cut.Rooms) != 1 || len(world.cut.Rooms[0].Pieces) != 2 {
		t.Fatal(world.cut.Rooms)
	}
	var secret []Name
	for _, piece := range world.cut.Rooms[0].Pieces {
		secret = append(secret, piece.Name)
	}
	inside := 0
	for level := int32(-1); level <= 0; level++ {
		for y := int64(1632); y < 1664; y++ {
			for x := int64(32); x < 96; x++ {
				position := at("overworld", level, x, y)
				if cell := world.Level("overworld", level).Cell(x, y); !cell.Ground || cell.Solid {
					continue // Nobody gets there.
				}
				_, hidden := world.cut.RoomAt(position.tile())
				told := 0
				for _, chunk := range world.Around(position, world.RoomsAt(position)) {
					for index, name := range chunk.Names {
						if !slices.Contains(secret, name) {
							if index != 0 {
								t.Fatal("an ordinary piece comes after a room's")
							}
							continue
						}
						told++
					}
				}
				if hidden {
					inside++
				}
				// One also looks in from the inner half of the passage, and
				// from the corner of the tree beside the room.
				looksIn := level == -1 && (x == 61 && y == 1658 || x == 62 && y == 1660)
				if want := map[bool]int{true: 2}[hidden || looksIn]; told != want {
					t.Fatalf("%v: told of %d secret pieces, want %d", position, told, want)
				}
			}
		}
	}
	if inside != 15 {
		t.Fatal("tiles in the room:", inside)
	}
	for name, piece := range world.pieces {
		if strings.Contains(strings.ReplaceAll(string(piece.Plain), "secret_treasure", ""), "secret") || strings.Contains(string(piece.Plain), "Cellar") {
			t.Error("a piece gives away something hidden or the name of a zone:", name)
		}
		if strings.Contains(string(piece.Plain), "secret_treasure") && !slices.Contains(secret, name) {
			t.Error("an ordinary piece shows what is in the hidden room:", name)
		}
	}
}

func TestPieces(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	tags := make(map[string]string)
	for name, piece := range world.pieces {
		reader, err := gzip.NewReader(bytes.NewReader(piece.Gzip))
		if err != nil {
			t.Fatal(err)
		}
		plain, err := io.ReadAll(reader)
		if err != nil || !bytes.Equal(plain, piece.Plain) || twpiece.NameOf(plain) != name {
			t.Fatal("the packed data is different", err)
		}
		decoded, err := twpiece.Decode(plain)
		if err != nil {
			t.Fatal(err)
		}
		for _, look := range decoded.Looks {
			if image, ok := look.Fields["image"].(string); ok {
				tags[image] = look.Tag
			}
		}
	}
	// Browsers find out by the tags what one can stand on and what opens.
	for image, tag := range map[string]string{"planks.111": "ground", "door.111": "door", "wall.111": "", "tree.111": ""} {
		if got, found := tags[image]; !found || got != tag {
			t.Errorf("%s has the tag %q", image, got)
		}
	}
	if _, found := world.Piece(Name{}); found {
		t.Fatal("found a piece that is not there")
	}
}

func TestSecrets(t *testing.T) {
	t.Parallel()
	rooms, report, err := Secrets(t.Context(), testPack, nil)
	if err != nil || len(rooms) != 1 || rooms[0].Tiles != 15 || report.Passages != 3 {
		t.Fatal(rooms, report, err)
	}
	if report := loadTown(t).cut.Report; report.Passages != 0 || report.Kinds != nil {
		t.Fatal("the server keeps the list of secrets")
	}
}

func TestRefusesDamagedPacks(t *testing.T) {
	t.Parallel()
	good, err := os.ReadFile(testPack)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	for name, data := range map[string][]byte{
		"empty": {}, "text": []byte("not a pack"), "short": good[:len(good)/2],
		"changed": bytes.Replace(good, []byte("Test Town"), []byte("Test\x00Town"), 1),
	} {
		path := filepath.Join(directory, name+".twpack")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(t.Context(), path); err == nil {
			t.Error("loaded:", name)
		}
	}
	// Only a full check compares the name with the content.
	path := filepath.Join(directory, strings.Repeat("0", 64)+".twpack")
	if err := os.WriteFile(path, good, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(t.Context(), path); err == nil {
		t.Error("loaded a pack without checking it")
	}
	if _, err := Load(t.Context(), filepath.Join(directory, "missing.twpack")); err == nil {
		t.Error("loaded a file that is not there")
	}
	ended, end := context.WithCancel(t.Context())
	end()
	if _, err := Load(ended, testPack); err == nil {
		t.Error("went on after the end")
	}
}

func TestRefusesWhatBrowsersCannotBeTold(t *testing.T) {
	t.Parallel()
	world := loadTown(t)
	const last = 1<<31/1024/ChunkTiles - 1
	piece := world.cut.Pieces[0]
	for _, test := range []struct {
		plane  string
		cx, cy int64
		fits   bool
	}{
		{"overworld", last, -last - 1, true}, {"overworld", last + 1, 0, false}, {"overworld", 0, last + 1, false},
		{"overworld", -last - 2, 0, false}, {"overworld", 0, -last - 2, false}, {strings.Repeat("a", 4096), 0, 0, false},
	} {
		piece.Plane, piece.CX, piece.CY = test.plane, test.cx, test.cy
		if err := world.add([]twpiece.Placed{piece}, ordinary); (err == nil) != test.fits {
			t.Errorf("%.20s %d,%d: %v", test.plane, test.cx, test.cy, err)
		}
	}
}

// Not parallel, because it changes the rules.
func TestRefusesRulesForUnknownFields(t *testing.T) {
	good := rulesDocument
	defer func() { rulesDocument = good }()
	rulesDocument = bytes.ReplaceAll(good, []byte(`"is_secret"`), []byte(`"is_secrte"`))
	if _, err := Load(t.Context(), testPack); err == nil || !strings.Contains(err.Error(), "is_secrte") {
		t.Fatal(err)
	}
}
