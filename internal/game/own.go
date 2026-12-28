package game

import (
	"math"
	"slices"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
)

// Fight is what happened around the player in a tick.
type Fight struct {
	Hits []Hit
	Acts []Acted
	// Shots are what begins to fly.
	Shots []Shot
}

// Acted says that somebody in sight has done something, by the number.
type Acted struct {
	Thing uint32
	Kind  ActKind
	// Ticks is how long it takes until the arrow flies, for whoever draws a bow.
	Ticks uint32
}

// Hit is what the player's character did or got. By is 0 if nobody did it whom
// the player sees.
type Hit struct {
	By, On uint32
	Result uint8 // as in the protocol
	// Amount is in whole points, and at least 1 if there was any harm.
	Amount uint32
	// Damage is the main kind of what hurt the player's own character.
	Damage string
}

// Died says who has killed the player's character, by the name in sight, or the
// look of a creature for World.Look, or neither.
type Died struct {
	By   string
	Look uint16
	// IsLate: it was while the player was not there. It comes after Own then.
	IsLate bool
}

// OwnState is what has changed about the player's character.
type OwnState struct {
	IsStart  bool
	Vitals   *Vitals
	Busy     int // ticks
	Progress *Progress
	Skills   []SkillState
	Effects  []EffectState
	Gone     []uint32 // effects
	Spells   []SpellState
	Slots    []SlotState
	Facts    []items.Fact
	Cold     *Cold
}

// Vitals are in whole points, rounded up.
type Vitals struct{ Health, MaxHealth, Mana, MaxMana uint32 }

// Progress is how much experience there is. Next is 0 at the last level.
type Progress struct{ Level, Experience, From, Next int64 }

// SkillState is a skill that the character has.
type SkillState struct {
	ID          uint32
	Name, Image string
	Progress
}

// EffectKind is what a page has words of its own for. The numbers are those of
// the protocol.
type EffectKind uint8

// The kinds.
const (
	Weakness EffectKind = iota + 1
	Poisoned
	effectKinds
)

// EffectState is what is the matter with the character.
type EffectState struct {
	ID                       uint32
	Kind                     EffectKind
	Name, Description, Image string
	Seconds                  uint32
}

// Target is whom the character is after.
type Target struct {
	ID      uint32
	Attacks bool
}

// ownTold is what a connection was told of the player's character.
type ownTold struct {
	isTold   bool
	cold     Cold
	version  uint64
	vitals   Vitals
	progress Progress
	skills   []saved.Skill // by number, from 1
	effects  [effectKinds]effectTold
	last     uint32 // number of an effect
	facts    []items.Fact
	target   Target
	spells   []string // by number, from 1
	known    []SpellState
	// slots are the quick slots as of slotsVersion.
	slots        [saved.QuickSlots + 1]SlotState
	slotsVersion uint64
}

// spell is the number of a spell for this connection.
func (told *ownTold) spell(id string) uint32 {
	index := slices.Index(told.spells, id)
	if index < 0 {
		index, told.spells = len(told.spells), append(told.spells, id)
	}
	return uint32(index + 1)
}

type effectTold struct {
	id   uint32
	each int64
	ends int64 // the tick, to within a second
}

func points(value int64) uint32 { return uint32((max(value, 0) + fight.Whole - 1) / fight.Whole) }

// finds returns the number of somebody whom the player sees, or saw a moment
// ago.
func (view *view) finds(one *character) uint32 {
	index := slices.IndexFunc(view.others, func(known other) bool { return known.character == one })
	if view.arrives || index < 0 {
		return 0
	}
	return view.others[index].newest.ID
}

