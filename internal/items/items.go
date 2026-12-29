// Package items has the rules for items: what one is, what a character can
// carry and wear, what a treasure list gives, and what a player may know. It
// knows nothing of places.
package items

import (
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"sync/atomic"

	"github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
)

// Group is the part of the inventory where an item belongs. The numbers are
// those of the protocol.
type Group uint8

// The groups.
const (
	NoGroup Group = iota
	Weapons
	Clothing
	Jewellery
	Magic
	Potions
	Food
	Valuables
	Books
	Tools
	Materials
	Keys

	groupCount
)

var groupNames = [groupCount]string{"", "weapons", "clothing", "jewellery", "magic", "potions", "food", "valuables", "books", "tools", "materials", "keys"}

// Slot is a place where an item is worn. The numbers are those of the protocol.
type Slot uint8

// The slots.
const (
	NoSlot Slot = iota
	Weapon
	Shield
	Ranged
	Ammunition
	Head
	Body
	Cloak
	Bracers
	Hands
	Belt
	Legs
	Feet
	Neck
	RightRing
	LeftRing
	Light
	Tool
	Talisman
	Underclothes
	Socks
	Hair
	HatOrnament
	Ears
	Brow
	Nose
	Lip
	Belly
	Wrists
	Ankles

	slotCount
)

// places says for each slot how it is saved, which must never change, and which
// kinds of the world are worn there. What others see of it is in drawn.
var places = [slotCount]struct {
	name  string
	kinds []string
	// isForLooks says that nothing worn there does anything in a fight, whatever a
	// single one has in the world or in what was saved, and warmsNobody the same
	// about the cold.
	isForLooks, warmsNobody bool
	// isPierced says that a hole is needed there first.
	isPierced bool
}{
	Weapon:       {name: "weapon", kinds: []string{"weapon"}},
	Shield:       {name: "shield", kinds: []string{"shield"}},
	Ranged:       {name: "ranged", kinds: []string{"bow", "wand", "rod"}},
	Ammunition:   {name: "ammunition", kinds: []string{"ammunition"}},
	Head:         {name: "head", kinds: []string{"helmet"}},
	Body:         {name: "body", kinds: []string{"armor"}},
	Cloak:        {name: "cloak", kinds: []string{"cloak"}},
	Bracers:      {name: "bracers", kinds: []string{"bracers"}},
	Hands:        {name: "hands", kinds: []string{"gloves"}},
	Belt:         {name: "belt", kinds: []string{"girdle"}},
	Legs:         {name: "legs", kinds: []string{"pants"}},
	Feet:         {name: "feet", kinds: []string{"boots"}},
	Neck:         {name: "neck", kinds: []string{"amulet"}},
	RightRing:    {name: "right_ring", kinds: []string{"ring"}},
	LeftRing:     {name: "left_ring"}, // What fits the right hand fits here.
	Light:        {name: "light", kinds: []string{"lamp"}},
	Tool:         {name: "tool", kinds: []string{"skill_item"}},
	Talisman:     {name: "talisman", kinds: []string{"trinket"}},
	Underclothes: {name: "underclothes", kinds: []string{"underclothes"}, isForLooks: true},
	Socks:        {name: "socks", kinds: []string{"socks"}, isForLooks: true},
	Hair:         {name: "hair", kinds: []string{"hair_ornament"}, isForLooks: true, warmsNobody: true},
	HatOrnament:  {name: "hat_ornament", kinds: []string{"hat_ornament"}, isForLooks: true, warmsNobody: true},
	Ears:         {name: "ears", kinds: []string{"earrings"}, isForLooks: true, warmsNobody: true, isPierced: true},
	Brow:         {name: "brow", kinds: []string{"brow_piercing"}, isForLooks: true, warmsNobody: true, isPierced: true},
	Nose:         {name: "nose", kinds: []string{"nose_piercing"}, isForLooks: true, warmsNobody: true, isPierced: true},
	Lip:          {name: "lip", kinds: []string{"lip_piercing"}, isForLooks: true, warmsNobody: true, isPierced: true},
	Belly:        {name: "belly", kinds: []string{"belly_piercing"}, isForLooks: true, warmsNobody: true, isPierced: true},
	Wrists:       {name: "wrists", kinds: []string{"wrist_jewellery"}, isForLooks: true, warmsNobody: true},
	Ankles:       {name: "ankles", kinds: []string{"ankle_jewellery"}, isForLooks: true, warmsNobody: true},
}

