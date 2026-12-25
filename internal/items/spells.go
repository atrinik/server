package items

import (
	"cmp"
	"math"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/atrinik/server/internal/fight"
)

// MagicDevices is the skill for all that casts a spell for whoever holds it, and
// Throwing the one for what is thrown and names none.
const (
	MagicDevices = "skill_magic_devices"
	Throwing     = "skill_throwing"
)

// How the world names where a spell goes.
const (
	AimLine   = "line"
	AimPlayer = "player"
)

// flies is the kind of what hits the first thing in its way.
const flies = "spell_bullet"

// casts are the kinds of items that can hold a spell.
var casts = map[string]bool{"wand": true, "rod": true, "scroll": true, "potion": true, "spell_book": true}

// Look is what something that flies looks like.
type Look struct{ Image, Animation string }

// Spell is what the world says about a spell.
type Spell struct {
	ID, Name, Text, Image string
	// Level is what it needs, and Price what it is worth in copper.
	Level, Price int64
	// Aim is what the world calls it, such as AimLine or AimPlayer.
	Aim string
	// Delay is the time until the next action, if it is cast with mana.
	Delay time.Duration
	// CanBeCast: the server knows all that it does. It flies in a line and hurts
	// the first enemy, or it heals a player or ends poison.
	CanBeCast bool
	// Attack is what one that flies hurts with, and Look what it looks like.
	Attack fight.Percents
	Look   Look
	// CuresPoison: it ends poison.
	CuresPoison bool

	mana, tiles             int64
	manaLevels, tilesLevels float64
	// In thousandths.
	damage, healsLeast, healsMost, healsPerLevel int64
	leastCharges, mostCharges                    int64 // of a new wand
}

// Spell returns a spell, or nil.
func (catalog *Catalog) Spell(id string) *Spell { return catalog.spells[id] }

// CountSpells is how many spells there are.
func (catalog *Catalog) CountSpells() int { return len(catalog.spells) }

func newSpell(id string, all, effect Fields) *Spell {
	points := func(name string) int64 { return max(all.Thousandths(name), 0) }
	spell := &Spell{ID: id, Name: Short(cmp.Or(all.text(fieldName), "spell")), Text: Cut(all.text("text"), MostTextBytes), Image: all.text("image"),
		Level: all.whole("requires.level", 0, 1000), Price: all.whole("price", 0, 1<<40), Aim: all.text("spell.aim"),
		Delay: all.DelayOf("spell.cast_seconds"), Attack: effect.Percents("attack."), Look: lookOf(effect),
		mana: all.whole("spell.mana", 0, 1e6), manaLevels: max(all.number("spell.mana_growth_levels"), 0),
		tiles: all.whole("spell.tiles", 0, 1000), tilesLevels: max(all.number("spell.tiles_growth_levels"), 0),
		damage: points("spell.damage"), healsLeast: points("spell.heals_least"), healsMost: points("spell.heals_most"), healsPerLevel: points("spell.heals_per_level"),
		leastCharges: all.whole("spell.wand_charges_least", 1, 1000), mostCharges: all.whole("spell.wand_charges_most", 1, 1000)}
	// Whatever says that it does more than is done here is left alone.
	isStrange := all.flag("spell.is_unfinished") || all.flag("spell.only_party") || all.number("spell.blast_tiles") != 0
	for _, name := range [...]string{"spell.casts", "spell.rule", "spell.protects_from"} {
		isStrange = isStrange || all.text(name) != ""
	}
	cures := all.words("spell.cures")
	spell.CuresPoison = slices.Contains(cures, "poison")
	switch {
	case isStrange:
	case spell.Aim == AimLine:
		spell.CanBeCast = spell.damage > 0 && effect.text("kind") == flies && effect.text("effect.explodes_into") == "" && spell.Attack != fight.Percents{}
	case spell.Aim == AimPlayer:
		spell.CanBeCast = (spell.healsMost > 0 || spell.CuresPoison) && !slices.ContainsFunc(cures, func(what string) bool { return what != "poison" })
	}
	return spell
}

// words is a list of texts.
func (fields Fields) words(name string) []string {
	list, _ := fields[name].([]any)
	var words []string
	for _, one := range list {
		if word, isText := one.(string); isText {
			words = append(words, word)
		}
	}
	return words
}

func lookOf(fields Fields) Look {
	look := Look{Image: fields.text("image")}
	if fields.flag("is_animated") || fields.flag("has_directions") {
		look.Animation = fields.text("animation")
	}
	return look
}

