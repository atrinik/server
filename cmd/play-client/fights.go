package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	playv1alpha1 "github.com/atrinik/protocol/gen/go/atrinik/play/v1alpha1"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	fightHelp = `In a fight: foes, target THING (0 for nobody), attack THING, self, fight [THING [PERCENT]] until one of you is dead (without a number, the nearest) or less than PERCENT of your health is left,
and rest, which sits down until you are well. sit, stand. spells, shoot [THING] or shoot to DIRECTION from 0 to 255 with 0 to the north, cast SPELL [THING] or cast SPELL to DIRECTION,
and slot NUMBER item ITEM, slot NUMBER spell SPELL or slot NUMBER for nothing.`
	// longestFight is after how long the client gives up, or stops resting.
	longestFight = 5 * time.Minute
	// closeTiles is how near the client goes to somebody it fights.
	closeTiles = 1.2
	// tiringCold is from when on nobody recovers outside.
	tiringCold = 50
)

var errTooCold = errors.New("you are too cold to recover outside; go indoors or to a fire")

// arms is what the client knows about fights. The mutex of the picture protects
// it.
type arms struct {
	vitals   *playv1alpha1.Vitals
	recovers time.Time // when the last action is over
	cold     *playv1alpha1.Cold
	progress *playv1alpha1.Progress
	skills   map[uint32]*playv1alpha1.Skill
	effects  map[uint32]*playv1alpha1.Effect
	spells   map[uint32]*playv1alpha1.Spell
	slots    map[uint32]*playv1alpha1.QuickSlot
	facts    map[string]*playv1alpha1.Fact
	target   *playv1alpha1.Targeted
	// foes are the creatures in sight that can be attacked.
	foes   map[uint32]*playv1alpha1.Thing
	deaths int
	// serverHasFights: the server has them, and the client asked for them.
	serverHasFights bool
	// serverHasResting is the same for sitting down.
	serverHasResting bool
}

func (client *client) forgetFights() {
	client.vitals, client.cold, client.progress, client.target = nil, nil, nil, nil
	client.skills, client.effects, client.facts = make(map[uint32]*playv1alpha1.Skill), make(map[uint32]*playv1alpha1.Effect), make(map[string]*playv1alpha1.Fact)
	client.foes = make(map[uint32]*playv1alpha1.Thing)
	client.spells, client.slots = make(map[uint32]*playv1alpha1.Spell), make(map[uint32]*playv1alpha1.QuickSlot)
}

// nameFor says what to call somebody in a fight. The caller has the mutex.
func (client *client) nameFor(id uint32) string {
	switch {
	case id == client.arrived.GetOwnId():
		return "you"
	case id == 0:
		return "something"
	}
	return cmp.Or(client.names[id], "somebody")
}

// hearFights takes in a message about fights. The caller has the mutex.
func (client *client) hearFights(message *playv1alpha1.ServerMessage) {
	switch kind := message.GetMessage().(type) {
	case *playv1alpha1.ServerMessage_Characters:
		client.forgetFights()
	case *playv1alpha1.ServerMessage_Arrived:
		client.target = nil
		clear(client.foes)
	case *playv1alpha1.ServerMessage_Sight:
		for _, thing := range kind.Sight.GetThings() {
			if thing.GetCanBeAttacked() {
				client.foes[thing.GetId()] = thing
			}
		}
		for _, health := range kind.Sight.GetHealth() {
			if foe := client.foes[health.GetId()]; foe != nil {
				foe.HealthPercent = health.GetPercent()
			}
		}
		for _, id := range kind.Sight.GetGone() {
			delete(client.foes, id)
		}
	case *playv1alpha1.ServerMessage_Fight:
		for _, shot := range kind.Fight.GetShots() {
			fmt.Fprintf(client.output, "It flies: %s, for %d ticks.\n", shot.GetImage(), shot.GetTicks())
		}
		for _, hit := range kind.Fight.GetHits() {
			by, on := client.nameFor(hit.GetBy()), client.nameFor(hit.GetOn())
			switch hit.GetResult() {
			case playv1alpha1.Hit_RESULT_MISSED:
				fmt.Fprintf(client.output, "Miss: %s at %s.\n", by, on)
			case playv1alpha1.Hit_RESULT_HEALED:
				fmt.Fprintf(client.output, "Healed: %s by %d.\n", on, hit.GetAmount())
			case playv1alpha1.Hit_RESULT_HIT:
				damage := ""
				if hit.GetDamage() != "" {
					damage = ", " + hit.GetDamage()
				}
				fmt.Fprintf(client.output, "Hit: %s at %s for %d%s.\n", by, on, hit.GetAmount(), damage)
			}
		}
	case *playv1alpha1.ServerMessage_Died:
		client.deaths++
		fmt.Fprintf(client.output, "You died, by %s. You wake up at your safe place.\n", cmp.Or(kind.Died.GetBy(), "nobody"))
	case *playv1alpha1.ServerMessage_Targeted:
		client.target = kind.Targeted
	case *playv1alpha1.ServerMessage_Own:
		own := kind.Own
		if own.GetIsStart() {
			foes := client.foes
			client.forgetFights()
			client.foes = foes
		}
		if busy := own.GetBusyTicks(); busy > 0 {
			client.recovers = time.Now().Add(time.Duration(busy) * time.Second / 20)
		}
		client.vitals, client.cold = cmp.Or(own.GetVitals(), client.vitals), cmp.Or(own.GetCold(), client.cold)
		if progress := own.GetProgress(); progress != nil {
			if client.progress != nil && client.progress.GetLevel() != progress.GetLevel() {
				fmt.Fprintf(client.output, "You are level %d now.\n", progress.GetLevel())
			}
			client.progress = progress
		}
		for _, skill := range own.GetSkills() {
			client.skills[skill.GetId()] = skill
		}
		for _, effect := range own.GetEffects() {
			client.effects[effect.GetId()] = effect
		}
		for _, id := range own.GetEffectsGone() {
			delete(client.effects, id)
		}
		for _, spell := range own.GetSpells() {
			client.spells[spell.GetId()] = spell
		}
		for _, id := range own.GetSpellsGone() {
			delete(client.spells, id)
		}
		for _, slot := range own.GetQuickSlots() {
			client.slots[slot.GetSlot()] = slot
		}
		for _, fact := range own.GetFacts() {
			client.facts[fact.GetName()] = fact
		}
	}
}