// slotOf says where a kind of the world is worn.
var slotOf = func() map[string]Slot {
	slots := make(map[string]Slot)
	for slot := range places {
		for _, kind := range places[slot].kinds {
			slots[kind] = Slot(slot)
		}
	}
	return slots
}()

// slotNamed is NoSlot for a name that there is not.
func slotNamed(name string) Slot {
	for slot := range places {
		if places[slot].name == name {
			return Slot(slot)
		}
	}
	return NoSlot
}

// PiercedSlot returns a place that needs a hole first, by its name in the world.
func PiercedSlot(name string) (Slot, bool) {
	slot := slotNamed(name)
	return slot, places[slot].isPierced
}

// Pierced is the name of the hole that has to be there before this can be worn,
// or empty if it needs none.
func (kind *Kind) Pierced() string {
	if place := &places[kind.slot]; place.isPierced {
		return place.name
	}
	return ""
}

// bagSlot is what the saved name of a bag slot begins with. The group follows.
const bagSlot = "bag:"

// Use is what using an item does. The numbers are those of the protocol.
type Use uint8

// The uses.
const (
	NoUse Use = iota
	Eat
	Drink
	Read
	Burn // It is a lamp, and goes on or out.
	Other
)

// Refusal is why something cannot be done with an item, or in a fight.
type Refusal uint8

// The refusals. None means that it was done.
const (
	None Refusal = iota
	Gone
	OutOfReach
	TooHeavy
	TooManyItems
	CannotDrop
	CannotWear
	LevelTooLow
	Cursed
	NoBagSlot
	NotForGroup
	CannotUse
	Locked
	Trapped
	NotPossible // Nobody can take it.
	CannotPut
	NotYours // It is a corpse that is kept for others.
	NoTarget
	WrongTarget
	NothingToShoot
	NothingToSay
	NotUnderstood
	TooLittleMoney
	MissingItems
	SoldOut
	PriceChanged
	NotTaken // Nobody here buys it, or it brings less than a coin.
	AlreadyKnown
	Interrupted // by a newer shot or spell, a death or another plane, or the last action is not over
	TooLittleMana
	TooWet        // for a flame
	WeatherCalled // not long ago, here or by this character
	NoWeatherHere // that somebody can call
	NoAmmunition
	CannotDye // This colour of the item does not take this dye.
	SameDye
	LookNotOffered // to the people of this character
	SameLook
	NotPierced // where it is worn

	RefusalCount
)

// Names of fields that the server sets on single items. The others are those of
// docs/WORLD_FIELDS.md in atrinik/content.
const (
	fieldArtifact   = "artifact"
	fieldGivenName  = "given_name"
	fieldKnownCurse = "is_curse_known"
	fieldIdentified = "is_identified"
	fieldQuality    = "quality_percent"
	fieldCondition  = "condition_percent"
	fieldCursed     = "is_cursed"
	fieldDamned     = "is_damned"
	fieldBonus      = "enchantment"
	fieldFuel       = "light.fuel"
	fieldName       = "name"
	fieldSpell      = "casts.spell"
	fieldCharges    = "casts.charges"
	fieldLevel      = "level"
	fieldDyesWith   = "dyes_with"
)

const (
	// mostGrams is more than anything weighs, so that sums stay far within an
	// int64.
	mostGrams = 100_000_000
	mostSum   = 1 << 50
	// MostCount is how many equal items one stack can have.
	MostCount = 1_000_000_000
)

// Fields are the values of a definition by their path: a bool, a float64, a
// string or a list.
type Fields map[string]any

func (fields Fields) flag(name string) bool { return fields[name] == true }

func (fields Fields) number(name string) float64 {
	value, _ := fields[name].(float64)
	return value
}

// whole is a number that is limited to what makes sense.
func (fields Fields) whole(name string, least, most int64) int64 {
	return int64(math.Round(min(max(fields.number(name), float64(least)), float64(most))))
}

func (fields Fields) text(name string) string {
	value, _ := fields[name].(string)
	return value
}

