package items

import (
	"errors"
	"math/rand/v2"
	"slices"

	"github.com/atrinik/server/internal/character"
)

const (
	// mostFound is how many stacks one treasure can have, and mostDeep how many
	// lists can lead to each other.
	mostFound = 100
	mostDeep  = 32
	// Whatever is not magical is an artifact once in twenty times.
	artifactPercent = 5
)

// List is a treasure list. It tries every entry, or picks one.
type List struct {
	PicksOne bool    `json:"picks_one"`
	Entries  []Entry `json:"entries"`
}

// Entry is one entry of a List. docs/WORLD_FIELDS.md in atrinik/content explains
// the fields.
type Entry struct {
	Item      string `json:"item"`
	List      string `json:"list"`
	IsNothing bool   `json:"is_nothing"`

	Weight       *int64 `json:"weight"`
	Chance       *int64 `json:"chance_percent"`
	ChanceOneIn  int64  `json:"chance_one_in"`
	MinimumLevel int64  `json:"minimum_level"`

	CountUpTo      int64  `json:"count_up_to"`
	BonusUpTo      int64  `json:"magic_bonus_up_to"`
	Bonus          int64  `json:"magic_bonus"`
	Quality        *int64 `json:"quality_percent"`
	QualitySpread  int64  `json:"quality_spread"`
	ExtraQuality   int64  `json:"extra_quality_up_to"`
	Style          string `json:"treasure_style"`
	ArtifactChance *int64 `json:"artifact_chance_percent"`
	Name           string `json:"name"`

	Then      []Entry `json:"then"`
	Otherwise []Entry `json:"otherwise"`
}

// Found is one thing that a treasure list gave: a stack, or a trap.
type Found struct {
	Item  *Item
	Count int64
	Trap  string // its definition, if it is one
}

type artifact struct {
	id   string
	kind string
	// weight is its share among those that can be chosen.
	weight, level   int64
	onlyOn, neverOn []any
	style           string
	replaces        bool
}

func (catalog *Catalog) addArtifact(id string, definition Definition) {
	own := definition.Own
	if weight := own.whole("artifact.weight", 0, 1e6); weight > 0 && own["artifact.is_random"] != false {
		one := artifact{id: id, kind: definition.All.text("kind"), weight: weight, level: own.whole("artifact.minimum_level", 0, 1000),
			style: own.text("artifact.treasure_style"), replaces: own.flag("artifact.replaces_item")}
		one.onlyOn, _ = own["artifact.only_on"].([]any)
		one.neverOn, _ = own["artifact.never_on"].([]any)
		catalog.artifacts = append(catalog.artifacts, one)
	}
}

// checkLists refuses lists that lead to nowhere.
func (catalog *Catalog) checkLists() error {
	var check func([]Entry) error
	check = func(entries []Entry) error {
		for index := range entries {
			entry := &entries[index]
			if entry.List != "" && catalog.lists[entry.List] == nil {
				return errors.New("a treasure list leads to one that is not there")
			}
			if entry.Weight != nil && *entry.Weight < 0 {
				return errors.New("a treasure list has a weight below 0")
			}
			if err := errors.Join(check(entry.Then), check(entry.Otherwise)); err != nil {
				return err
			}
		}
		return nil
	}
	for _, list := range catalog.lists {
		if err := check(list.Entries); err != nil {
			return err
		}
	}
	return nil
}

// roll is one treasure being made.
type roll struct {
	catalog *Catalog
	level   int64
	random  *rand.Rand
	isPlain bool // no artifacts
	found   []Found
}

// Roll makes the treasure of a list, for a level.
func (catalog *Catalog) Roll(list string, level int64, random *rand.Rand) []Found {
	return catalog.roll(list, level, random, false)
}

// RollPlain does the same without artifacts, whatever the list says.
func (catalog *Catalog) RollPlain(list string, level int64, random *rand.Rand) []Found {
	return catalog.roll(list, level, random, true)
}

func (catalog *Catalog) roll(list string, level int64, random *rand.Rand, isPlain bool) []Found {
	roll := &roll{catalog: catalog, level: max(level, 1), random: random, isPlain: isPlain}
	roll.list(list, &Entry{}, 0)
	return roll.found
}