// tellFight tells of strikes, with the numbers from before this tick. Who died
// in it still has one then.
func (game *Game) tellFight(own *character, update *Update) {
	hero, view := own.hero, &own.view
	hits, died := hero.hits, hero.died
	hero.hits = nil
	if !own.seesFights || view.own == 0 {
		return // Nobody has seen anything yet.
	}
	numberOf := func(one *character) uint32 {
		if one == own {
			return view.own
		}
		// Whoever was out of sight in the last tick is not named.
		if index := slices.IndexFunc(view.others, func(known other) bool { return known.character == one }); index >= 0 && view.others[index].seen+1 >= game.tick {
			return view.others[index].newest.ID
		}
		return 0
	}
	happened := Fight{}
	for _, one := range hits {
		told := Hit{On: numberOf(one.on), Result: uint8(one.result)}
		if one.on == own && one.result == Hurt {
			told.Damage = one.kind.String()
		}
		if told.On == 0 || len(happened.Hits) >= mostHits {
			continue
		}
		if one.by != nil {
			told.By = numberOf(one.by)
		}
		if one.amount > 0 {
			told.Amount = uint32(max((one.amount+fight.Whole/2)/fight.Whole, 1))
		}
		happened.Hits = append(happened.Hits, told)
	}
	if !own.visit.isBehind() {
		if own.struck == game.tick {
			happened.Acts = append(happened.Acts, Acted{view.own, own.act, uint32(own.actTicks)})
			if own.flight != nil {
				happened.Shots = append(happened.Shots, own.flight.shot())
			}
		}
		others := view.others
		if game.struckAt != game.tick {
			others = nil // This is asked for every pair in a crowd.
		}
		for index := range others {
			if known := &others[index]; known.character.struck == game.tick && known.seen+1 >= game.tick && len(happened.Acts) < mostHits {
				happened.Acts = append(happened.Acts, Acted{known.newest.ID, known.character.act, uint32(known.character.actTicks)})
				if flight := known.character.flight; flight != nil && len(happened.Shots) < mostShots {
					if shot, isSeen := game.shotFor(own, flight); isSeen {
						happened.Shots = append(happened.Shots, shot)
					}
				}
			}
		}
	}
	if len(happened.Hits)+len(happened.Acts) > 0 {
		update.Fight = &happened
	}
	if died != nil {
		update.Died, hero.died = &Died{}, nil
		if died.by != nil && numberOf(died.by) != 0 {
			update.Died.By, update.Died.Look = died.by.name, died.by.look
		}
	}
}

// mostHits is how many hits or acts one update has at most, and mostShots how
// many shots.
const (
	mostHits  = 200
	mostShots = 50
)

// tellOwn tells what has changed about the player's character.
func (game *Game) tellOwn(character *character, update *Update) {
	if !character.seesFights {
		return
	}
	hero, fighter, told := character.hero, character.fighter, &character.own
	own := OwnState{IsStart: !told.isTold, Busy: hero.busy}
	hero.busy = 0
	if vitals := (Vitals{points(fighter.health), points(fighter.MaxHealth), points(hero.mana), points(fighter.MaxMana)}); own.IsStart || vitals != told.vitals {
		told.vitals = vitals
		own.Vitals = &vitals
	}
	if own.IsStart || told.version != hero.version {
		told.version = hero.version
		levels := game.options.World.Levels()
		progressOf := func(experience int64) Progress {
			level := levels.Of(experience)
			from, next := levels.Bounds(level)
			return Progress{level, experience, from, next}
		}
		if progress := progressOf(hero.total); own.IsStart || progress != told.progress {
			told.progress = progress
			own.Progress = &progress
		}
		for _, skill := range game.options.World.Skills() {
			index := slices.IndexFunc(hero.skills, func(known saved.Skill) bool { return known.Name == skill.ID })
			if index < 0 {
				continue
			}
			number := slices.IndexFunc(told.skills, func(known saved.Skill) bool { return known.Name == skill.ID })
			if number < 0 {
				number = len(told.skills)
				told.skills = append(told.skills, saved.Skill{Name: skill.ID, Experience: -1})
			}
			if experience := hero.skills[index].Experience; told.skills[number].Experience != experience {
				told.skills[number].Experience = experience
				own.Skills = append(own.Skills, SkillState{uint32(number + 1), skill.Name, skill.Image, progressOf(experience)})
			}
		}
		game.tellEffects(character, &own)
		game.tellSpells(character, &own)
		facts := character.facts()
		for index, fact := range facts {
			if own.IsStart && fact.Number != 0 || !own.IsStart && fact != told.facts[index] {
				own.Facts = append(own.Facts, fact)
			}
		}
		told.facts = facts
	}
	game.tellSlots(character, &own)
	if cold := character.outside.told(); character.seesWeather && cold != told.cold {
		told.cold, own.Cold = cold, &cold
	}
	if own.IsStart || own.Vitals != nil || own.Cold != nil || own.Busy > 0 || len(own.Spells)+len(own.Slots) > 0 || own.Progress != nil || len(own.Skills)+len(own.Effects)+len(own.Gone)+len(own.Facts) > 0 {
		told.isTold = true
		update.Own = &own
	}
	if hero.died != nil {
		// It was while the player was not there.
		update.Died = &Died{IsLate: true}
		if by := hero.died.by; by != nil {
			update.Died.By, update.Died.Look = by.name, by.look
		}
		hero.died = nil
	}
	target := Target{Attacks: hero.attacks}
	if hero.target == character {
		target.ID = character.view.own
	} else if hero.target != nil {
		if target.ID = character.view.finds(hero.target); target.ID == 0 || hero.target.hasLeft {
			hero.target, target.ID = nil, 0
		}
	}
	if target != told.target || hero.isAimless {
		told.target, hero.isAimless = target, false
		update.Targeted = &target
	}
}