// Kind is what is true of an item by its definition and by what differs.
type Kind struct {
	kind                string // what the world calls it, such as "weapon"
	name, plural, title string
	image, animation    string
	identifiedImage     string
	text                string
	group               Group
	grams               int64
	price               int64
	// isForGood: its curse always comes back.
	isForGood bool
	// guess is what one that is not identified is worth.
	guess int64
	slot  Slot
	use   Use
	// wholeStack: all of a stack are worn together.
	wholeStack, twoHanded bool
	level                 int64 // that one needs
	strength              int64 // that it gives

	isIdentified, isMagical bool
	isCursed, isDamned      bool
	isCurseKnown            bool
	quality, condition      int64
	cannotDrop, vanishes    bool
	isQuestItem, isUnusable bool
	bagPercent              int64 // 0 is no bag
	bagOnlyFor              Group
	key                     string // the lock that it opens
	burnsOut                bool
	isOpenFlame             bool
	warmth                  int64
	fuel, fuelCapacity      int64
	fuelPerSecond           float64
	burntOut                string // what it becomes
	refills, refillType     string // the kind of fuel it gives, or takes
	refillAmount            int64
	givenName               string
	// spell is what it does, if that is a spell which can be cast.
	spell *Spell
	// dyes are the names of its dyes, which everybody sees.
	dyes   [mostDyes]string
	isDyed bool
	// dyesWith is the name of the dye that a pot has.
	dyesWith string
	// calls is the weather that a scroll calls, or empty.
	calls  string
	fields Fields
	// plain is what everybody sees. An artifact has that of its base.
	plain *Kind
	// gives is what it does for a fight when it is worn, and looksLike how it
	// shows. Both take a while to work out, and players often change what they
	// wear. So they are kept from the first time on.
	gives     atomic.Pointer[fight.Gear]
	looksLike atomic.Pointer[likeness]
}

// Item is what one item of a stack is. Nobody changes one.
type Item struct {
	*Kind
	definition string
	fields     character.Fields
	// identity is the same for equal items only.
	identity string
	catalog  *Catalog
}

// Definition is the name of the item in the world.
func (item *Item) Definition() string { return item.definition }

// Saved is the definition of the item, and what differs from it.
func (item *Item) Saved() (definition string, fields character.Fields) {
	return item.definition, item.fields
}

// IsUnusable says that the world does not know the item any more. It is only
// kept.
func (item *Item) IsUnusable() bool { return item.isUnusable }

// Opens says whether the item is a key to a lock.
func (item *Item) Opens(lock string) bool { return lock != "" && item.key == lock }

// Vanishes says that nobody else gets the item when it is dropped.
func (item *Item) Vanishes() bool { return item.vanishes || item.isQuestItem }

// StaysWithOwner says that the item cannot be laid into anything.
func (item *Item) StaysWithOwner() bool { return item.cannotDrop || item.isUnusable || item.Vanishes() }

// CannotDrop says that the item cannot be dropped.
func (item *Item) CannotDrop() bool { return item.cannotDrop || item.isUnusable }

// joins says whether the two can be in one stack. One that is not identified
// never does, because two that did not join would show that they differ.
func (item *Item) joins(other *Item) bool {
	return item.isIdentified && !item.isUnusable && item.identity == other.identity
}

// Grams is what one weighs, as far as anybody can tell.
func (item *Item) Grams() int64 {
	if item.isQuestItem || item.group == Keys {
		return 0
	}
	return item.shown().grams
}

// shown is what a player may know about the item.
func (item *Item) shown() *Kind {
	if item.isIdentified {
		return item.Kind
	}
	return item.plain
}

// with returns the item with a field changed. Nil takes the field away.
func (item *Item) with(name string, value any) *Item {
	fields := maps.Clone(item.fields)
	if fields == nil {
		fields = character.Fields{}
	}
	if value == nil {
		delete(fields, name)
	} else {
		fields[name] = value
	}
	return item.catalog.Item(item.definition, fields)
}

// Changed returns the item with other fields. Money never changes.
func (item *Item) Changed(fields character.Fields) *Item {
	if item.isUnusable || item.IsMoney() {
		return item
	}
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		item = item.with(name, fields[name])
	}
	return item
}

// Identified returns the item as one that is identified.
func (item *Item) Identified() *Item {
	if item.isIdentified || item.isUnusable {
		return item
	}
	return item.with(fieldIdentified, true)
}

func whole(value int64) json.Number { return json.Number(strconv.FormatInt(value, 10)) }