// list goes through a list. What the entry that led here sets counts unless
// something in the list sets it too.
func (roll *roll) list(name string, from *Entry, depth int) {
	list := roll.catalog.lists[name]
	if list == nil || depth > mostDeep {
		return
	}
	if list.PicksOne {
		roll.pick(list.Entries, from, depth)
	} else {
		roll.try(list.Entries, from, depth)
	}
}

func (roll *roll) try(entries []Entry, from *Entry, depth int) {
	for index := range entries {
		entry := &entries[index]
		isGiven := entry.Chance == nil || roll.random.Int64N(100) < *entry.Chance
		if entry.ChanceOneIn > 0 {
			isGiven = roll.random.Int64N(entry.ChanceOneIn) == 0
		}
		if isGiven {
			roll.give(entry, from, roll.level/2+1, depth)
			roll.try(entry.Then, from, depth+1)
		} else {
			roll.try(entry.Otherwise, from, depth+1)
		}
	}
}

func (roll *roll) pick(entries []Entry, from *Entry, depth int) {
	weight := func(entry *Entry) int64 {
		if entry.Weight == nil {
			return 100
		}
		return *entry.Weight
	}
	var all int64
	for index := range entries {
		all += weight(&entries[index])
	}
	if all == 0 {
		return
	}
	for range 11 {
		left := roll.random.Int64N(all)
		for index := range entries {
			entry := &entries[index]
			if left -= weight(entry); left >= 0 {
				continue
			}
			if entry.MinimumLevel <= roll.level {
				roll.give(entry, from, roll.level, depth)
				return
			}
			break // Another one.
		}
	}
}

// give gives what an entry leads to. Wealth is worth more by the factor.
func (roll *roll) give(entry, from *Entry, factor int64, depth int) {
	merged := *entry
	if merged.Style == "" {
		merged.Style = from.Style
	}
	if merged.ArtifactChance == nil {
		merged.ArtifactChance = from.ArtifactChance
	}
	if merged.Quality == nil && merged.ExtraQuality == 0 {
		merged.Quality, merged.QualitySpread, merged.ExtraQuality = from.Quality, from.QualitySpread, from.ExtraQuality
	}
	if merged.Name == "" {
		merged.Name = from.Name
	}
	if entry.List != "" {
		roll.list(entry.List, &merged, depth+1)
		return
	}
	base := roll.catalog.definitions[entry.Item]
	if entry.IsNothing || base == nil || len(roll.found) >= mostFound {
		return // What is no item, such as a disease, is not for here.
	}
	count := base.All.whole("count", 1, MostCount)
	if entry.CountUpTo > 1 && count == 1 {
		count = 1 + roll.random.Int64N(min(entry.CountUpTo, MostCount))
	}
	switch base.item.kind {
	case "money":
		roll.addMoney(base.item.price * count)
	case "wealth":
		roll.addMoney(base.item.price * factor * (81 + roll.random.Int64N(40)) / 100)
	case "trap":
		roll.found = append(roll.found, Found{Trap: entry.Item})
	default:
		if base.item.group == NoGroup {
			return
		}
		if item := roll.make(base, &merged); item != nil {
			roll.found = append(roll.found, Found{Item: item, Count: count})
		}
	}
}

func (roll *roll) addMoney(copper int64) {
	if copper > 0 {
		roll.found = append(roll.found, Found{Item: roll.catalog.money, Count: min(copper, MostMoney)})
	}
}