// Mana is what the spell costs somebody of a level, in points.
func (spell *Spell) Mana(level int64) int64 {
	if spell.manaLevels == 0 {
		return spell.mana
	}
	return int64(math.Floor(float64(spell.mana)*(1+float64(level)/spell.manaLevels) + 1e-9))
}

// Tiles is how far the spell reaches.
func (spell *Spell) Tiles(level int64) int64 {
	if spell.tilesLevels == 0 {
		return max(spell.tiles, 1)
	}
	return max(spell.tiles+int64(float64(level)/spell.tilesLevels), 1)
}

// Damage is the most that the spell does, in thousandths.
func (spell *Spell) Damage(level int64) int64 { return fight.Grown(spell.damage, level) }

// Heals is how much the spell heals this time, in thousandths.
func (spell *Spell) Heals(level int64, random *rand.Rand) int64 {
	if spell.healsMost == 0 {
		return 0
	}
	return spell.healsLeast + random.Int64N(max(spell.healsMost+spell.healsPerLevel*level-spell.healsLeast, 0)+1)
}

// Shooting is what a character shoots or throws, or casts out of a wand or rod.
type Shooting struct {
	// Weapon is nil if it casts a Spell of a Level.
	Weapon *fight.Weapon
	Spell  *Spell
	Level  int64
	Tiles  int64
	Skill  string
	Delay  time.Duration
	// Item is what flies out of a Slot, and Look its picture. Returns: it comes back.
	Item    *Item
	Slot    Slot
	Look    Look
	Returns bool
	// key is the stack of which something is used up, or 0.
	key uint64
}

// worn is what is in a slot, or nil.
func (carried *Carried) worn(slot Slot) *Stack {
	index := slices.IndexFunc(carried.Stacks, func(stack Stack) bool { return stack.Slot == slot && !stack.isUnusable })
	if index < 0 {
		return nil
	}
	return &carried.Stacks[index]
}

// Shooting says what happens if the character shoots now.
func (carried *Carried) Shooting() (Shooting, Refusal) {
	with := carried.worn(Ranged)
	if with == nil {
		return Shooting{}, NothingToShoot
	}
	switch fields := with.Kind.fields; {
	case with.kind == "wand" || with.kind == "rod":
		shooting := Shooting{Spell: with.spell, Level: with.castLevel(), Skill: MagicDevices, Delay: fields.DelayOf("casts.use_delay_seconds")}
		if with.spell == nil {
			return Shooting{}, CannotUse
		}
		// The charges of a rod come back before it can be used again.
		if with.kind == "wand" {
			if fields.number(fieldCharges) < 1 {
				return Shooting{}, NoAmmunition
			}
			shooting.key = with.Key
		}
		shooting.Tiles = with.spell.Tiles(shooting.Level)
		return shooting, None
	case with.wholeStack:
		return with.shot(nil), None
	}
	ammunition := carried.worn(Ammunition)
	if kind := with.Kind.fields.text("weapon.ammunition_type"); ammunition == nil || kind == "" || ammunition.Kind.fields.text("weapon.ammunition_type") != kind {
		return Shooting{}, NoAmmunition
	}
	return ammunition.shot(with), None
}

// castLevel is that of a spell that an item casts.
func (kind *Kind) castLevel() int64 { return kind.fields.whole(fieldLevel, 1, 1000) }

// shot is how the stack flies: from a bow, or thrown if that is nil. What both
// do is added together.
func (stack *Stack) shot(bow *Stack) Shooting {
	weapon := &fight.Weapon{Attack: stack.Kind.fields.Percents("attack."), Slays: stack.Kind.fields.text("weapon.slays_race"), Skill: stack.Kind.fields.text("requires.skill")}
	var seconds, tiles float64
	add := func(one *Stack) {
		enchantment := one.Kind.fields.whole(fieldBonus, -100, 100)
		weapon.Damage += one.damage(enchantment)
		weapon.Hit += one.Kind.fields.whole("weapon.hit_bonus", -1000, 1000) + enchantment
		seconds += max(one.Kind.fields.number("weapon.attack_delay_seconds"), 0)
		tiles += max(one.Kind.fields.number("weapon.range"), 0)
		weapon.Range = one.Kind.fields.whole("weapon.hit_range", 0, 1000)
	}
	add(stack)
	if bow != nil {
		add(bow) // Last, because the roll is that of the bow.
		weapon.Skill = bow.Kind.fields.text("requires.skill")
	}
	if weapon.Skill == "" {
		weapon.Skill = Throwing
	}
	if weapon.Slays == "none" {
		weapon.Slays = ""
	}
	if weapon.Attack == (fight.Percents{}) {
		weapon.Attack[fight.Impact] = 100
	}
	weapon.Delay = Fields{"": seconds}.DelayOf("")
	return Shooting{Weapon: weapon, Tiles: int64(min(max(tiles, 1), MostTiles)), Skill: weapon.Skill, Delay: weapon.Delay,
		Item: stack.Item, Slot: stack.Slot, Look: lookOf(stack.shown().fields), Returns: stack.Kind.fields.flag("ammunition.returns_to_shooter"), key: stack.Key}
}