func (client *client) showSelf() {
	fmt.Fprintf(client.output, "Health %d of %d, mana %d of %d, level %d with %d experience; the next begins with %d.\n", client.vitals.GetHealth(), client.vitals.GetMaxHealth(),
		client.vitals.GetMana(), client.vitals.GetMaxMana(), client.progress.GetLevel(), client.progress.GetExperience(), client.progress.GetNextLevel())
	if cold := client.cold; cold.GetNow() > 0 || cold.GetGoal() > 0 {
		fmt.Fprintf(client.output, "You are %d cold of 100, and it goes to %d.\n", cold.GetNow(), cold.GetGoal())
	}
	for _, id := range slices.Sorted(maps.Keys(client.skills)) {
		skill := client.skills[id]
		fmt.Fprintf(client.output, "  skill %s: level %d, %d experience\n", skill.GetName(), skill.GetProgress().GetLevel(), skill.GetProgress().GetExperience())
	}
	for _, id := range slices.Sorted(maps.Keys(client.effects)) {
		effect := client.effects[id]
		fmt.Fprintf(client.output, "  effect %s: %s, %d s\n", effect.GetName(), effect.GetDescription(), effect.GetSeconds())
	}
	for _, name := range slices.Sorted(maps.Keys(client.facts)) {
		fmt.Fprintf(client.output, "  %s: %d\n", name, client.facts[name].GetNumber())
	}
}

func (client *client) aim(thing uint32, attacks bool) error {
	return client.ask(func() bool { return client.done == client.request }, func(request uint32) *playv1alpha1.ClientMessage {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Target{Target: &playv1alpha1.Target{Request: request, Thing: thing, Attack: attacks}}}
	})
}

func (client *client) showSpells() {
	for _, id := range slices.Sorted(maps.Keys(client.spells)) {
		spell := client.spells[id]
		fmt.Fprintf(client.output, "  %d: %s, %d mana, %d tiles, %s\n", id, spell.GetName(), spell.GetMana(), spell.GetTiles(), shortName(spell.GetAim(), "AIM_"))
	}
	for _, number := range slices.Sorted(maps.Keys(client.slots)) {
		switch slot := client.slots[number]; what := slot.GetWhat().(type) {
		case *playv1alpha1.QuickSlot_Item:
			fmt.Fprintf(client.output, "  slot %d: %s\n", number, client.carried[what.Item].GetName())
		case *playv1alpha1.QuickSlot_Spell:
			fmt.Fprintf(client.output, "  slot %d: the spell %s\n", number, client.spells[what.Spell].GetName())
		default:
			if slot.GetName() != "" {
				fmt.Fprintf(client.output, "  slot %d: no %s left\n", number, slot.GetName())
			}
		}
	}
}

