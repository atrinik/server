package items

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/atrinik/server/internal/fight"
)

// Unarmed is the skill for bare hands, and for a weapon that names none.
const Unarmed = "skill_unarmed"

const (
	usualDelay = 2 * time.Second
	shortest   = time.Second / 2
	longest    = time.Minute
)

// Percents reads the percentages for the kinds of damage, such as those that
// begin with "attack.".
func (fields Fields) Percents(prefix string) fight.Percents {
	var percents fight.Percents
	for kind, name := range fight.Names {
		percents[kind] = fields.whole(prefix+name, -1000, 1000)
	}
	return percents
}

// Thousandths is a number in thousandths.
func (fields Fields) Thousandths(name string) int64 {
	return int64(math.Round(min(max(fields.number(name), -1e6), 1e6) * fight.Whole))
}

// DelayOf is a time in seconds, if it makes sense.
func (fields Fields) DelayOf(name string) time.Duration {
	seconds := fields.number(name)
	if seconds <= 0 {
		return usualDelay
	}
	return min(max(time.Duration(min(seconds, 1000)*float64(time.Second)), shortest), longest)
}

func (kind *Kind) damage(enchantment int64) int64 {
	return max(kind.fields.Thousandths("weapon.damage")*kind.condition/100+enchantment*fight.Whole, 0)
}

// bonuses are fields that one item can give, whatever it is.
func (kind *Kind) addTo(gear *fight.Gear, isWeapon bool) {
	fields := kind.fields
	bonus := func(name string) int64 { return fields.whole("bonus."+name, -1000, 1000) }
	enchantment := fields.whole(fieldBonus, -100, 100)
	// also is the enchantment for what the item has anyway.
	also := func(value int64) int64 {
		if value == 0 {
			return 0
		}
		return value + enchantment
	}
	gear.Strength += bonus("strength")
	gear.Dexterity += bonus("dexterity")
	gear.Constitution += bonus("constitution")
	gear.Intelligence += bonus("intelligence")
	gear.Power += bonus("power")
	gear.Health += fight.Whole * bonus("max_health")
	gear.Mana += fight.Whole * bonus("max_mana")
	gear.Healing += bonus("health_regeneration")
	gear.Recovering += bonus("mana_regeneration")
	attack, protection := fields.Percents("attack."), fields.Percents("protection.")
	for index := range attack {
		// A worn out item does less good, but no less harm.
		attack[index] = attack[index] * kind.condition / 100
		if protection[index] > 0 {
			protection[index] = protection[index] * kind.condition / 100
		}
		gear.Protection[index] += protection[index]
	}
	if isWeapon {
		weapon := &fight.Weapon{Damage: kind.damage(enchantment),
			Hit: fields.whole("weapon.hit_bonus", -1000, 1000) + enchantment, Attack: attack,
			Slays: fields.text("weapon.slays_race"), Skill: fields.text("requires.skill"), Delay: fields.DelayOf("weapon.attack_delay_seconds")}
		if weapon.Slays == "none" {
			weapon.Slays = ""
		}
		if weapon.Skill == "" {
			weapon.Skill = Unarmed
		}
		if weapon.Attack == (fight.Percents{}) {
			weapon.Attack[fight.Impact] = kind.condition
		}
		gear.Weapon = weapon
		gear.Hit += bonus("hit_bonus")
		gear.Damage += fight.Whole * bonus("damage")
		gear.Armor += bonus("armor_class")
		gear.Block += bonus("block")
		gear.Absorb += bonus("absorb_percent")
		return
	}
	for index := range attack {
		gear.Attack[index] += attack[index]
	}
	gear.Hit += also(bonus("hit_bonus"))
	gear.Damage += fight.Whole * also(bonus("damage"))
	gear.Armor += bonus("armor_class")
	if kind.group == Clothing {
		gear.Armor += enchantment
	}
	gear.Block += also(bonus("block"))
	gear.Absorb += also(bonus("absorb_percent"))
}

// Gear is what all that the character wears does in a fight, known to its
// player or not. What is for shooting is in Shooting.
func (carried *Carried) Gear() fight.Gear {
	var gear fight.Gear
	for index := range carried.Stacks {
		stack := &carried.Stacks[index]
		if stack.Slot == NoSlot || stack.Slot == Ranged || stack.Slot == Ammunition || stack.isUnusable || stack.isUnderneath() {
			continue
		}
		gives := stack.Kind.gives.Load()
		if gives == nil {
			gives = &fight.Gear{}
			stack.addTo(gives, stack.Slot == Weapon) // Weapons fit nowhere else.
			stack.Kind.gives.Store(gives)
		}
		gear.Add(gives)
	}
	return gear
}

// mostWarmth is how warm clothes are at most, all together.
const mostWarmth = 30

// Warmth is how many degrees warmer it feels in what the character wears.
func (carried *Carried) Warmth() int64 {
	var warmth int64
	for index := range carried.Stacks {
		if stack := &carried.Stacks[index]; stack.Slot != NoSlot && !stack.isUnusable {
			warmth += stack.warmth
		}
	}
	return min(warmth, mostWarmth)
}

// IsOpenFlame says whether rain puts out the item while it burns.
func (item *Item) IsOpenFlame() bool { return item.isOpenFlame }

// OpenFlame is the key of the open flame that burns in the hand.
func (carried *Carried) OpenFlame() (key uint64, isBurning bool) {
	index := slices.IndexFunc(carried.Stacks, func(stack Stack) bool { return stack.Slot == Light && stack.isOpenFlame })
	if index < 0 {
		return 0, false
	}
	return carried.Stacks[index].Key, true
}

// Meal is what eating or drinking something does, in thousandths. What is
// negative does harm.
type Meal struct{ Health, Mana int64 }

// nutritionForHealth is how much one has to eat for a point of health.
const nutritionForHealth = 50

func (kind *Kind) meal() Meal {
	meal := Meal{Health: kind.fields.Thousandths("food.health_restored"), Mana: kind.fields.Thousandths("food.mana_restored")}
	meal.Health += max(kind.fields.Thousandths("food.nutrition"), 0) / nutritionForHealth
	if kind.isCursed || kind.isDamned {
		meal.Health, meal.Mana = -meal.Health, -meal.Mana
	}
	return meal
}

// Trap is what a trap does when it goes off.
type Trap struct {
	Damage int64
	Attack fight.Percents
}

// Trap returns a trap by its definition, for a level.
func (catalog *Catalog) Trap(definition string, level int64) Trap {
	known := catalog.definitions[definition]
	if known == nil || known.All.text("trap.spell") != "" {
		return Trap{} // Spells are not built yet.
	}
	damage := max(known.All.Thousandths("trap.damage"), 0) * 3 / 2
	return Trap{Damage: fight.Grown(damage, max(level, 1)), Attack: known.All.Percents("attack.")}
}

// IsLeftInCorpse says whether somebody who dies leaves the item to others.
func (item *Item) IsLeftInCorpse() bool {
	return !item.StaysWithOwner() && !strings.HasPrefix(item.kind, "skill")
}