// MostTiles is as far as anything flies. That is within sight.
const MostTiles = 18

// Shoot uses up what one shot needs. A curse does not hold an arrow.
func (carried *Carried) Shoot(keys *NewKeys, shooting *Shooting) *Carried {
	index := carried.index(shooting.key)
	if shooting.key == 0 || index < 0 {
		return carried
	}
	after := carried.clone()
	stack := &after.Stacks[index]
	if shooting.Spell != nil {
		after.change(keys, shooting.key, stack.with(fieldCharges, whole(stack.Kind.fields.whole(fieldCharges, 1, 1000)-1)))
		return after
	}
	if stack.Count--; stack.Count == 0 {
		after.Stacks = slices.Delete(after.Stacks, index, index+1)
	}
	return after
}

// Breaks says whether what has flown is gone.
func (item *Item) Breaks(random *rand.Rand) bool {
	oneIn := item.Kind.fields.whole("weapon.break_chance_one_in", 0, 1e9)
	return oneIn > 0 && random.Int64N(oneIn) == 0
}

// Catch puts what has come back into the slot from which it was shot, if that is
// still free or has what it was with. Otherwise it is picked up.
func (carried *Carried) Catch(keys *NewKeys, item *Item, slot Slot) (*Carried, Refusal) {
	worn := carried.worn(slot)
	if worn != nil && worn.wholeStack && (worn.Item == item || item.joins(worn.Item)) && worn.Count < MostCount {
		after := carried.clone()
		after.Stacks[carried.index(worn.Key)].Count++
		return after, None
	}
	after, refusal := carried.Take(keys, item, 1)
	if refusal != None || worn != nil {
		return after, refusal
	}
	after = carried.clone()
	stack := keys.Stack(item, 1)
	stack.Slot = slot
	after.Stacks = append(after.Stacks, stack)
	return after, None
}

// HeldSpell is a spell that a scroll or potion casts, with its level.
type HeldSpell struct {
	*Spell
	CasterLevel int64
}

// HeldSpell returns the spell of a scroll or potion. Its Spell is nil for anything
// else, and for one that does nothing yet.
func (item *Item) HeldSpell() HeldSpell {
	if item.spell == nil || item.kind != "potion" && item.kind != "scroll" {
		return HeldSpell{}
	}
	return HeldSpell{item.spell, item.castLevel()}
}

// PutInSlot puts a stack into a quick slot, and nothing else is in that then. Key
// 0 empties the slot. It is the same Carried if nothing changes.
func (carried *Carried) PutInSlot(key uint64, slot uint8) *Carried {
	after := carried
	set := func(index int, slot uint8) {
		if carried.Stacks[index].QuickSlot == slot {
			return
		}
		if after == carried {
			after = carried.clone()
		}
		after.Stacks[index].QuickSlot = slot
	}
	for index := range carried.Stacks {
		if stack := &carried.Stacks[index]; key != 0 && stack.Key == key {
			set(index, slot)
		} else if stack.QuickSlot == slot {
			set(index, 0)
		}
	}
	return after
}

// HasInSlot says whether some of an identified item are in a quick slot.
func (carried *Carried) HasInSlot(item *Item) bool {
	return slices.ContainsFunc(carried.Stacks, func(one Stack) bool { return one.QuickSlot > 0 && item.joins(one.Item) })
}

// AnotherLike returns the key of a stack of the same kind that is in no quick
// slot, or 0. Only what is identified is like anything else.
func (carried *Carried) AnotherLike(item *Item) uint64 {
	if !item.isIdentified || item.isUnusable {
		return 0
	}
	var found uint64
	for index := range carried.Stacks {
		if one := &carried.Stacks[index]; one.isIdentified && one.QuickSlot == 0 && one.definition == item.definition && one.name == item.name && one.title == item.title {
			if one.joins(item) {
				return one.Key
			}
			if found == 0 {
				found = one.Key
			}
		}
	}
	return found
}
