package items

import (
	"cmp"
	"errors"
	"hash/maphash"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	// mostParts is how many parts a figure has, mostPartsOfItem how many an item
	// gives, and mostDyes how many colours an item or part has.
	mostParts       = 20
	mostPartsOfItem = 2
	mostDyes        = 4
	// mostFigureName is how long the name of a part, or of a dye, can be.
	mostFigureName = 40
	// fieldDye and a number from 1 on is the name of a dye.
	fieldDye = "dye."
)

// Glow is how the magic of an item shows. The numbers are those of the protocol.
type Glow uint8

// The ways in which magic shows.
const (
	NoGlow Glow = iota
	Gleam
	Flames
	Frost
	Sparks
)

// Colour is 0 as the picture has it, or else ColourIsSet with red, green and blue.
type Colour uint32

// ColourIsSet tells black from no colour, as in the protocol.
const ColourIsSet Colour = 1 << 24

// Part is something to draw on a body. Without a name only its glow shows.
type Part struct {
	Slot    Slot
	Glow    Glow
	Count   uint8 // of Colours
	Colours [mostDyes]Colour
	Name    string
}

// Figure is what everybody sees of the things that a character wears. Nobody
// changes one.
type Figure struct {
	Parts []Part
	// Print is the same for figures that look the same, and only for these. It
	// is another one each time the server runs.
	Print uint64
	// Bytes is about how long it is in a message.
	Bytes int

	once    sync.Once
	message any
}

// Message is what write makes of the figure the first time. All who see it are
// told the same, and in a crowd they are many.
func (figure *Figure) Message(write func(*Figure) any) any {
	figure.once.Do(func() { figure.message = write(figure) })
	return figure.message
}

var prints = maphash.MakeSeed()

// LookPart is a part that shows an item, with the names of its colours. An empty
// one is as the picture has it.
type LookPart struct {
	Name    string   `json:"name"`
	Colours []string `json:"colours"`
}

// Looks says what items look like when they are worn. It never changes.
type Looks struct {
	colours  map[string]Colour
	pictures map[string][]LookPart
}

// NewLooks checks what the pictures of items look like, and the colours by name.
func NewLooks(colours map[string]Colour, pictures map[string][]LookPart) (*Looks, error) {
	for name := range colours {
		if !isFigureName(name) {
			return nil, errors.New("a colour of worn items has a name that browsers cannot be told")
		}
	}
	for _, parts := range pictures {
		different := make(map[string]bool)
		if len(parts) > mostPartsOfItem {
			return nil, errors.New("an item that is worn has too many parts")
		}
		for _, part := range parts {
			if !isFigureName(part.Name) || len(part.Colours) > mostDyes {
				return nil, errors.New("a part of worn items has a name or colours that browsers cannot be told")
			}
			for _, name := range part.Colours {
				if _, isKnown := colours[name]; !isKnown && name != "" {
					return nil, errors.New("a part of worn items has a colour that the world does not know")
				}
				different[name] = true
			}
		}
		if len(different) > mostDyes {
			return nil, errors.New("an item that is worn has too many colours")
		}
	}
	return &Looks{colours, pictures}, nil
}

func isFigureName(name string) bool {
	return name != "" && len(name) <= mostFigureName && !strings.ContainsFunc(name, func(letter rune) bool {
		return (letter < 'a' || letter > 'z') && (letter < '0' || letter > '9') && letter != '_'
	})
}

// drawn is the order of the slots in a figure. Of two parts at one place, the
// first is seen: a cloak over armour, and armour for the legs over boots.
var drawn = [...]Slot{Weapon, Shield, Ranged, Head, Cloak, Body, Bracers, Hands, Belt, Legs, Feet, Neck, RightRing, LeftRing, Light, Tool, Ammunition, Talisman}

// shownGlows is which of several talismans is seen.
var shownGlows = [...]uint8{Flames: 0, Frost: 1, Sparks: 2, Gleam: 3, NoGlow: 4}

