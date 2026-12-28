package items

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/weather"
)

// MostNameBytes is how long a name or the name of a picture can be.
const MostNameBytes = 128

// mostPictureBytes is how long the names of an item's picture and animation are
// together at most, so that there is room for its own.
const mostPictureBytes = 100

// slots says where the kinds of the world are worn.
var slots = map[string]Slot{
	"weapon": Weapon, "bow": Ranged, "wand": Ranged, "rod": Ranged, "ammunition": Ammunition, "shield": Shield, "helmet": Head, "armor": Body,
	"cloak": Cloak, "bracers": Bracers, "gloves": Hands, "girdle": Belt, "pants": Legs, "boots": Feet, "amulet": Neck, "ring": RightRing,
	"trinket": Talisman, "skill_item": Tool, "lamp": Light, "underclothes": Underclothes, "socks": Socks,
}

// NewCatalog checks the definitions of items and all that belongs to them, spells
// included. The
// caller must not change anything in them later.
func NewCatalog(definitions map[string]Definition, lists map[string]*List, materials map[string]int64) (*Catalog, error) {
	catalog := &Catalog{definitions: make(map[string]*known, len(definitions)), lists: lists, materials: materials, spells: make(map[string]*Spell), foundIn: make(map[string][]*Spell)}
	catalog.unusable = &Kind{name: "unknown item", group: Materials, isUnusable: true, cannotDrop: true}
	catalog.unusable.plain = catalog.unusable
	money := &Kind{kind: "money", name: "money", group: Valuables, isIdentified: true}
	money.plain = money
	catalog.money = &Item{Kind: money, identity: "money", catalog: catalog}
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(definitions)) {
		all := definitions[id].All
		if kind := all.text("kind"); all.text("group") != "" || kind != "spell" && kind != flies {
			ids = append(ids, id)
			continue
		} else if kind == flies {
			continue
		}
		spell := newSpell(id, all, definitions[all.text("spell.effect")].All)
		if max(len(spell.Image), len(spell.Look.Image), len(spell.Look.Animation)) > MostNameBytes {
			return nil, errors.New("the picture of a spell has a longer name than browsers can be told")
		}
		catalog.spells[id] = spell
		if spell.CanBeCast {
			for _, kind := range [...]string{"wand", "rod"} {
				if slices.Contains(all.words("spell.found_in"), kind) {
					catalog.foundIn[kind] = append(catalog.foundIn[kind], spell)
				}
			}
		}
	}
	// What casts a spell needs them all.
	for _, id := range ids {
		kind := catalog.newKind(definitions[id].All)
		if max(len(strings.TrimSpace(kind.name+" "+kind.title)), len(strings.TrimSpace(kind.plural+" "+kind.title)), len(kind.image), len(kind.animation), len(kind.identifiedImage)) > MostNameBytes {
			return nil, errors.New("the name or picture of an item is longer than browsers can be told")
		}
		if kind.isUnderneath() {
			var gives fight.Gear
			if kind.addTo(&gives, false); gives != (fight.Gear{}) {
				return nil, fmt.Errorf("%s is for a fight, and %s cannot be", id, kind.kind)
			}
		}
		if kind.calls != "" && (kind.kind != "scroll" || kind.spell != nil || weather.Calls[kind.calls] == 0) {
			return nil, fmt.Errorf("%s does not call the weather as only a scroll can: %q", id, kind.calls)
		}
		if max(len(kind.image), len(kind.identifiedImage))+len(kind.animation) > mostPictureBytes {
			return nil, errors.New("the pictures of an item have names that are too long")
		}
		catalog.definitions[id] = &known{definitions[id], &Item{Kind: kind, definition: id, identity: id, catalog: catalog}}
		if kind.kind == "money" && kind.price > 0 {
			catalog.coins = append(catalog.coins, Coin{Worth: kind.price, Grams: kind.grams, Name: cmp.Or(kind.plural, kind.name), Image: kind.image})
		}
	}
	for _, id := range ids {
		kind := catalog.definitions[id].item.Kind
		// An artifact is as plain as what it changes.
		for base := id; ; {
			fields := definitions[base]
			if _, isArtifact := fields.Own["artifact.weight"]; !isArtifact || definitions[fields.Own.text("base")].All == nil || fields.Own.text("base") == base {
				kind.plain = catalog.definitions[base].item.Kind
				break
			}
			base = fields.Own.text("base")
		}
		catalog.addArtifact(id, definitions[id])
	}
	catalog.guessWorth(ids)
	slices.SortStableFunc(catalog.coins, func(a, b Coin) int { return cmp.Compare(b.Worth, a.Worth) })
	return catalog, catalog.checkLists()
}

// isUnderneath says whether something is worn under all other clothes. That may keep
// warm and look good, but does nothing in a fight, whatever a single one has in the
// world or in what was saved.
func (kind *Kind) isUnderneath() bool { return kind.slot == Underclothes || kind.slot == Socks }

