// Package fight has the rules for fights: who hits, how much it hurts, and what
// one learns from it. It knows nothing of places and of time.
//
// Health and damage are in thousandths of a point, and all of it is calculated
// with whole numbers. Chance comes from the source that the caller hands over,
// so the same one gives the same fight.
package fight

import (
	"math/rand/v2"
	"time"
)

// Kind is a kind of damage.
type Kind uint8

// The kinds. Those from Drain on do no damage. What they do instead is not
// built yet.
const (
	Impact Kind = iota
	Slash
	Cleave
	Pierce
	WeaponMagic
	Fire
	Cold
	Electricity
	Acid
	Magic
	Force
	Chaos
	DivinePower
	Internal
	Poison
	LifeSteal
	Drain
	Blind
	Confusion
	Paralyze
	Slow

	KindCount
)

// Names are what the world calls the kinds.
var Names = [KindCount]string{"impact", "slash", "cleave", "pierce", "weapon_magic", "fire", "cold", "electricity", "acid", "magic", "force", "chaos",
	"divine_power", "internal", "poison", "life_steal", "drain", "blind", "confusion", "paralyze", "slow"}

func (kind Kind) String() string { return Names[kind] }

// Percents has a percentage for each kind of damage.
type Percents [KindCount]int64

const (
	// Whole is one point, in thousandths.
	Whole = 1000

	// A strike never hits less or more often than this, in thousandths.
	leastChance = 50
	mostChance  = 950
	// usualRange is the range of the roll if the world names none.
	usualRange = 20

	// The damage of a strike is at least so many thousandths of what is
	// possible.
	leastDamage = 800
	// Whoever a weapon is made against is hit this much harder, in percent.
	slaying = 175
	// A creature of twice the level of its target hits this much harder, in
	// percent, one of three times the level twice as much, and so on.
	overpowering = 60

	mostBlock      = 50
	mostAbsorb     = 90
	mostProtection = 100

	// regenerationSeconds is how long it takes until all health or mana is
	// back.
	regenerationSeconds = 120
)

// Body is how somebody fights now.
type Body struct {
	MaxHealth, MaxMana int64
	// Healing and Recovering are how much health and mana come back in a
	// second.
	Healing, Recovering int64
	// Hit, with a Range for the roll, is against the Armor of the other one.
	// All have the level in them.
	Hit, Range, Armor int64
	Damage            int64
	Attack            Percents
	Protection        Percents
	// Block is how often in a hundred times a strike is blocked, and Absorb how
	// much of the damage never arrives, in percent.
	Block, Absorb int64
	Race, Slays   string
	// Exposed is how much more of each kind of damage arrives because of the
	// weather, in percent.
	Exposed Percents
	// Delay is the time from a strike to the next action.
	Delay time.Duration
	// Level counts for creatures that fight players: the further one is above
	// its target, the harder it hits. Players do not get stronger that way.
	Level      int64
	IsCreature bool
}

// Blow is what came of a strike.
type Blow struct {
	IsHit bool
	// Harm is done at once, and Poison over a while. Stolen is the part of
	// Harm that heals whoever struck.
	Harm, Poison, Stolen int64
	// Kind is what most of it is.
	Kind Kind
}

// Chance is how often in a thousand times a strike hits.
func Chance(attacker, target *Body) int64 {
	most := attacker.Range
	if most <= 0 {
		most = usualRange
	}
	// Whoever rolls from 1 to most, and adds Hit, has to reach the armor.
	return min(max(Whole*(most+1+attacker.Hit-target.Armor)/most, leastChance), mostChance)
}

// Strike decides about one strike.
func Strike(attacker, target *Body, random *rand.Rand) Blow {
	if random.Int64N(Whole) >= Chance(attacker, target) {
		return Blow{}
	}
	if random.Int64N(100) < min(target.Block, mostBlock) {
		return Blow{IsHit: true, Kind: attacker.Attack.main()}
	}
	damage := attacker.Damage
	if attacker.Slays != "" && attacker.Slays == target.Race {
		damage = damage * slaying / 100
	}
	if attacker.IsCreature && attacker.Level > target.Level && !target.IsCreature {
		least := max(target.Level, 1)
		damage += damage * (attacker.Level - least) * overpowering / 100 / least
	}
	return Hurt(damage, &attacker.Attack, target, random)
}

// Hurt is damage that always arrives, such as that of a trap.
func Hurt(damage int64, attack *Percents, target *Body, random *rand.Rand) Blow {
	damage = damage * (leastDamage + random.Int64N(Whole-leastDamage+1)) / Whole
	blow := Blow{IsHit: true, Kind: attack.main()}
	var most int64
	for kind := range Drain {
		part := max(damage*attack[kind]/100, 0)
		part += part * target.Exposed[kind] / 100
		part -= part * min(target.Protection[kind], mostProtection) / 100
		part -= part * min(max(target.Absorb, 0), mostAbsorb) / 100
		if part > most {
			blow.Kind, most = kind, part
		}
		switch kind {
		case Poison:
			blow.Poison = part
			continue
		case LifeSteal:
			blow.Stolen = part
		}
		blow.Harm += part
	}
	return blow
}

// main is the kind that most of an attack is.
func (percents *Percents) main() Kind {
	main := Impact
	for kind := range KindCount {
		if percents[kind] > percents[main] {
			main = kind
		}
	}
	return main
}

// Grown is what the damage of a spell or trap becomes with the level.
func Grown(damage, level int64) int64 { return damage * (3 + level) / 4 }

// struck is what the damage of a weapon becomes with the level of the skill.
// Those below level 4 get a start.
func struck(damage, level int64) int64 { return max(Grown(damage, level), damage*(10+level)/8) }

