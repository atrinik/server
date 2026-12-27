package items

import (
	"cmp"
	"maps"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// View is what a player may know of a stack. Two that are equal look the same.
type View struct {
	Count                   int64
	Name, Plural, GivenName string
	Group                   Group
	Image, Animation        string
	Grams                   int64
	Worn, Fits              Slot
	Use                     Use
	IsIdentified            bool
	Quality, Condition      int64
	IsMagical               bool
	IsCursed, IsDamned      bool // as far as known
	IsLit                   bool
	CannotBeDropped         bool
	IsUnusable              bool
	BagPercent              int64 // 0 is no bag
	BagOnlyFor, BagUsedFor  Group
	Copper                  int64 // for money that nobody has
	// Dyes are the names of its dyes, by the number of the colour.
	Dyes [mostDyes]string
	// DyeColours are the colours of Dyes, once Looks.Paint has added them. 0 is an
	// unknown one, or none. Pot has only its name before.
	DyeColours [mostDyes]Colour
	Pot        Pot
}

// View says what a player may know of a stack. Of one that is not identified
// that is what is true of its plain kind.
func (stack *Stack) View() View {
	if stack.IsMoney() {
		coin := stack.catalog.coinFor(stack.Count)
		return View{Count: 1, Name: coin.Name, Group: Valuables, Image: coin.Image, IsIdentified: true, Copper: stack.Count}
	}
	kind, shown := stack.Kind, stack.shown()
	view := View{
		Count: stack.Count, Name: shown.name, Plural: shown.plural, GivenName: kind.givenName, Group: kind.group, Image: shown.image, Animation: shown.animation,
		Grams: stack.Grams(), Worn: stack.Slot, Fits: kind.slot, Use: kind.use, IsIdentified: kind.isIdentified, IsLit: stack.Slot == Light,
		CannotBeDropped: stack.CannotDrop(), IsUnusable: kind.isUnusable, BagPercent: shown.bagPercent, BagOnlyFor: shown.bagOnlyFor, BagUsedFor: stack.BagFor, Dyes: kind.dyes,
	}
	if kind.isIdentified {
		view.Name, view.Plural = kind.fullName(), kind.fullPlural()
		view.Quality, view.Condition, view.IsMagical = kind.quality, kind.condition, kind.isMagical
		view.Pot.Name = kind.dyesWith
		if (kind.kind == "potion" || kind.kind == "scroll") && kind.spell == nil && kind.calls == "" {
			view.Use = NoUse
		}
		if kind.identifiedImage != "" {
			view.Image = kind.identifiedImage
		}
	}
	if kind.isIdentified || kind.isCurseKnown {
		view.IsDamned = kind.isDamned
		view.IsCursed = kind.isCursed && !kind.isDamned
	}
	view.Name, view.Plural, view.GivenName = Short(view.Name), Short(view.Plural), Short(view.GivenName)
	if max(len(view.Image), len(view.Animation)) > MostNameBytes {
		view.Image, view.Animation = "", ""
	}
	if view.Plural == view.Name {
		view.Plural = ""
	}
	return view
}

// coinFor is the most valuable coin that an amount has.
func (catalog *Catalog) coinFor(copper int64) Coin {
	for _, coin := range catalog.coins {
		if copper >= coin.Worth {
			return coin
		}
	}
	return Coin{Name: "money"}
}

// Details are what a player learns by looking closer.
type Details struct {
	Description string
	Copper      int64
	Facts       []Fact
}

// Fact is a value from the world: a text, or else a number in thousandths.
type Fact struct {
	Name, Text string
	Number     int32
}

// MostFacts is how many facts there are of an item, and MostTextBytes how long
// a description, or a part of what is read, can be.
const (
	MostFacts     = 64
	MostTextBytes = 4096
)

// factNames are the fields that are facts, in the order in which to show them.
// Those that end in a dot are all that begin so.
var factNames = []string{
	"requires.level", "requires.minimum_level", "requires.skill", "item_power", fieldBonus,
	"weapon.damage", "weapon.hit_bonus", "weapon.attack_delay_seconds", "weapon.range", "weapon.ammunition_type", "weapon.is_two_handed", "weapon.is_thrown",
	"attack.", "protection.", "armor.speed_limit_per_second", "bonus.", "food.nutrition", "food.health_restored", "food.mana_restored",
	fieldFuel, "light.fuel_capacity", "refill_amount", fieldCharges,
}

// Details says more about an item. If it is not identified, that is only what
// its plain kind is worth: anything else could give away what it is.
func (item *Item) Details() Details {
	if item.IsMoney() {
		return Details{Copper: 1}
	}
	kind := item.shown()
	details := Details{Copper: item.Worth()}
	if !item.isIdentified {
		return details
	}
	if kind.kind != "book" {
		details.Description = Cut(kind.text, MostTextBytes)
	}
	for _, name := range factNames {
		if !strings.HasSuffix(name, ".") {
			details.add(name, kind.fields[name])
			continue
		}
		for _, field := range slices.SortedFunc(maps.Keys(kind.fields), func(a, b string) int { return cmp.Compare(a, b) }) {
			if strings.HasPrefix(field, name) {
				details.add(field, kind.fields[field])
			}
		}
	}
	return details
}

func (details *Details) add(name string, value any) {
	fact := Fact{Name: name}
	switch value := value.(type) {
	case float64:
		fact.Number = int32(math.Round(min(max(value*1000, math.MinInt32), math.MaxInt32)))
	case bool:
		if value {
			fact.Number = 1000
		}
	case string:
		fact.Text = Cut(value, MostNameBytes)
	case []any:
		var words []string
		for _, one := range value {
			if word, isText := one.(string); isText {
				words = append(words, word)
			}
		}
		fact.Text = Cut(strings.Join(words, ", "), MostNameBytes)
	}
	if (fact.Number != 0 || fact.Text != "") && len(details.Facts) < MostFacts && len(name) <= MostNameBytes {
		details.Facts = append(details.Facts, fact)
	}
}

// Cut shortens a text to so many bytes, between two letters.
func Cut(text string, most int) string {
	if len(text) <= most {
		return text
	}
	for !utf8.RuneStart(text[most]) {
		most--
	}
	return text[:most]
}

// Parts splits a text that is read into parts that fit into one message each.
func Parts(text string) []string {
	parts := []string{}
	for len(text) > MostTextBytes {
		part := Cut(text, MostTextBytes)
		parts, text = append(parts, part), text[len(part):]
	}
	return append(parts, text)
}