// Figure is what others see of what the character wears. Nothing else that they
// wear, or that is special about it, may show in any way.
func (looks *Looks) Figure(carried *Carried) *Figure {
	figure := &Figure{}
	if looks != nil && carried != nil {
		var worn [slotCount][]Part
		for index := range carried.Stacks {
			if stack := &carried.Stacks[index]; stack.Slot != NoSlot && !stack.isUnusable {
				for _, part := range looks.parts(stack) {
					part.Slot = stack.Slot
					worn[stack.Slot] = append(worn[stack.Slot], part)
				}
			}
		}
		if talismans := worn[Talisman]; len(talismans) > 0 {
			worn[Talisman] = []Part{slices.MinFunc(talismans, func(a, b Part) int {
				return cmp.Or(cmp.Compare(shownGlows[a.Glow], shownGlows[b.Glow]), cmp.Compare(a.Name, b.Name), slices.Compare(a.Colours[:], b.Colours[:]))
			})}
		}
		for _, slot := range drawn {
			figure.Parts = append(figure.Parts, worn[slot]...)
		}
		figure.Parts = figure.Parts[:min(len(figure.Parts), mostParts)]
	}
	var print maphash.Hash
	print.SetSeed(prints)
	for index := range figure.Parts {
		part := &figure.Parts[index]
		maphash.WriteComparable(&print, *part)
		figure.Bytes += 12 + len(part.Name) + 4*int(part.Count)
	}
	figure.Print = print.Sum64()
	return figure
}

// likeness is how an item shows in a world, but for the slot.
type likeness struct {
	looks *Looks
	parts []Part
}

// parts shows a worn item, wherever it is worn. The caller must not change them.
func (looks *Looks) parts(stack *Stack) []Part {
	known := stack.Kind.looksLike.Load()
	if known == nil || known.looks != looks {
		known = &likeness{looks, looks.partsOf(stack)}
		stack.Kind.looksLike.Store(known)
	}
	return known.parts
}

// partsOf shows an item by the picture that its owner sees.
func (looks *Looks) partsOf(stack *Stack) []Part {
	glow, view := stack.glow(), stack.View()
	picture := view.Image
	if name, number, found := cutLast(picture, "."); found && number != "" && strings.Trim(number, "0123456789") == "" {
		picture = name
	}
	shown := looks.pictures[picture]
	if len(shown) == 0 {
		if glow == NoGlow {
			return nil
		}
		return []Part{{Glow: glow}}
	}
	parts := make([]Part, 0, mostPartsOfItem)
	var different []string // in the order in which the dyes count them
	for _, part := range shown {
		one := Part{Glow: glow, Name: part.Name, Count: uint8(len(part.Colours))}
		for index, name := range part.Colours {
			number := slices.Index(different, name)
			if number < 0 {
				number, different = len(different), append(different, name)
			}
			colour, isDyed := looks.colours[view.Dyes[number]]
			if !isDyed {
				colour = looks.colours[name]
			}
			one.Colours[index] = colour
		}
		parts = append(parts, one)
	}
	return parts
}

func cutLast(text, separator string) (before, after string, found bool) {
	if index := strings.LastIndex(text, separator); index >= 0 {
		return text[:index], text[index+len(separator):], true
	}
	return text, "", false
}

// glow says how the magic of an item shows, also if it is not identified. It does
// not say how strong it is, or whether it does good.
func (item *Item) glow() Glow {
	if !item.isMagical {
		return NoGlow
	}
	glow, most := Gleam, 0.0
	for _, harm := range [...]struct {
		field string
		glow  Glow
	}{{"attack.fire", Flames}, {"attack.cold", Frost}, {"attack.electricity", Sparks}} {
		if value := item.Kind.fields.number(harm.field); value > most {
			glow, most = harm.glow, value
		}
	}
	return glow
}

// dyes are the names of what an item is dyed with, by the number of the colour.
// One that browsers cannot be told is left out, but stays with the item.
func (fields Fields) dyes() (names [mostDyes]string) {
	for index := range names {
		if name := fields.text(fieldDye + strconv.Itoa(index+1)); isFigureName(name) {
			names[index] = name
		}
	}
	return names
}

// isDyed says that something was dyed, whether or not the world still knows how.
func (fields Fields) isDyed() bool {
	for index := range mostDyes {
		if fields.text(fieldDye+strconv.Itoa(index+1)) != "" {
			return true
		}
	}
	return false
}