func (catalog *Catalog) newKind(all Fields) *Kind {
	kind := &Kind{
		kind: all.text("kind"), name: cmp.Or(all.text(fieldName), all.text("kind")), plural: all.text("plural_name"), title: all.text("title"),
		image: all.text("image"), animation: all.text("animation"), identifiedImage: all.text("inventory_picture"), text: all.text("text"),
		price:        all.whole("price", 0, 1<<40),
		isIdentified: all.flag(fieldIdentified), isMagical: all.flag("is_magical") || all.number(fieldBonus) != 0,
		isForGood: all.flag("is_permanently_cursed") || all.flag("is_permanently_damned"),
		isCursed:  all.flag(fieldCursed) || all.flag("is_permanently_cursed"), isDamned: all.flag(fieldDamned) || all.flag("is_permanently_damned"),
		isCurseKnown: all.flag(fieldKnownCurse), givenName: all.text(fieldGivenName),
		cannotDrop: all.flag("cannot_be_dropped"), vanishes: all.flag("vanishes_when_dropped"), isQuestItem: all.flag("is_quest_item"),
		level: max(all.whole("requires.level", 0, 1000), all.whole("requires.minimum_level", 0, 1000)), strength: all.whole("bonus.strength", -100, 100),
		bagPercent: all.whole("bag.weight_percent", 0, 100),
		burnsOut:   all.flag("light.burns_out"), fuel: all.whole(fieldFuel, 0, 1e9), fuelCapacity: all.whole("light.fuel_capacity", 0, 1e9),
		fuelPerSecond: max(all.number("light.fuel_per_second"), 0), burntOut: all.text("light.becomes_when_burnt_out"),
		refillType: all.text("refill_type"), refillAmount: all.whole("refill_amount", 0, 1e9),
		isOpenFlame: all.flag("is_open_flame"), warmth: all.whole("warmth", 0, mostWarmth),
		dyes: all.dyes(), isDyed: all.isDyed(), dyesWith: all.text(fieldDyesWith), calls: all.text("calls_weather"), fields: all,
	}
	kind.plain = kind
	kind.grams = int64(min(max(all.number("weight_kg"), 0)*1000+0.5, mostGrams))
	if !all.flag("is_animated") {
		kind.animation = ""
	}
	kind.group = groupOf(all.text("group"))
	if kind.isQuestItem && kind.group != NoGroup {
		kind.group = Keys
	}
	kind.bagOnlyFor = groupOf(all.text("bag.only_for"))
	if kind.kind == "key" {
		kind.key = all.text("key")
	}
	kind.quality = all.whole(fieldQuality, 0, 100)
	if kind.quality == 0 {
		kind.quality = 100
		if quality, isKnown := catalog.materials[all.text("material")]; isKnown && quality > 0 {
			kind.quality = min(quality, 100)
		}
	}
	if kind.condition = all.whole(fieldCondition, 0, 100); kind.condition == 0 {
		kind.condition = kind.quality
	}
	kind.slot = slots[kind.kind]
	isThrown := all.flag("weapon.is_thrown")
	if isThrown && (kind.kind == "weapon" || kind.kind == "ammunition") {
		kind.slot = Ranged
	}
	kind.wholeStack = isThrown || kind.kind == "ammunition"
	if spell := catalog.spells[all.text(fieldSpell)]; spell != nil && casts[kind.kind] {
		if spell.CanBeCast {
			kind.spell = spell
		}
		if kind.title == "" && kind.kind != "spell_book" {
			kind.title = "of " + spell.Name
		}
	}
	kind.twoHanded = all.flag("weapon.is_two_handed")
	if kind.isUnderneath() {
		kind.strength = 0
	}
	switch kind.kind {
	case "food", "flesh":
		kind.use = Eat
	case "drink":
		kind.use = Drink
	case "book":
		if kind.text != "" {
			kind.use = Read
		}
	case "potion":
		kind.use = Drink
	case "scroll":
		kind.use = Read
	case "lamp":
		if all.number("light.strength_when_lit") > 0 {
			kind.use = Burn
		} else {
			kind.slot = NoSlot
		}
	case "lamp_fuel":
		kind.refills, kind.refillType = kind.refillType, ""
	}
	return kind
}

// overlay changes fields as an artifact does, whose fields may also add to what
// is there.
func overlay(all, changes Fields) {
	for name, value := range changes {
		if name == "base" || strings.HasPrefix(name, "artifact.") {
			continue
		}
		added, isNumber := value.(float64)
		target, isIncrease := name, false
		if before, found := strings.CutSuffix(name, "_increase"); found {
			target, isIncrease = before, true
		} else if before, found := strings.CutSuffix(name, "_increase_seconds"); found {
			target, isIncrease = before+"_seconds", true
		}
		if isIncrease && isNumber {
			all[target] = all.number(target) + added
			continue
		}
		all[name] = value
	}
}

func groupOf(name string) Group {
	if name == "" {
		return NoGroup
	}
	if index := slices.Index(groupNames[:], name); index > 0 {
		return Group(index)
	}
	return Materials
}

func (kind *Kind) fullName() string { return Short(strings.TrimSpace(kind.name + " " + kind.title)) }
func (kind *Kind) fullPlural() string {
	return Short(strings.TrimSpace(kind.plural + " " + kind.title))
}

// Short cuts a name to what browsers can be told. Those of the definitions are
// checked, but an object in the world or an artifact can make one longer.
func Short(name string) string {
	if len(name) <= MostNameBytes {
		return name
	}
	end := MostNameBytes
	for end > 0 && !utf8.RuneStart(name[end]) {
		end--
	}
	return name[:end]
}

// Coins are the kinds of money, from the most valuable to the least.
func (catalog *Catalog) Coins() []Coin { return catalog.coins }

// moneyGrams is what an amount weighs as the fewest coins.
func (catalog *Catalog) moneyGrams(copper int64) int64 {
	var grams int64
	for _, coin := range catalog.coins {
		grams = min(grams+min(copper/coin.Worth, mostSum/mostGrams)*coin.Grams, mostSum)
		copper %= coin.Worth
	}
	return grams
}
