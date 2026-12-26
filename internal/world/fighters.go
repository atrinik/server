package world

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/atrinik/protocol/play"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/story"
	"github.com/seraphinastudios/tilewright-world/go/twpack"
)

// Fighter is how a creature fights, and what it leaves behind.
type Fighter struct {
	fight.Creature
	// Loot is a treasure list, and Carries is what this very creature has.
	Loot    string
	Carries []Drop
	// Corpse is what its corpse looks like, for World.Look, or 0 if it leaves
	// none.
	Corpse uint16
	// Finds are what only those find in the corpse who need it, and for whom it
	// counts that it was beaten.
	Finds []Find
}

// Find is something that a creature has once in OneIn times.
type Find struct {
	story.Find
	OneIn int64
}

// Drop is something that a creature has once in OneIn times.
type Drop struct {
	Held
	OneIn int64
}

// Skill is something that characters can learn by doing it.
type Skill struct {
	// ID is its name in the world, which is saved.
	ID, Name, Image string
	// Percent is how much of its experience counts for the character.
	Percent int64
}

// Skills are all skills, by ID. The caller must not change them.
func (world *World) Skills() []Skill { return world.skills }

// Levels is the table of levels.
func (world *World) Levels() fight.Levels { return world.levels }

// Unarmed is what somebody strikes with who has no weapon.
func (world *World) Unarmed() *fight.Weapon { return &world.unarmed }

// PoisonLook is the picture of poison in somebody's blood.
func (world *World) PoisonLook() Look { return world.poison }

const (
	// unarmedDamage is not in the world: the strike of bare hands, in
	// thousandths.
	unarmedDamage = 1000

	usualCorpse = "corpse_default"

	mostLevel      = 1000
	mostExperience = 1 << 40
)

// readLevels reads the table of levels, and the skills.
func (surveyor *surveyor) readLevels() error {
	world := surveyor.world
	row, found, err := surveyor.pack.Definition(surveyor.ctx, "level_table", "levels")
	if err != nil {
		return err
	}
	if found {
		var document struct {
			Fields struct {
				Levels []map[string]int64 `json:"levels"`
			} `json:"fields"`
		}
		if err := json.Unmarshal([]byte(row.Document), &document); err != nil {
			return errors.Join(errors.New("the table of levels cannot be read"), err)
		}
		for index, values := range document.Fields.Levels {
			level := fight.Level{Experience: values["experience"]}
			for danger := fight.Green; danger < fight.DangerCount; danger++ {
				level.Colors[danger] = values[fight.DangerNames[danger]]
			}
			if values["level"] != int64(index+1) || index == 0 && level.Experience != 0 || index >= mostLevel || level.Experience > mostExperience ||
				index > 0 && level.Experience <= world.levels[index-1].Experience || !slices.IsSorted(level.Colors[fight.Green:]) {
				return errors.New("the table of levels is not in order")
			}
			world.levels = append(world.levels, level)
		}
	}
	world.unarmed = fight.Weapon{Damage: unarmedDamage, Skill: items.Unarmed, Delay: time.Second}
	world.unarmed.Attack[fight.Impact] = 100
	for row, err := range surveyor.pack.DefinitionsOfType(surveyor.ctx, "proto") {
		if err != nil {
			return err
		}
		found, err := surveyor.definition(row.ID)
		if err != nil {
			return err
		}
		own := found.fields
		switch own.text("kind") {
		case "poisoning":
			world.poison = Look{Name: own.text("name"), Image: own.text("image")}
			if max(len(world.poison.Name), len(world.poison.Image)) > play.MaximumTextBytes {
				return errors.New("poison has a name that is longer than browsers can be told")
			}
		case "skill":
			skill := Skill{ID: row.ID, Name: own.text("name"), Image: own.text("image"), Percent: 100}
			if max(len(skill.Name), len(skill.Image)) > play.MaximumTextBytes || len(world.skills) >= play.MaximumOwn {
				return errors.New("there are too many skills, or one has a name that is longer than browsers can be told")
			}
			switch {
			case own.flag("skill.is_ignored_for_character_level"):
				skill.Percent = 0
			case row.ID == "skill_find_traps" || row.ID == "skill_remove_traps":
				skill.Percent = 20
			}
			world.skills = append(world.skills, skill)
			if row.ID == items.Unarmed {
				if attack := items.Fields(own).Percents("attack."); attack != (fight.Percents{}) {
					world.unarmed.Attack = attack
				}
				world.unarmed.Delay = items.Fields(own).DelayOf("skill.attack_delay_seconds")
			}
		case "container":
			if own.text("container.kind") != "corpse" {
				continue
			}
			look := Look{Name: own.text("name"), Image: own.text("image"), Animation: own.text("animation")}
			if !own.flag("is_animated") {
				look.Animation = ""
			}
			race := own.text("container.only_holds")
			if race == "" && row.ID != usualCorpse {
				continue
			}
			if surveyor.corpses[race], err = surveyor.look(look); err != nil {
				return err
			}
		}
	}
	slices.SortFunc(world.skills, func(a, b Skill) int { return strings.Compare(a.ID, b.ID) })
	return nil
}

