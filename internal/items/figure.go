package items

import (
	"cmp"
	"errors"
	"hash/maphash"
	"math/bits"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const (
	// mostParts is how many parts a figure has, mostPartsOfItem how many an item
	// gives, and mostDyes how many colours an item or part has. The protocol has room
	// for more parts, but pages from before December 2026 end the connection then.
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

// Figure is what everybody sees of a character: the things that it wears, and what
// was chosen for its body. Nobody changes one.
type Figure struct {
	Parts []Part
	// Print is the same for figures that look the same, and only for these. It
	// is another one each time the server runs.
	Print uint64
	// Bytes is about how long it is in a message.
	Bytes int
	// People and Choices are what the player has chosen for the body, as option,
	// value, option, value. Without choices People is 0.
	People  uint32
	Choices []uint32
	// plain is the same without them, or nil if there are none.
	plain *Figure

	once    sync.Once
	message any
}

// Message is what write makes of the figure the first time. All who see it are
// told the same, and in a crowd they are many.
func (figure *Figure) Message(write func(*Figure) any) any {
	figure.once.Do(func() { figure.message = write(figure) })
	return figure.message
}

// On returns the figure on a body for which somebody has chosen something.
func (figure *Figure) On(people uint32, choices []uint32) *Figure {
	var print maphash.Hash
	print.SetSeed(prints)
	maphash.WriteComparable(&print, [2]uint64{figure.Print, uint64(people)})
	bytes := figure.Bytes + 10
	for _, number := range choices {
		maphash.WriteComparable(&print, number)
		bytes += max(bits.Len32(number)+6, 7) / 7
	}
	return &Figure{Parts: figure.Parts, Print: print.Sum64(), Bytes: bytes, People: people, Choices: choices, plain: figure}
}

// Plain is the figure for a page that does not know what can be chosen.
func (figure *Figure) Plain() *Figure {
	if figure.plain != nil {
		return figure.plain
	}
	return figure
}

var prints = maphash.MakeSeed()

// LookPart is a part that shows an item, with the names of its colours. An empty
// one is as the picture has it.
type LookPart struct {
	Name    string   `json:"name"`
	Colours []string `json:"colours"`
}

// WornLook is what an item looks like when it is worn. Its different colours, in
// the order in which they first come, have the numbers 1 to 4. Takes has "dye" or
// "metal" for each of them, or is nil if nothing can be dyed.
type WornLook struct {
	Parts []LookPart `json:"parts"`
	Takes []string   `json:"takes"`
}

// Looks says what items look like when they are worn. It never changes.
type Looks struct {
	tints    map[string]Tint
	pictures map[string]*look
}

// NewLooks checks what the pictures of items look like, and the colours by name.
func NewLooks(tints map[string]Tint, pictures map[string]WornLook) (*Looks, error) {
	for name := range tints {
		if !isFigureName(name) {
			return nil, errors.New("a colour of worn items has a name that browsers cannot be told")
		}
	}
	looks := &Looks{tints, make(map[string]*look, len(pictures))}
	for picture, one := range pictures {
		made, err := newLook(one, tints)
		if err != nil {
			return nil, err
		}
		looks.pictures[picture] = made
	}
	return looks, nil
}

func isFigureName(name string) bool {
	return name != "" && len(name) <= mostFigureName && !strings.ContainsFunc(name, func(letter rune) bool {
		return (letter < 'a' || letter > 'z') && (letter < '0' || letter > '9') && letter != '_'
	})
}

// drawn is the order of the slots in a figure. Of two parts at one place, the
// first is seen: a cloak over armour, and armour for the legs over boots. What is under
// all other clothes comes last, so it is also the first that has no room, and then
// jewellery. What is in the face and at the belly is too small to be seen by others.
var drawn = [...]Slot{Weapon, Shield, Ranged, Head, Cloak, Body, Bracers, Hands, Belt, Legs, Feet, Neck, RightRing, LeftRing, Light, Tool, Ammunition, Talisman, Hair, HatOrnament, Ears, Wrists, Ankles, Socks, Underclothes}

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
	known := looks.look(&view)
	if known == nil {
		if glow == NoGlow {
			return nil
		}
		return []Part{{Glow: glow}}
	}
	parts := make([]Part, 0, len(known.parts))
	for index := range known.parts {
		one := looks.colour(&known.parts[index], &view)
		one.Glow = glow
		parts = append(parts, one)
	}
	return parts
}

// look returns nil if there is no picture of the item when it is worn.
func (looks *Looks) look(view *View) *look {
	picture := view.Image
	if name, number, found := cutLast(picture, "."); found && number != "" && strings.Trim(number, "0123456789") == "" {
		picture = name
	}
	if known := looks.pictures[picture]; known != nil && len(known.parts) > 0 {
		return known
	}
	return nil
}

// colour gives a part the colours of the dyes, or else its own.
func (looks *Looks) colour(part *lookPart, view *View) Part {
	one := Part{Name: part.name, Count: uint8(len(part.colours))}
	for index, name := range part.colours {
		tint, isDyed := looks.tints[view.Dyes[part.numbers[index]]]
		if !isDyed {
			tint = looks.tints[name]
		}
		one.Colours[index] = tint.Colour
	}
	return one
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
