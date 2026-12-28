package game

import (
	"math"
	"slices"

	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

// flightSpeed is how many units everything that is shot flies in a tick: 16
// tiles a second.
const flightSpeed = 16 * walk.UnitsPerTile / ticksPerSecond

// bodyWidth is how far beside somebody a shot may pass and still hits, in units.
// It is more than the body, because the way is drawn from middle to middle.
const bodyWidth = walk.UnitsPerTile / 2

// drawTicks is how long it takes to draw a bow. It is shorter than the shortest
// time between two actions, so drawing begins only when the last one is told.
const drawTicks = 2 * ticksPerSecond / 5

// How long whoever shoots or casts stands still, from that tick on. Browsers count
// on the same numbers.
const (
	shotTicks = 3 * ticksPerSecond / 10
	castTicks = 6 * ticksPerSecond / 10
)

// ActKind is what somebody does. The numbers are those of the protocol.
type ActKind uint8

// The kinds.
const (
	strikes ActKind = iota + 1
	shoots
	casts
	draws
)

// Shot is something that flies in a straight line, as a player sees it.
type Shot struct {
	From, To Point
	Ticks    int
	items.Look
}

// wanted is a shot or spell that a player has asked for. Whom it goes to is
// settled when it is asked for.
type wanted struct {
	number uint32
	// spell is nil for a shot with what is worn then.
	spell *items.Spell
	// to is the one whom the player has named, if isNamed, or else the target of
	// then, or nil.
	to           *character
	isNamed      bool
	hasDirection bool
	direction    uint8
	// flies is when the arrow leaves the bow that is being drawn for it, or 0.
	flies uint32
}

// effort is what a shot or spell needs and does, at the moment.
type effort struct {
	items.Shooting
	mana int64 // in points
	act  ActKind
	to   *character // nil for a direction
}

// flight is something in the air. Where it ends is certain.
type flight struct {
	by       *character
	from, to walk.Position
	plane    string
	level    int32
	ticks    uint32
	lands    uint32
	// target is hit when it lands, or nil.
	target *character
	// body is how a shot hits. A spell always does, and hurts with damage and
	// attack.
	body    fight.Body
	isSpell bool
	damage  int64
	attack  fight.Percents
	skill   string
	look    items.Look
	// item lies there afterwards, if there is one.
	item *items.Item
}

func (flight *flight) shot() Shot {
	return Shot{From: Point{flight.level, int32(flight.from.X), int32(flight.from.Y)}, To: Point{flight.level, int32(flight.to.X), int32(flight.to.Y)},
		Ticks: int(flight.ticks), Look: flight.look}
}

// acts begins the time until somebody can act again.
func (one *character) acts(game *Game, act ActKind, delay uint32) {
	delay = one.numbed(delay)
	one.standUp()
	one.fighter.ready = game.tick + delay
	game.shows(one, act)
	if one.hero == nil {
		return
	}
	one.hero.busy = int(delay)
	if act == strikes {
		return
	}
	one.stopWalking(game.tick)
	still := uint32(shotTicks)
	if act == casts {
		still = castTicks
	}
	one.hero.stillUntil = max(one.hero.stillUntil, game.tick+still)
}

// interrupt refuses the shot or spell that waits.
func (one *character) interrupt() {
	if waiting := one.hero.waiting; waiting != nil {
		one.hero.waiting = nil
		if one.visit != nil {
			one.later = append(one.later, Answer{Request: waiting.number, Refusal: items.Interrupted})
		}
	}
}

// isDrawing says whether a player's character draws a bow.
func (one *character) isDrawing() bool { return one.hero.waiting != nil && one.hero.waiting.flies != 0 }

// standsStill says whether a player's character draws a bow, or has just shot or
// cast, so that it does not walk.
func (one *character) standsStill(tick uint32) bool {
	return tick < one.hero.stillUntil || one.isDrawing()
}

// stopWalking is called when a character begins to stand still. The steps that
// have come by then were made before the player could know, so they still count.
func (one *character) stopWalking(tick uint32) {
	if !one.standsStill(tick) {
		one.hero.lastFree = one.visit.newest()
	}
}

// draw begins to draw the bow for the shot that waits, so that the arrow can fly
// as soon as the last action is over. If it is drawn already, it only turns to
// where the arrow is to go now.
func (game *Game) draw(one, to *character) {
	waiting := one.hero.waiting
	if waiting.flies == 0 {
		if one.view.arrives || game.tick+drawTicks < one.fighter.ready {
			return
		}
		one.stopWalking(game.tick)
		waiting.flies = game.tick + drawTicks
		game.shows(one, draws)
		one.actTicks = drawTicks
	}
	one.looksAlong(one.way(waiting, to))
}

// wish shoots or casts what a request asks for, or lets it wait for its turn.
func (game *Game) wish(one *character, request *Request) (isWaiting bool, refusal items.Refusal) {
	want := wanted{number: request.Number, to: one.hero.target, hasDirection: request.HasDirection, direction: request.Direction}
	if request.Act == Cast {
		spells := one.own.spells
		if request.Spell == 0 || int64(request.Spell) > int64(len(spells)) || !one.knows(spells[request.Spell-1]) {
			return false, items.Gone
		}
		if want.spell = game.options.World.Items().Spell(spells[request.Spell-1]); want.spell == nil {
			return false, items.Gone
		}
	}
	if request.Thing != 0 {
		if want.to, refusal = one.inSightAs(request.Thing); refusal != items.None {
			return false, refusal
		}
		want.isNamed = true
	}
	effort, refusal := game.weighUp(one, &want)
	if refusal != items.None {
		return false, refusal
	}
	one.standUp()
	needsBow := want.spell == nil && one.carried.HasBow()
	if needsBow && one.isDrawing() {
		want.flies = one.hero.waiting.flies // The bow is drawn already. Only where it shoots is new.
	}
	one.interrupt()
	if needsBow || game.tick < one.fighter.ready || one.view.arrives { // The page does not know yet where it is.
		one.hero.waiting = &want
		if needsBow {
			game.draw(one, effort.to)
		}
		return true, items.None
	}
	game.loose(one, &want, &effort)
	return false, items.None
}

// takeTurn does what has waited, if the last action is over and the bow is drawn.
func (game *Game) takeTurn(one *character) {
	waiting := one.hero.waiting
	if waiting == nil || one.view.arrives {
		return
	}
	needsBow := waiting.spell == nil && one.carried.HasBow()
	starts, isPutAway := needsBow && waiting.flies == 0, !needsBow && waiting.flies != 0
	switch {
	case isPutAway:
	case starts && game.tick+drawTicks < one.fighter.ready, !starts && game.tick < max(one.fighter.ready, waiting.flies):
		return
	}
	effort, refusal := game.weighUp(one, waiting)
	switch {
	case refusal != items.None:
	case isPutAway:
		refusal = items.Interrupted // Something else is ready to shoot now, and nobody has asked for that.
	case starts:
		game.draw(one, effort.to)
		return
	}
	if refusal == items.None {
		game.loose(one, waiting, &effort)
	}
	one.hero.waiting = nil
	one.later = append(one.later, Answer{Request: waiting.number, Refusal: refusal})
}

// weighUp says what a shot or spell would need and do now, or why it cannot be.
func (game *Game) weighUp(one *character, want *wanted) (effort, items.Refusal) {
	made := effort{act: shoots}
	if spell := want.spell; spell != nil {
		if !spell.CanBeCast {
			return made, items.NotPossible
		}
		level := game.levelOf(one.hero, skillWizardry)
		made.act, made.mana = casts, spell.Mana(level)
		made.Shooting = items.Shooting{Spell: spell, Level: level, Tiles: spell.Tiles(level), Skill: skillWizardry, Delay: spell.Delay}
		if int64(points(one.hero.mana)) < made.mana {
			return made, items.TooLittleMana
		}
	} else {
		var refusal items.Refusal
		if made.Shooting, refusal = one.carried.Shooting(); refusal != items.None {
			return made, refusal
		}
	}
	var refusal items.Refusal
	made.to, refusal = game.goal(one, &made.Shooting, want)
	return made, refusal
}

// goal says whom a shot or spell goes to. Nobody means that it has a direction.
func (game *Game) goal(one *character, shooting *items.Shooting, want *wanted) (*character, items.Refusal) {
	to := want.to
	if spell := shooting.Spell; spell != nil && spell.Aim == items.AimPlayer {
		switch {
		case to != nil && to.hero != nil:
		case want.isNamed:
			return nil, items.WrongTarget
		default:
			return one, items.None
		}
		switch {
		case to == one:
		case !one.isThere(to):
			return nil, items.Gone
		case to.level != one.level || !isWithin(one.at, to.at, float64(shooting.Tiles)):
			return nil, items.OutOfReach
		}
		return to, items.None
	}
	if one.inWall {
		return nil, items.NotPossible // It would show where the passage is.
	}
	switch {
	case want.hasDirection:
		return nil, items.None
	case to == nil:
		return nil, items.NoTarget
	case !to.isPrey():
		return nil, items.WrongTarget
	case !one.isThere(to):
		return nil, items.Gone
	}
	return to, items.None
}

// isThere says whether somebody is still in the world and in sight.
func (one *character) isThere(two *character) bool {
	return !two.hasLeft && !two.broken && one.view.finds(two) != 0
}

// loose shoots or casts. All that it needs is there.
func (game *Game) loose(one *character, want *wanted, effort *effort) {
	one.hero.mana = max(one.hero.mana-effort.mana*fight.Whole, 0)
	// What returns stays with its owner, and only its picture flies. So nothing
	// can happen to it on the way.
	returns := effort.Returns
	if !returns || effort.Item.Breaks(game.random()) {
		one.carried = one.carried.Shoot(&game.piles.keys, &effort.Shooting)
	}
	if returns {
		effort.Item = nil
	}
	one.acts(game, effort.act, inTicks(effort.Delay))
	if spell := effort.Spell; spell != nil && spell.Aim == items.AimPlayer {
		game.help(spell, effort.Level, one, effort.to)
		return
	}
	x, y := one.way(want, effort.to)
	game.shoot(one, &effort.Shooting, x, y)
}

// way is the direction, of length 1, in which something flies to somebody, or
// where the request says if that is nobody.
func (one *character) way(want *wanted, to *character) (x, y float64) {
	if to != nil {
		return one.towards(to.at)
	}
	turn := float64(want.direction) / 256 * 2 * math.Pi
	return math.Sin(turn), -math.Cos(turn)
}

// looksAlong turns somebody to where something is to fly.
func (one *character) looksAlong(x, y float64) {
	one.turnTo(walk.Position{X: one.at.X + int64(x*walk.UnitsPerTile), Y: one.at.Y + int64(y*walk.UnitsPerTile)})
}

// towards is the direction to a place, of length 1. Whoever stands there already
// gets the one in which they look.
func (one *character) towards(at walk.Position) (x, y float64) {
	x, y = float64(at.X-one.at.X), float64(at.Y-one.at.Y)
	if length := math.Hypot(x, y); length > 0 {
		return x / length, y / length
	}
	turn := float64(one.facing) / 256 * 2 * math.Pi
	return math.Sin(turn), -math.Cos(turn)
}

// shoot lets something fly.
func (game *Game) shoot(one *character, shooting *items.Shooting, x, y float64) {
	flight := &flight{by: one, from: one.at, plane: one.plane, level: one.level, skill: shooting.Skill, look: shooting.Look, item: shooting.Item}
	hero := one.hero
	if spell := shooting.Spell; spell != nil {
		flight.isSpell, flight.look, flight.attack, flight.damage = true, spell.Look, spell.Attack, spell.Damage(shooting.Level)
		if hero.weak > 0 {
			flight.damage = flight.damage * 4 / 5
		}
	} else {
		flight.body, _ = hero.base.Body(&hero.gear, shooting.Weapon, fight.Skills{Level: one.fighter.level, Weapon: game.levelOf(hero, shooting.Skill), Wizardry: 1}, hero.weak > 0)
	}
	flight.target, flight.to = game.wayOf(one, x, y, float64(shooting.Tiles*walk.UnitsPerTile))
	length := math.Sqrt(float64(squared(flight.from, flight.to)))
	flight.ticks = max(uint32(math.Ceil(length/flightSpeed)), 1)
	flight.lands = game.tick + flight.ticks
	one.looksAlong(x, y)
	if flight.target != nil {
		hero.isFighting(game.tick)
	}
	one.flight = flight
	game.flights = append(game.flights, flight)
}

// wayOf finds the first enemy on a way that has a length of so many units, and
// where the way ends. What one can see through does not stop a shot.
func (game *Game) wayOf(one *character, x, y, length float64) (*character, walk.Position) {
	grid := game.gridOf(one.plane)
	at := func(length float64) walk.Position {
		return walk.Position{X: one.at.X + int64(math.Round(x*length)), Y: one.at.Y + int64(math.Round(y*length)), Z: one.at.Z}
	}
	var first *character
	nearest := length
	for _, den := range game.awake {
		two := den.who
		if two == nil || !two.isPrey() || two.hasLeft || two.level != one.level || two.plane != one.plane || two.inRoom != one.inRoom || two.creature.mood == returning {
			continue
		}
		awayX, awayY := float64(two.at.X-one.at.X), float64(two.at.Y-one.at.Y)
		ahead, beside := awayX*x+awayY*y, awayX*y-awayY*x
		isTouching := awayX*awayX+awayY*awayY <= bodyWidth*bodyWidth
		if (ahead > 0 || isTouching) && ahead <= nearest && math.Abs(beside) <= bodyWidth && game.isInSight(one, two.level, two.at) && grid.isFree(one.level, one.at, two.level, two.at) {
			first, nearest = two, ahead
		}
	}
	if first != nil {
		return first, first.at
	}
	isOpen := func(length float64) bool {
		end := at(length)
		tile := end.Tile()
		return !grid.Opaque(one.level, tile.X, tile.Y) && game.options.World.IsKnown(one.plane, one.level, tile.X, tile.Y, one.found) &&
			grid.isFree(one.level, one.at, one.level, end)
	}
	if isOpen(length) {
		return nil, at(length)
	}
	return nil, at(farthest(length, isOpen))
}

// farthest halves a way until it is certain, to within a hundredth or so, how
// much of it is open.
func farthest(length float64, isOpen func(float64) bool) float64 {
	open := 0.0
	for range 8 {
		length /= 2
		if isOpen(open + length) {
			open += length
		}
	}
	return open
}

// landShots does what everything does that arrives now.
func (game *Game) landShots() {
	left := game.flights[:0]
	for _, flight := range game.flights {
		if game.tick < flight.lands {
			left = append(left, flight)
			continue
		}
		game.contain(flight.by, func(*character) { game.land(flight) })
	}
	clear(game.flights[len(left):])
	game.flights = left
}

func (game *Game) land(flight *flight) {
	// The item is somewhere before anything else happens.
	if flight.item != nil {
		game.fall(flight)
	}
	one, target := flight.by, flight.target
	if target == nil || target.hasLeft || target.broken || target.creature.mood == returning || target.plane != flight.plane {
		return
	}
	random := target.creature.den.random
	var blow fight.Blow
	if flight.isSpell {
		blow = fight.Hurt(flight.damage, &flight.attack, game.bodyOf(target), random)
	} else {
		blow = fight.Strike(&flight.body, game.bodyOf(target), random)
	}
	one.hero.isFighting(game.tick)
	game.strike(one, target, blow, flight.skill)
}

// fall decides what becomes of what has flown.
func (game *Game) fall(flight *flight) {
	item := flight.item
	if item.Vanishes() || item.Breaks(game.random()) {
		return
	}
	// Where nothing can lie, it lies as near as possible on its way.
	level := game.options.World.Level(flight.plane, flight.level)
	const parts = 2 * items.MostTiles
	for part := int64(parts); part >= 0; part-- {
		at := world.Position{Plane: flight.plane, Level: flight.level,
			X: int32(flight.from.X + (flight.to.X-flight.from.X)*part/parts), Y: int32(flight.from.Y + (flight.to.Y-flight.from.Y)*part/parts)}
		if cell := level.Cell(at.Tile()); cell.Ground && !cell.Solid && !cell.Opaque && !game.isFull(at) {
			game.lay(game.heapAt(at), item, 1)
			return
		}
	}
}

// help heals somebody, or ends their poison.
func (game *Game) help(spell *items.Spell, level int64, by, one *character) {
	fighter := one.fighter
	if amount := spell.Heals(level, game.random()); amount > 0 {
		healed := min(amount, fighter.MaxHealth-fighter.health)
		fighter.health += healed
		if one.visit != nil && one.seesFights {
			one.hero.hits = append(one.hero.hits, hit{by: by, on: one, result: Healed, amount: healed})
		}
		if by != one && by.hero != nil && by.visit != nil && by.seesFights {
			// Not how much was missing: nobody knows that of others.
			by.hero.hits = append(by.hero.hits, hit{by: by, on: one, result: Healed, amount: amount})
		}
	}
	if spell.CuresPoison && fighter.poison.left > 0 {
		fighter.poison = poison{}
		one.changeState()
	}
}

// release lets a scroll or potion cast its spell. One that helps does so at
// once, as food does. One that flies goes to the target and is an action.
func (game *Game) release(one *character, key uint64, held items.HeldSpell) items.Refusal {
	shooting := items.Shooting{Spell: held.Spell, Level: held.CasterLevel, Tiles: held.Tiles(held.CasterLevel), Skill: items.MagicDevices, Delay: held.Delay}
	isHelp := held.Aim == items.AimPlayer
	var to *character
	if !isHelp {
		if !one.seesFights || game.tick < one.fighter.ready || one.isDrawing() {
			return items.NotPossible
		}
		var refusal items.Refusal
		if to, refusal = game.goal(one, &shooting, &wanted{to: one.hero.target}); refusal != items.None {
			return refusal
		}
	}
	after, _, refusal := one.carried.Remove(key, 1)
	if refusal != items.None {
		return refusal
	}
	one.carried = after
	if isHelp {
		game.help(held.Spell, held.CasterLevel, one, one)
		return items.None
	}
	one.acts(game, casts, inTicks(shooting.Delay))
	x, y := one.towards(to.at)
	game.shoot(one, &shooting, x, y)
	return items.None
}

// shotFor is the part of a flight that a player sees who sees whoever has shot.
func (game *Game) shotFor(one *character, flight *flight) (Shot, bool) {
	shot := flight.shot()
	grid := game.gridOf(one.plane)
	x, y := flight.to.X-flight.from.X, flight.to.Y-flight.from.Y
	at := func(part float64) walk.Position {
		return walk.Position{X: flight.from.X + int64(float64(x)*part), Y: flight.from.Y + int64(float64(y)*part), Z: flight.from.Z}
	}
	isSeen := func(part float64) bool {
		end := at(part)
		tile := end.Tile()
		return game.isInSight(one, flight.level, end) && game.options.World.IsKnown(flight.plane, flight.level, tile.X, tile.Y, one.found) &&
			grid.isFree(one.level, one.at, flight.level, end)
	}
	if one.plane != flight.plane || !isSeen(0) {
		return Shot{}, false
	}
	if isSeen(1) {
		return shot, true
	}
	part := farthest(1, isSeen)
	end := at(part)
	shot.To.X, shot.To.Y = int32(end.X), int32(end.Y)
	shot.Ticks = max(int(float64(flight.ticks)*part), 1)
	return shot, part > 0
}

// knows says whether a character has learned a spell.
func (one *character) knows(spell string) bool { return one.state.Spells.Knows(spell) }

// spellFor is a spell as a player is told of it.
func (game *Game) spellFor(one *character, spell *items.Spell) SpellState {
	level := game.levelOf(one.hero, skillWizardry)
	return SpellState{one.own.spell(spell.ID), spell, spell.Mana(level), spell.Tiles(level)}
}

// tellSpells tells of spells that are new, or cost something else now.
func (game *Game) tellSpells(one *character, own *OwnState) {
	if one.state.Spells == nil {
		return
	}
	told := &one.own
	for index := range one.state.Spells.List {
		spell := game.options.World.Items().Spell(one.state.Spells.List[index].Name)
		if spell == nil {
			continue // It is kept, and the world may know it again.
		}
		state := game.spellFor(one, spell)
		place := slices.IndexFunc(told.known, func(before SpellState) bool { return before.Number == state.Number })
		if place < 0 {
			told.known = append(told.known, state)
		} else if told.known[place] == state {
			continue
		} else {
			told.known[place] = state
		}
		own.Spells = append(own.Spells, state)
	}
}
