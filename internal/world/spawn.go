package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/weather"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
	"github.com/seraphinastudios/tilewright-world/go/twpiece"
)

// Spawn is a place where creatures appear, one at a time.
type Spawn struct {
	At Position
	// Every is the time from one try to the next, or 0 if only a lever or the
	// like makes one. A try succeeds once in OneIn times.
	Every time.Duration
	OneIn int
	// FirstIsCertain: the first try always succeeds.
	FirstIsCertain bool
	// Creatures are those that may appear, by their weight.
	Creatures []Creature
}

// Creature is what the world says about one, as far as the server uses it.
type Creature struct {
	Weight int
	// Look is for World.Look.
	Look uint16
	// Level is the lowest that it can have, and MostLevel the highest.
	Level, MostLevel int
	// Speed is in tiles a second while it is calm. After somebody it is faster.
	Speed float64
	// Notices is how many tiles away it notices a player, or 0 if it leaves
	// players alone.
	Notices int
	// Wanders: it walks around its place, at most so many tiles away. Where
	// both are 0 the world names no limit.
	Wanders          bool
	WanderX, WanderY int
	// StandsStill: it never leaves its place.
	StandsStill bool
	// Sits: it sits at its place as long as it is calm, and Faces somewhere.
	Sits       bool
	Faces      uint8
	OpensDoors bool
	// Fighter is nil for one that nobody can attack or harm in any way, such as a child.
	Fighter *Fighter
	// Talk is what it says to players, by its name in World.Stories, or empty.
	// Option tells apart those with the same one.
	Talk, Option string
	// Trade is what it offers, by its name in World.Trades, or empty.
	Trade   string
	Race    string
	UsesBow bool
	// IsOverSnow: deep snow does not slow it, because it flies or lives there.
	IsOverSnow bool
	// Hours are when it is there, in a world with a calendar. Without any it always
	// is.
	Hours *weather.Hours
}

// Look is what a creature, a player or a chest looks like, by the names in the art. The
// Name of a player's is empty, because each player has one of their own.
type Look struct{ Name, Image, Animation string }

// MostLookBytes is how long the names in a Look are together at most, so that
// many creatures fit into one message.
const MostLookBytes = 160

// Spawns are all places where creatures appear, always in the same order. The
// caller must not change them.
func (world *World) Spawns() []Spawn { return world.spawns }

// Look returns the look with a number. 0 is nothing.
func (world *World) Look(number uint16) Look { return world.looks[number] }

// addSpawn reads a spawn point. Left out are creatures that nobody can see,
// scenery that only counts as one, and those of more than one tile.
func (surveyor *surveyor) addSpawn(at twpiece.Position, object *twpack.Object, own fields, zone levelZone) error {
	spawn := Spawn{
		At: Position{Plane: at.Plane, Level: at.Layer,
			X: middle(at.CX*ChunkTiles + int64(object.Tile)%ChunkTiles), Y: middle(at.CY*ChunkTiles + int64(object.Tile)/ChunkTiles)},
		OneIn: own.whole("spawn.chance_one_in", 1), FirstIsCertain: own.flag("spawn.first_try_is_certain"),
	}
	if tries := own.number("spawn.tries_per_second"); tries > 0 {
		// A longer time means the same as never, and a shorter one as always.
		spawn.Every = time.Duration(min(max(1/tries, 0.001), 1e6) * float64(time.Second))
	}
	for index := range object.Inventory {
		inside, err := surveyor.judgeObject(&object.Inventory[index])
		if err != nil {
			return err
		}
		own := inside.fields
		if own.text("kind") != "spawned_monster" || !own.flag("monster.is_creature") || own.flag("is_invisible") || own.flag("is_hidden_from_players") ||
			own.number("part.shape") != 0 {
			continue
		}
		creature, err := surveyor.creature(&object.Inventory[index], own, zone)
		if err != nil {
			return err
		}
		spawn.Creatures = append(spawn.Creatures, creature)
	}
	if len(spawn.Creatures) > 0 {
		surveyor.world.spawns = append(surveyor.world.spawns, spawn)
	}
	return nil
}

func (surveyor *surveyor) creature(object *twpack.Object, own fields, zone levelZone) (Creature, error) {
	has := func(behavior string) bool {
		list, _ := own["monster.behavior"].([]any)
		return slices.Contains(list, any(behavior))
	}
	pattern := own.text("monster.movement_pattern")
	pace, isYounger, err := own.pace()
	if err != nil {
		return Creature{}, err
	}
	made := Creature{
		Weight: own.whole("spawn.weight", 1),
		Level:  own.whole("level", 1),
		// The world counts actions, and an action is a step of a tile. A calm
		// creature acts at twice the number that it gives.
		Speed:       2 * own.number("monster.base_actions_per_second") * pace,
		StandsStill: own.flag("monster.stands_still") || own.number("monster.base_actions_per_second") <= 0,
		// The other patterns lead along a way, which is not built yet.
		Wanders: own.flag("monster.wanders") && (pattern == "" || pattern == "none") || pattern == "random",
		WanderX: own.whole("monster.wander_distance_x", 0), WanderY: own.whole("monster.wander_distance_y", 0),
		OpensDoors: has("opens_doors"), Race: own.text("race"), UsesBow: own.flag("monster.can_use_bows"),
		IsOverSnow: own.flag("is_flying") || own.flag("is_at_home_in_snow"),
	}
	if err := surveyor.findTalk(&made, object); err != nil {
		return Creature{}, err
	}
	if own.flag("monster.sits") {
		made.Sits, made.Faces = true, facings["south"]
		if way := own["direction"]; way != nil && way != "" && way != "none" {
			text, _ := way.(string)
			known := false
			if made.Faces, known = facings[text]; !known {
				return Creature{}, fmt.Errorf("a creature sits and faces %v", way)
			}
		}
	}
	made.MostLevel = made.Level
	if text := own.text("spawn.hours"); text != "" {
		hours, err := readHours(text)
		if err != nil {
			return Creature{}, err
		}
		made.Hours = &hours
	}
	if color := slices.Index(fight.DangerNames[:], own.text("spawn.level_color")); color > 0 {
		difficulty, err := surveyor.difficulty(zone)
		if err != nil {
			return Creature{}, err
		}
		low, high := surveyor.world.levels.Range(fight.Danger(color), int64(difficulty), int64(made.Level))
		made.Level, made.MostLevel = int(low), int(high)
	}
	hates, err := surveyor.hatesPlayers(own.text("faction.name"))
	if err != nil {
		return Creature{}, err
	}
	hates = hates && !isYounger
	if hates && !own.flag("monster.attacks_only_when_provoked") && !own.flag("monster.never_attacks") {
		made.Notices = own.whole("monster.sight_range", 0)
	}
	if made.Fighter, err = surveyor.fighter(object, own, hates); err != nil {
		return Creature{}, err
	}
	look := Look{Name: own.text("name"), Image: own.text("image"), Animation: own.text("animation")}
	if !own.flag("is_animated") {
		look.Animation = ""
	}
	if made.Look, err = surveyor.look(look); err != nil || made.Fighter == nil {
		return made, err
	}
	made.Fighter.Corpse, err = surveyor.corpseOf(made.Fighter.Corpse, look.Animation)
	return made, err
}