// shootOrCast reads shoot [THING | to DIRECTION], cast SPELL [THING | to DIRECTION]
// or slot NUMBER [item ITEM | spell SPELL].
func (client *client) shootOrCast(words []string) error {
	var numbers []uint32
	word := ""
	for _, one := range words[1:] {
		if number, err := strconv.ParseUint(one, 10, 32); err == nil {
			numbers = append(numbers, uint32(number))
		} else if one == "to" || one == "item" || one == "spell" {
			word = one
		} else {
			return errItemUsage
		}
	}
	first := uint32(0)
	if words[0] != "shoot" {
		if len(numbers) == 0 {
			return errItemUsage
		}
		first, numbers = numbers[0], numbers[1:]
	}
	if len(numbers) > 1 || len(numbers) == 0 && word != "" || words[0] == "slot" && len(numbers) == 1 && word != "item" && word != "spell" ||
		words[0] != "slot" && (word == "item" || word == "spell") {
		return errItemUsage
	}
	if words[0] != "slot" {
		// The server refuses what comes before the last action is over.
		client.mu.Lock()
		recovers := client.recovers
		client.mu.Unlock()
		time.Sleep(time.Until(recovers))
	}
	err := client.ask(func() bool { return client.done == client.request }, func(request uint32) *playv1alpha1.ClientMessage {
		switch words[0] {
		case "shoot":
			shoot := &playv1alpha1.Shoot{Request: request}
			if word == "to" {
				shoot.At = &playv1alpha1.Shoot_Direction{Direction: numbers[0]}
			} else if len(numbers) > 0 {
				shoot.At = &playv1alpha1.Shoot_Thing{Thing: numbers[0]}
			}
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Shoot{Shoot: shoot}}
		case "cast":
			cast := &playv1alpha1.Cast{Request: request, Spell: first}
			if word == "to" {
				cast.At = &playv1alpha1.Cast_Direction{Direction: numbers[0]}
			} else if len(numbers) > 0 {
				cast.At = &playv1alpha1.Cast_Thing{Thing: numbers[0]}
			}
			return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Cast{Cast: cast}}
		}
		into := &playv1alpha1.SetQuickSlot{Request: request, Slot: first}
		if word == "item" {
			into.What = &playv1alpha1.SetQuickSlot_Item{Item: numbers[0]}
		} else if word == "spell" {
			into.What = &playv1alpha1.SetQuickSlot_Spell{Spell: numbers[0]}
		}
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_SetQuickSlot{SetQuickSlot: into}}
	})
	if err == nil {
		fmt.Fprintln(client.output, "Done.")
	}
	return err
}

// handleFight does the commands about fights. It says whether it was one.
func (client *client) handleFight(words []string) (bool, error) {
	switch words[0] {
	case "foes", "target", "attack", "self", "fight", "rest", "sit", "stand", "spells", "shoot", "cast", "slot":
	default:
		return false, nil
	}
	client.mu.Lock()
	isThere, knows := client.arrived != nil, client.serverHasFights
	client.mu.Unlock()
	if !knows {
		return true, errors.New("this server has no fights")
	}
	if !isThere {
		return true, errNotThere
	}
	switch words[0] {
	case "sit", "stand":
		if err := client.sit(words[0] == "sit"); err != nil {
			return true, err
		}
		fmt.Fprintln(client.output, "Done.")
		return true, nil
	case "shoot", "cast", "slot":
		return true, client.shootOrCast(words)
	case "spells":
		client.mu.Lock()
		defer client.mu.Unlock()
		client.showSpells()
		return true, nil
	}
	thing := uint32(0)
	if len(words) > 1 {
		number, err := strconv.ParseUint(words[1], 10, 32)
		if err != nil {
			return true, errItemUsage
		}
		thing = uint32(number)
	} else if words[0] == "target" || words[0] == "attack" {
		return true, errItemUsage
	}
	switch words[0] {
	case "self":
		if err := client.waitFor(patience, func() bool { return client.vitals != nil }); err != nil {
			return true, err
		}
		client.mu.Lock()
		defer client.mu.Unlock()
		client.showSelf()
	case "foes":
		client.mu.Lock()
		defer client.mu.Unlock()
		for _, id := range slices.Sorted(maps.Keys(client.foes)) {
			foe := client.foes[id]
			fmt.Fprintf(client.output, "  %d: %s, %s, health %d %%%s\n", id, foe.GetName(), shortName(foe.GetDanger(), "DANGER_"), foe.GetHealthPercent(), client.distance(client.others[id]))
		}
	case "rest":
		if client.canSit() {
			if err := client.sit(true); err != nil {
				return true, err
			}
		}
		isTooCold := false
		if err := client.waitFor(longestFight, func() bool {
			isTooCold = client.cold.GetNow() >= tiringCold && client.cold.GetGoal() >= tiringCold
			return isTooCold || client.vitals != nil && client.vitals.GetHealth() == client.vitals.GetMaxHealth()
		}); err != nil {
			return true, err
		}
		if isTooCold {
			return true, errTooCold
		}
		fmt.Fprintln(client.output, "You are well.")
	case "fight":
		least := uint64(0)
		if len(words) > 2 {
			var err error
			if least, err = strconv.ParseUint(words[2], 10, 7); err != nil {
				return true, errItemUsage
			}
		}
		return true, client.fight(thing, uint32(least))
	default:
		if err := client.aim(thing, words[0] == "attack"); err != nil {
			return true, err
		}
		fmt.Fprintln(client.output, "Done.")
	}
	return true, nil
}

