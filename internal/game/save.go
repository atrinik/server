package game

import (
	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/looks"
	"github.com/atrinik/server/internal/saving"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// saveTicks is after how many ticks everybody who has changed is saved, if
// nothing asks for it sooner.
const saveTicks = 10 * ticksPerSecond

// Sync returns a channel that is closed at the end of a tick, when all that was
// asked for before has happened and was handed over to be saved. It stays open
// if the game has ended.
func (game *Game) Sync() <-chan struct{} {
	done := make(chan struct{})
	game.later(func() { game.syncs = append(game.syncs, done) })
	return done
}

// save hands over whoever has changed, if it is time. All are as they are at
// the end of this tick. Whoever left earlier in it has done nothing since.
func (game *Game) save() {
	if game.options.Save != nil && (game.mustSave || game.tick%saveTicks == 0) {
		all := game.gone
		for _, character := range game.characters {
			if one := game.copyOf(character); one.Changed != 0 || character.mustSave {
				all = append(all, one)
			}
			character.saved, character.mustSave = character.state, false
		}
		game.options.Save(all)
	}
	game.mustSave, game.gone = false, nil
	for _, done := range game.syncs {
		close(done)
	}
	game.syncs = nil
}

// copyOf brings a character's state up to date and returns it. What has not
// changed is shared with the copy before.
func (game *Game) copyOf(character *character) saving.Saved {
	at := saved.Place(character.position())
	character.copyFight()
	self := character.state.Self
	health, mana := character.vitals()
	if self == nil || !isSame(self.Health, health) || !isSame(self.Mana, mana) || self.At != at || self.Facing != character.facing || character.unsavedRooms > 0 || self.Money != character.carried.Money {
		now := saved.Self{}
		if self != nil {
			now = *self
		}
		now.At, now.Facing, now.Money, now.Health, now.Mana = at, character.facing, character.carried.Money, health, mana
		for _, room := range character.found[len(character.found)-character.unsavedRooms:] {
			// Nobody who has the shorter list sees what is added to it.
			now.Rooms = append(now.Rooms, game.options.World.RoomTile(room))
		}
		character.unsavedRooms = 0
		character.state.Self = &now
	}
	if character.savedItems != character.carried {
		character.state.Items = character.carried.Saved()
		character.savedItems = character.carried
	}
	return saving.Saved{ID: character.id, State: character.state, Changed: character.state.Changed(&character.saved)}
}

// rescue saves a character with which there was a mistake: as it was, but with
// what it has now. Otherwise what it has given away since would be there twice,
// and what it was given would be lost.
func (game *Game) rescue(character *character) {
	game.remember(character)
	if character.saved.Self == nil {
		return // It has just come and has done nothing yet.
	}
	state, self := character.saved, *character.saved.Self
	self.Money = character.carried.Money
	if len(character.body.chosen) > 0 { // It was paid for with that money.
		self.Fields = character.body.chosen.Save(self.Fields)
	}
	self.Fields = character.withHoles(self.Fields)
	state.Self, state.Items, state.Quests, state.Spells = &self, character.carried.Saved(), character.state.Quests, character.state.Spells
	game.gone = append(game.gone, saving.Saved{ID: character.id, State: state, Changed: state.Changed(&character.saved)})
	game.mustSave = true
}

// bring makes a character of what was saved. If nobody can stand any more where
// it was, it is at the start. One that never was anywhere begins at the beginning,
// and wakes up there until it has another safe place.
func (game *Game) bring(entry *Entry) *character {
	made := &character{outside: &outside{cold: game.recall(entry.ID)}, id: entry.ID, name: entry.Name, look: entry.Look, facing: facingSouth, body: &body{people: entry.People}, state: *entry.State, saved: *entry.State}
	at := game.options.World.Start()
	if self := made.state.Self; self != nil {
		if place := world.Position(self.At); game.makeWay(place) {
			at, made.facing = place, self.Facing
		}
		for _, tile := range self.Rooms {
			// One that is not there any more stays in the list.
			if room, isHidden := game.options.World.Room(tile); isHidden {
				made.found = append(made.found, room)
			}
		}
		made.body.choose(looks.Chosen(self.Fields))
	} else if beginning := game.options.World.Beginning(); beginning != at {
		at = beginning
		made.state.Self = Newborn(game.options.World)
	}
	x, y := at.Tile()
	made.plane, made.level = at.Plane, at.Level
	made.at = walk.Position{X: int64(at.X), Y: int64(at.Y), Z: game.options.World.Level(at.Plane, at.Level).Cell(x, y).Height}
	game.carry(made, entry)
	game.prepare(made, entry)
	return made
}

// Newborn is what is saved of a character that was never anywhere, as if it had
// come into the world and done nothing.
func Newborn(places *world.World) *saved.Self {
	at := saved.Place(places.Beginning())
	self := &saved.Self{At: at, Facing: facingSouth}
	if places.Beginning() != places.Start() {
		self.Safe = &at
	}
	return self
}

// makeWay says whether a character can stand at a place. A door that has closed
// there meanwhile opens again.
func (game *Game) makeWay(at world.Position) bool {
	x, y := at.Tile()
	level := game.options.World.Level(at.Plane, at.Level)
	cell := level.Cell(x, y)
	if !cell.Ground || cell.Solid {
		return false
	}
	spot := level.Spot(x, y)
	if spot == nil || game.isPassable(spot) {
		return true
	}
	if spot.Barred || spot.Door != world.Touched {
		return false
	}
	game.open(spot)
	return true
}
