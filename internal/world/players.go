package world

import (
	"errors"
	"fmt"
	"slices"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/looks"
)

// usualLook is what characters have that never chose a look.
const usualLook = "human_male"

// PlayerLook is something that a player can look like.
type PlayerLook struct {
	// ID is the name of the definition, which is saved with a character.
	ID string
	// Race is what the world calls it, such as "human".
	Race             string
	IsMale, IsFemale bool
	// Look is for World.Look.
	Look uint16
	// People says what such a character can choose for its look. It is nil in a
	// world that has no list of that.
	People *looks.People
	// Strength is that of a new character, and StartingItems the treasure list
	// with what it has.
	Strength      int64
	StartingItems string
	// Fighter is how one without any items fights.
	Fighter fight.Player
}

// PlayerLooks are all that a new character can have, by ID. The caller must not
// change them.
func (world *World) PlayerLooks() []PlayerLook { return world.players }

// PlayerLook returns one by its ID. For an unknown or empty one it is the usual
// look. An unknown one has no people: what somebody has chosen stays with the
// people that is gone, and nothing can be chosen of another one.
func (world *World) PlayerLook(id string) PlayerLook {
	find := func(id string) int {
		return slices.IndexFunc(world.players, func(one PlayerLook) bool { return one.ID == id })
	}
	if index := find(id); index >= 0 {
		return world.players[index]
	}
	usual := world.players[max(find(usualLook), 0)]
	if id != "" {
		usual.People = nil
	}
	return usual
}

// findPlayers reads the definitions of players.
func (surveyor *surveyor) findPlayers() error {
	var ids []string
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "proto") {
		if err != nil {
			return err
		}
		ids = append(ids, row.ID)
	}
	for _, id := range ids {
		found, err := surveyor.definition(id)
		if err != nil {
			return err
		}
		own := found.fields
		if own.text("kind") != "player" {
			continue
		}
		if err := surveyor.addPlayer(id, own); err != nil {
			return err
		}
	}
	if count := len(surveyor.world.players); count == 0 || count > play.MaximumLooks {
		return errors.New("the world has no looks for players, or too many")
	}
	return nil
}

func (surveyor *surveyor) addPlayer(id string, own fields) error {
	if _, isYounger, err := own.pace(); err != nil || isYounger {
		return errors.Join(fmt.Errorf("nobody can play %q, who is no grown person", id), err)
	}
	look := Look{Image: own.text("image"), Animation: own.text("animation")}
	if !own.flag("is_animated") {
		look.Animation = ""
	}
	number, err := surveyor.look(look)
	if err != nil {
		return err
	}
	player := PlayerLook{ID: id, Race: own.text("race"), IsMale: own.flag("is_male"), IsFemale: own.flag("is_female"), Look: number,
		Strength: int64(own.whole("strength", 1)), StartingItems: own.text("starting_items")}
	whole := func(name string) int64 { return int64(min(max(own.number(name), -1000), 1000)) }
	player.Fighter = fight.Player{
		Attributes: fight.Attributes{Strength: whole("strength"), Dexterity: whole("dexterity"), Constitution: whole("constitution"),
			Intelligence: whole("intelligence"), Power: whole("power")},
		Health: max(whole("max_health"), 1), Mana: max(whole("max_mana"), 0), Hit: whole("hit_bonus"), Range: max(whole("hit_range"), 0),
		Armor: whole("armor_class"), Race: player.Race,
	}
	if len(player.Race) > play.MaximumTextBytes {
		return errors.New("the name of a race is longer than browsers can be told")
	}
	surveyor.world.players = append(surveyor.world.players, player)
	return nil
}