// Stack is a number of equal items in one place. Nobody changes one that others
// can see.
type Stack struct {
	// Key stays as long as the stack is in the same place, and is never used
	// again.
	Key uint64
	*Item
	Count int64
	// Slot is where it is worn, and BagFor the group whose slot the bag is in.
	Slot   Slot
	BagFor Group
	// QuickSlot is the one that the player has put it into, or 0.
	QuickSlot uint8
}

// isApart says that the stack joins no other, nor another it.
func (stack *Stack) isApart() bool { return stack.Slot != NoSlot || stack.BagFor != NoGroup }

// NewKeys gives out the keys of stacks.
type NewKeys struct{ last uint64 }

func (keys *NewKeys) next() uint64 {
	keys.last++
	return keys.last
}

// Stack makes a stack that is in a new place.
func (keys *NewKeys) Stack(item *Item, count int64) Stack {
	return Stack{Key: keys.next(), Item: item, Count: count}
}

// Takes says whether so many of an item can join the stack.
func (stack *Stack) Takes(item *Item, count int64) bool {
	most := int64(MostCount)
	if item.IsMoney() {
		most = MostMoney
	}
	return item.isIdentified && !stack.isApart() && item.joins(stack.Item) && stack.Count <= most-count
}

// IsMoney says that the stack is money, worth as many copper coins as Count. That
// is so on the ground and in a chest. What a character has is in Carried.Money.
func (item *Item) IsMoney() bool { return item == item.catalog.money }

// Coin is a kind of money.
type Coin struct {
	Worth, Grams int64
	Name, Image  string
}

// Definition is what the world says about something, with all that it inherits
// and with only what it says itself.
type Definition struct{ All, Own Fields }

// Catalog has all definitions that have to do with items. It never changes
// after it was made.
type Catalog struct {
	definitions map[string]*known
	lists       map[string]*List
	materials   map[string]int64 // their quality
	artifacts   []artifact
	spells      map[string]*Spell
	// foundIn has the spells that can be cast by the kind of random items that
	// can hold them, in order.
	foundIn map[string][]*Spell
	// coins are from the most valuable to the least.
	coins    []Coin
	unusable *Kind
	money    *Item
}

// Money is the item for money of any amount.
func (catalog *Catalog) Money() *Item { return catalog.money }

// Knows says whether there is an item with this definition.
func (catalog *Catalog) Knows(definition string) bool { return catalog.definitions[definition] != nil }

type known struct {
	Definition
	item *Item // without anything that differs
}

// Wearable lists the definitions of what can be worn.
func (catalog *Catalog) Wearable() []string {
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(catalog.definitions)) {
		if catalog.definitions[id].item.slot != NoSlot {
			ids = append(ids, id)
		}
	}
	return ids
}

// Pots lists the definitions of pots of dye.
func (catalog *Catalog) Pots() []string {
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(catalog.definitions)) {
		if catalog.definitions[id].item.dyesWith != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// SlotsFor names the slots that something can be in, as they are saved. Only a
// ring has more than one.
func SlotsFor(fits Slot) []string {
	if fits == RightRing {
		return []string{places[RightRing].name, places[LeftRing].name}
	}
	return []string{places[fits].name}
}

// Item returns an item by its definition and what differs from it. Whatever
// the world does not know is kept, but cannot be used.
func (catalog *Catalog) Item(definition string, differs character.Fields) *Item {
	base := catalog.definitions[definition]
	if base != nil && len(differs) == 0 {
		return base.item
	}
	made := &Item{Kind: catalog.unusable, definition: definition, fields: differs, catalog: catalog, identity: identityOf(definition, differs)}
	if base == nil {
		return made
	}
	all := maps.Clone(base.All)
	if id, isArtifact := differs[fieldArtifact].(string); isArtifact {
		artifact := catalog.definitions[id]
		if artifact == nil {
			return made
		}
		overlay(all, artifact.Own)
	}
	for name, value := range differs {
		if number, ok := value.(json.Number); ok {
			value, _ = number.Float64()
		}
		all[name] = value
	}
	made.Kind = catalog.newKind(all)
	made.plain = base.item.plain
	return made
}

func identityOf(definition string, differs character.Fields) string {
	if len(differs) == 0 {
		return definition
	}
	text, _ := json.Marshal(differs) // In the order of the names. Fields can always be written.
	return definition + " " + string(text)
}