// corpseOf lets a corpse name the animation of its creature, for pages that
// show the creature itself lie there. The others show the picture, so one
// without any stays as it is.
func (surveyor *surveyor) corpseOf(corpse uint16, animation string) (uint16, error) {
	look := surveyor.world.looks[corpse]
	if look.Animation = animation; animation == "" || look.Image == "" || look.isTooLong() {
		return corpse, nil
	}
	return surveyor.look(look)
}

var hoursForm = regexp.MustCompile(`^\s*(\d{1,2}):(\d{2})\s*-\s*(\d{1,2}):(\d{2})\s*$`)

// readHours reads a part of a day, such as 19:00 - 6:59.
func readHours(text string) (weather.Hours, error) {
	parts := hoursForm.FindStringSubmatch(text)
	if parts == nil {
		return weather.Hours{}, fmt.Errorf("the hours of a creature are %q, not such as 19:00 - 6:59", text)
	}
	var numbers [4]int
	for index := range numbers {
		numbers[index], _ = strconv.Atoi(parts[index+1]) // They are digits.
	}
	if max(numbers[0], numbers[2]) > 23 || max(numbers[1], numbers[3]) > 59 {
		return weather.Hours{}, fmt.Errorf("the hours of a creature are %q, which no clock shows", text)
	}
	return weather.Hours{From: numbers[0]*60 + numbers[1], To: numbers[2]*60 + numbers[3]}, nil
}

func (look *Look) isTooLong() bool {
	return max(len(look.Name), len(look.Image), len(look.Animation)) > play.MaximumTextBytes || len(look.Name)+len(look.Image)+len(look.Animation) > MostLookBytes
}

func (surveyor *surveyor) look(look Look) (uint16, error) {
	if number, known := surveyor.lookIndex[look]; known {
		return number, nil
	}
	if look.isTooLong() {
		return 0, errors.New("the name or picture of a creature, player or chest is longer than browsers can be told")
	}
	number := len(surveyor.world.looks)
	if number > 1<<16-1 {
		return 0, errors.New("there are too many looks")
	}
	surveyor.world.looks = append(surveyor.world.looks, look)
	surveyor.lookIndex[look] = uint16(number)
	return uint16(number), nil
}

// difficulty is that of a zone, or of the innermost one around it that has one.
func (surveyor *surveyor) difficulty(zone levelZone) (int, error) {
	for id := zone.zone; id != ""; {
		row, found, err := surveyor.pack.Zone(surveyor.ctx, zone.plane, id)
		if err != nil || !found {
			return 0, errors.Join(errors.New("a zone is missing"), err)
		}
		var document struct {
			Properties struct {
				Difficulty int `json:"difficulty"`
			} `json:"properties"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			return 0, err
		}
		if document.Properties.Difficulty > 0 {
			return document.Properties.Difficulty, nil
		}
		id = row.Parent
	}
	return 1, nil
}

// hatesPlayers says whether a faction attacks players of whom it knows nothing,
// which is everybody as long as no reputation is counted. A faction also hates
// whomever one above it hates.
func (surveyor *surveyor) hatesPlayers(faction string) (bool, error) {
	if faction == "" {
		return false, nil
	}
	if hates, known := surveyor.factions[faction]; known {
		if hates == nil {
			return false, errors.New("a faction is above itself")
		}
		return *hates, nil
	}
	surveyor.factions[faction] = nil // It is being looked at.
	row, found, err := surveyor.pack.Definition(surveyor.ctx, "faction", faction)
	if err != nil || !found {
		return false, errors.Join(errors.New("a faction is missing"), err)
	}
	var document struct {
		Fields struct {
			HostileUpTo *float64 `json:"hostile_up_to_reputation"`
			Parents     []struct {
				Faction string `json:"faction"`
			} `json:"parents"`
		} `json:"fields"`
	}
	if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
		return false, err
	}
	hates := document.Fields.HostileUpTo != nil && *document.Fields.HostileUpTo >= 0
	for _, parent := range document.Fields.Parents {
		above, err := surveyor.hatesPlayers(parent.Faction)
		if err != nil {
			return false, err
		}
		hates = hates || above
	}
	surveyor.factions[faction] = &hates
	return hates, nil
}