// make decides what is special about an item. It returns nil for one that would
// be useless for good.
func (roll *roll) make(base *known, entry *Entry) *Item {
	kind, fields := base.item.Kind, character.Fields{}
	definition := base.item.definition
	needsArtifact := false
	switch kind.kind {
	case "potion", "scroll", "ring", "amulet":
		needsArtifact = !kind.isMagical && base.All.text("casts.spell") == "" && kind.text == "" && isGeneric(base)
	case "wand", "rod":
		if base.All.text(fieldSpell) == "" && (roll.isPlain || !roll.enchant(kind.kind, fields)) {
			return nil
		}
	case "spell_book":
		if base.All.text(fieldSpell) == "" {
			return nil // What reading one does is not built yet.
		}
	}
	chance := int64(artifactPercent)
	if entry.ArtifactChance != nil {
		if chance += *entry.ArtifactChance; *entry.ArtifactChance == 0 {
			chance = 0
		}
	}
	if roll.isPlain || kind.isUnderneath() {
		if needsArtifact {
			return nil
		}
		chance = 0
	}
	isArtifact := false
	if needsArtifact || !kind.isMagical && !kind.isQuestItem && roll.random.Int64N(100) < chance {
		if chosen := roll.artifact(base, entry.Style); chosen != nil {
			isArtifact = true
			if chosen.replaces {
				definition = chosen.id
			} else {
				fields[fieldArtifact] = chosen.id
			}
		} else if needsArtifact {
			return nil
		}
	}
	if entry.Name != "" && !isArtifact {
		fields[fieldName] = entry.Name
	}
	if kind.slot != NoSlot && (kind.group == Weapons || kind.group == Clothing) {
		if bonus := roll.bonus(entry); bonus != 0 && !kind.isUnderneath() {
			fields[fieldBonus] = whole(bonus)
			if bonus < 0 {
				fields[fieldCursed] = true
			}
		}
		made := roll.catalog.Item(definition, fields)
		quality := made.quality
		if entry.Quality != nil {
			quality = *entry.Quality + roll.random.Int64N(max(entry.QualitySpread, 0)+1)
		}
		quality = min(max(quality+roll.random.Int64N(max(entry.ExtraQuality, 0)+1), 1), 100)
		if quality != made.quality {
			fields[fieldQuality], fields[fieldCondition] = whole(quality), whole(quality)
		}
	}
	return roll.catalog.Item(definition, fields)
}

// enchant puts a random spell into a wand or rod, of those that can be cast. It
// says whether there is one.
func (roll *roll) enchant(kind string, fields character.Fields) bool {
	able := roll.catalog.foundIn[kind]
	if len(able) == 0 {
		return false
	}
	spell := able[roll.random.IntN(len(able))]
	fields[fieldSpell], fields[fieldLevel] = spell.ID, whole(1+roll.random.Int64N(max(roll.level, 1)))
	if kind == "wand" {
		fields[fieldCharges] = whole(spell.leastCharges + roll.random.Int64N(max(spell.mostCharges-spell.leastCharges, 0)+1))
	}
	return true
}

// isGeneric says whether something is only there to become something else.
func isGeneric(base *known) bool {
	for name := range base.All {
		if len(name) > 6 && (name[:6] == "bonus." || name[:6] == "attack") || len(name) > 11 && name[:11] == "protection." {
			return false
		}
	}
	return true
}

// bonus is what an item is better than usual. A high level makes a high one
// likelier. One in twenty is worse, and cursed.
func (roll *roll) bonus(entry *Entry) int64 {
	if entry.Bonus != 0 || entry.BonusUpTo <= 0 {
		return entry.Bonus
	}
	var bonus int64
	for bonus < entry.BonusUpTo && roll.random.Int64N(100) < min(5+roll.level, 90) {
		bonus++
	}
	if roll.random.IntN(20) == 0 {
		return -max(bonus, 1)
	}
	return bonus
}

func (roll *roll) artifact(base *known, style string) *artifact {
	var able []*artifact
	var all int64
	for index := range roll.catalog.artifacts {
		one := &roll.catalog.artifacts[index]
		if one.kind != base.item.kind || one.level > roll.level || style != "" && one.style != "" && one.style != style ||
			len(one.onlyOn) > 0 && !slices.Contains(one.onlyOn, any(base.item.definition)) || slices.Contains(one.neverOn, any(base.item.definition)) {
			continue
		}
		able = append(able, one)
		all += one.weight
	}
	if all == 0 {
		return nil
	}
	left := roll.random.Int64N(all)
	for _, one := range able {
		if left -= one.weight; left < 0 {
			return one
		}
	}
	return nil
}