func (client *client) canSit() bool {
	client.mu.Lock()
	defer client.mu.Unlock()
	return client.serverHasResting
}

// sit asks to sit down after the steps so far, or to stand up.
func (client *client) sit(down bool) error {
	if !client.canSit() {
		return errors.New("nobody can sit on this server")
	}
	client.mu.Lock()
	last := client.last
	client.mu.Unlock()
	return client.ask(func() bool { return client.done == client.request }, func(request uint32) *playv1alpha1.ClientMessage {
		return &playv1alpha1.ClientMessage{Message: &playv1alpha1.ClientMessage_Sit{Sit: &playv1alpha1.Sit{Request: request, Down: down, LastStep: last}}}
	})
}

// waitFor waits until something is so. It is asked with the mutex.
func (client *client) waitFor(longest time.Duration, isSo func() bool) error {
	late := time.After(longest)
	for {
		client.mu.Lock()
		is := isSo()
		client.mu.Unlock()
		if is {
			return nil
		}
		select {
		case <-client.news:
		case <-client.ended:
			return errBroke
		case <-late:
			return errors.New("it takes too long")
		}
	}
}

// nearest returns the nearest foe on this level, or 0. The caller has the
// mutex.
func (client *client) nearest() uint32 {
	found, shortest := uint32(0), math.Inf(1)
	for id := range client.foes {
		at := client.others[id]
		if away := math.Hypot(float64(at.at.X-client.at.X), float64(at.at.Y-client.at.Y)); at.level == client.level && (away < shortest || away == shortest && id < found) {
			found, shortest = id, away
		}
	}
	return found
}

// fight attacks somebody, and goes after them until one is dead or less than so
// many percent of the health are left.
func (client *client) fight(thing, least uint32) error {
	client.mu.Lock()
	if thing == 0 {
		thing = client.nearest()
	}
	name, deaths := client.names[thing], client.deaths
	client.mu.Unlock()
	if thing == 0 {
		return errors.New("nobody is here whom you could fight")
	}
	if err := client.aim(thing, true); err != nil {
		return err
	}
	fmt.Fprintf(client.output, "You attack %s.\n", name)
	ticker := time.NewTicker(stepTime)
	defer ticker.Stop()
	for deadline := time.Now().Add(longestFight); time.Now().Before(deadline); {
		client.mu.Lock()
		foe, isThere := client.others[thing]
		hasDied := client.deaths != deaths
		if vitals := client.vitals; !hasDied && isThere && vitals.GetHealth()*100 < vitals.GetMaxHealth()*least {
			client.mu.Unlock()
			fmt.Fprintf(client.output, "You give up. Health %d of %d.\n", vitals.GetHealth(), vitals.GetMaxHealth())
			return errors.Join(client.aim(0, false), client.stop(ticker))
		}
		if hasDied || !isThere {
			if !hasDied {
				fmt.Fprintf(client.output, "%s is gone. ", strings.ToUpper(name[:1])+name[1:])
				client.showSelf()
			}
			client.mu.Unlock()
			return client.stop(ticker)
		}
		x, y := foe.at.X-client.at.X, foe.at.Y-client.at.Y
		isNear := foe.level == client.level && math.Hypot(float64(x), float64(y)) <= closeTiles*walk.UnitsPerTile
		if way := client.findWay(foe.at.Tile()); !isNear && len(way) > 0 {
			x, y = way[0].X*walk.UnitsPerTile+walk.UnitsPerTile/2-client.at.X, way[0].Y*walk.UnitsPerTile+walk.UnitsPerTile/2-client.at.Y
		} else if !isNear && foe.level != client.level {
			x, y = 0, 0
		}
		client.mu.Unlock()
		if longest := max(x, -x, y, -y); isNear || longest == 0 {
			x, y = 0, 0
		} else {
			x, y = x*127/longest, y*127/longest
		}
		if err := client.sendStep(int32(x), int32(y)); err != nil {
			return err
		}
		<-ticker.C
		if _, _, err := client.fetchMissing(); err != nil {
			return err
		}
	}
	return errors.Join(errors.New("nobody wins"), client.stop(ticker))
}