func (game *Game) tellEffects(character *character, own *OwnState) {
	hero, poison, told := character.hero, &character.fighter.poison, &character.own
	look := game.options.World.PoisonLook()
	lasts := [effectKinds]int{Weakness: hero.weak, Poisoned: poison.left * ticksPerSecond}
	for kind, now := range [effectKinds]effectTold{Weakness: {}, Poisoned: {each: poison.each}} {
		left := lasts[kind]
		before := &told.effects[kind]
		if left == 0 {
			if before.id != 0 {
				own.Gone = append(own.Gone, before.id)
				*before = effectTold{}
			}
			continue
		}
		// That time passes is known without a word.
		now.ends = int64(game.tick) + int64(left)
		if before.id != 0 && now.each == before.each && now.ends <= before.ends+ticksPerSecond {
			continue
		}
		if now.id = before.id; now.id == 0 {
			told.last++
			now.id = told.last
		}
		*before = now
		state := EffectState{ID: now.id, Kind: EffectKind(kind), Seconds: uint32((left + ticksPerSecond - 1) / ticksPerSecond)}
		if state.Kind == Weakness {
			state.Name, state.Description = "weakness", "You have died a short while ago. You have a fifth less health and do a fifth less damage."
		} else {
			state.Name, state.Image = look.Name, look.Image
			state.Description = "Something harmful is in your blood."
		}
		own.Effects = append(own.Effects, state)
	}
}

// facts are always the same ones in the same order, named and counted like those
// of items.
func (character *character) facts() []items.Fact {
	hero, body := character.hero, &character.fighter.Body
	number := func(value int64) int32 { return int32(min(max(value, math.MinInt32), math.MaxInt32)) }
	facts := []items.Fact{
		{Name: "strength", Number: number(hero.has.Strength * fight.Whole)}, {Name: "dexterity", Number: number(hero.has.Dexterity * fight.Whole)},
		{Name: "constitution", Number: number(hero.has.Constitution * fight.Whole)}, {Name: "intelligence", Number: number(hero.has.Intelligence * fight.Whole)},
		{Name: "power", Number: number(hero.has.Power * fight.Whole)},
		{Name: "damage", Number: number(body.Damage)}, {Name: "hit_bonus", Number: number(body.Hit * fight.Whole)}, {Name: "armor_class", Number: number(body.Armor * fight.Whole)},
		{Name: "block", Number: number(body.Block * fight.Whole)}, {Name: "absorb_percent", Number: number(body.Absorb * fight.Whole)},
		{Name: "attack_delay_seconds", Number: number(body.Delay.Milliseconds())},
	}
	for kind, name := range fight.Names {
		facts = append(facts, items.Fact{Name: "protection." + name, Number: number(body.Protection[kind] * fight.Whole)})
	}
	for kind, name := range fight.Names {
		facts = append(facts, items.Fact{Name: "attack." + name, Number: number(body.Attack[kind] * fight.Whole)})
	}
	return facts
}