// A creature does this much of its damage, in thousandths, and so much more for
// each level.
const (
	creatureDamage      = 440
	creatureDamageGrows = 308
)

// Creature is what the world says about how a creature fights.
type Creature struct {
	// Health and Damage grow with the level.
	Health, Damage    int64
	Hit, Range, Armor int64
	Attack            Percents
	Protection        Percents
	Race              string
	// Healing is how much health comes back in a second. Most have none.
	Healing int64
	Delay   time.Duration
	// Experience is for beating one of level 1.
	Experience int64
}

// Body is how the creature fights at a level.
func (creature *Creature) Body(level int64) Body {
	early := min(level, 6) // The first ones are weak.
	return Body{
		MaxHealth: max(creature.Health*(level+3+level/2)*(8+early)/14, Whole), Healing: creature.Healing,
		Hit: creature.Hit + level + level/3, Range: creature.Range, Armor: creature.Armor + level,
		Damage: creature.Damage * (creatureDamage + creatureDamageGrows*level) / Whole * (14 + early) / 20,
		Attack: creature.Attack, Protection: creature.Protection, Race: creature.Race, Delay: creature.Delay,
		Level: level, IsCreature: true,
	}
}

// Attributes are what somebody is like. An ordinary human has 13 of each.
type Attributes struct{ Strength, Dexterity, Constitution, Intelligence, Power int64 }

const ordinary = 13

// Player is what the world says about a new character.
type Player struct {
	Attributes
	// Health and Mana are for each level, in points.
	Health, Mana      int64
	Hit, Range, Armor int64
	Race              string
}

// Gear is what all that a character wears does together.
type Gear struct {
	Attributes
	// Weapon is nil for bare hands.
	Weapon *Weapon
	// Health, Mana and Damage are in thousandths.
	Health, Mana, Damage int64
	Hit, Armor           int64
	Block, Absorb        int64
	// Healing and Recovering are points that make health and mana come back
	// sooner.
	Healing, Recovering int64
	Attack, Protection  Percents
}

// Add adds what one more item does. The last weapon counts.
func (gear *Gear) Add(one *Gear) {
	gear.Strength += one.Strength
	gear.Dexterity += one.Dexterity
	gear.Constitution += one.Constitution
	gear.Intelligence += one.Intelligence
	gear.Power += one.Power
	if one.Weapon != nil {
		gear.Weapon = one.Weapon
	}
	gear.Health += one.Health
	gear.Mana += one.Mana
	gear.Damage += one.Damage
	gear.Hit += one.Hit
	gear.Armor += one.Armor
	gear.Block += one.Block
	gear.Absorb += one.Absorb
	gear.Healing += one.Healing
	gear.Recovering += one.Recovering
	for index := range one.Attack {
		gear.Attack[index] += one.Attack[index]
		gear.Protection[index] += one.Protection[index]
	}
}

// Weapon is what a character strikes with.
type Weapon struct {
	Damage, Hit int64
	// Range is that of the roll, or 0 for that of the character.
	Range  int64
	Attack Percents
	Slays  string
	// Skill is the name of the skill that it needs.
	Skill string
	Delay time.Duration
}

// Skills are the levels that count in a fight.
type Skills struct {
	// Level is that of the character, Weapon that of the skill for the weapon,
	// and Wizardry that for spells.
	Level, Weapon, Wizardry int64
}

// Attributes adds what is worn.
func (player *Player) attributes(gear *Gear) Attributes {
	one, two := player.Attributes, gear.Attributes
	return Attributes{one.Strength + two.Strength, one.Dexterity + two.Dexterity, one.Constitution + two.Constitution,
		one.Intelligence + two.Intelligence, one.Power + two.Power}
}

// Body is how a character fights. Whoever is weak has a fifth less health and
// damage.
func (player *Player) Body(gear *Gear, weapon *Weapon, skills Skills, isWeak bool) (Body, Attributes) {
	has := player.attributes(gear)
	percent := func(value int64) int64 { return max(100+2*(value-ordinary), 10) }
	body := Body{
		MaxHealth: Whole*player.Health*(skills.Level+3)*percent(has.Constitution)/100 + gear.Health,
		MaxMana:   Whole*player.Mana*(skills.Wizardry+3)*percent(has.Power)/100 + gear.Mana,
		Hit:       player.Hit + skills.Weapon + weapon.Hit + gear.Hit + (has.Dexterity-ordinary)/2, Range: player.Range,
		Armor:  player.Armor + skills.Level + gear.Armor + (has.Dexterity-ordinary)/2,
		Damage: struck(weapon.Damage+gear.Damage, skills.Weapon) * percent(has.Strength) / 100,
		Attack: weapon.Attack, Protection: gear.Protection, Block: min(max(gear.Block, 0), mostBlock), Absorb: min(max(gear.Absorb, 0), mostAbsorb),
		Race: player.Race, Slays: weapon.Slays, Delay: weapon.Delay, Level: skills.Level,
	}
	if weapon.Range > 0 {
		body.Range = weapon.Range
	}
	for kind := range KindCount {
		body.Attack[kind] += gear.Attack[kind]
	}
	if isWeak {
		body.MaxHealth, body.Damage = body.MaxHealth*4/5, body.Damage*4/5
	}
	body.MaxHealth, body.MaxMana, body.Damage = max(body.MaxHealth, Whole), max(body.MaxMana, 0), max(body.Damage, 0)
	// Each point is a tenth more.
	body.Healing = body.MaxHealth * max(10+gear.Healing, 0) / 10 / regenerationSeconds
	body.Recovering = body.MaxMana * max(10+gear.Recovering, 0) / 10 / regenerationSeconds
	return body, has
}