// fighter reads how a creature fights. Nil is one that nobody can attack:
// whoever is no enemy of players, or cannot be hurt.
func (surveyor *surveyor) fighter(object *twpack.Object, own fields, isEnemy bool) (*Fighter, error) {
	if !isEnemy || own.flag("is_invulnerable") {
		return nil, nil
	}
	fields := items.Fields(own)
	whole := func(name string) int64 { return int64(min(max(own.number(name), -1e6), 1e6)) }
	made := &Fighter{Loot: own.text("loot")}
	made.Creature = fight.Creature{
		Health: max(fields.Thousandths("max_health"), 1), Damage: max(fields.Thousandths("damage"), 0),
		Hit: whole("hit_bonus"), Range: max(whole("hit_range"), 0), Armor: whole("armor_class"),
		Attack: fields.Percents("attack."), Protection: fields.Percents("protection."), Race: own.text("race"),
		// It acts at twice the number that the world gives.
		Healing:    max(int64(fields.Thousandths("monster.health_per_six_actions"))*int64(2000*max(own.number("monster.base_actions_per_second"), 0))/6000, 0),
		Experience: max(whole("experience"), 0),
	}
	if own.flag("monster.never_attacks") {
		made.Damage = 0
	}
	if rate := own.number("monster.attacks_per_second"); rate > 0 {
		made.Delay = min(max(time.Duration(float64(time.Second)/max(rate, 0.001)), time.Second/4), time.Minute)
	} else {
		made.Damage = 0
	}
	if own.flag("monster.leaves_corpse") || own.flag("monster.always_leaves_corpse") {
		made.Corpse = surveyor.corpses[made.Race]
		if made.Corpse == 0 {
			made.Corpse = surveyor.corpses[""]
		}
	}
	add := func(object *twpack.Object, oneIn int64) error {
		judged, err := surveyor.judgeObject(object)
		if err != nil {
			return err
		}
		if judged.fields.text("kind") == "quest" {
			finds, err := surveyor.finds(object)
			for _, find := range finds {
				made.Finds = append(made.Finds, Find{find, max(oneIn, 1)})
			}
			return err
		}
		held, err := surveyor.held(object, judged.fields)
		if err == nil && held != nil && !held.IsFixed && (held.Item.IsMoney() || held.Item.IsLeftInCorpse()) {
			made.Carries = append(made.Carries, Drop{*held, max(oneIn, 1)})
		}
		return err
	}
	for index := range object.Inventory {
		inside := &object.Inventory[index]
		judged, err := surveyor.judgeObject(inside)
		if err != nil {
			return nil, err
		}
		if judged.fields.text("kind") != "random_drop" {
			if err := add(inside, 1); err != nil {
				return nil, err
			}
			continue
		}
		for index := range inside.Inventory {
			if err := add(&inside.Inventory[index], int64(judged.fields.whole("drop.chance_one_in", 1))); err != nil {
				return nil, err
			}
		}
	}
	if made.Corpse == 0 && slices.ContainsFunc(made.Finds, func(find Find) bool { return !find.IsKill }) {
		made.Corpse = surveyor.corpses[""] // There has to be something to find it in.
	}
	return made, nil
}
