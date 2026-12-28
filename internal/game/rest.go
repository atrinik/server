package game

import "github.com/atrinik/server/internal/items"

const (
	// sitDownTicks is how long it takes to sit down.
	sitDownTicks = 3 * ticksPerSecond / 2
	// sitWaitTicks is how long the wish to sit down waits for the steps before it.
	sitWaitTicks = ticksPerSecond
	// restTimes is how much faster health and mana come back to whoever is
	// seated.
	restTimes = 3
)

// Sitting says since when somebody sits. It is empty for whoever stands.
type Sitting struct {
	// From is the tick in which it began to sit down, and Seated the one in
	// which it is down.
	From, Seated uint32
}

// NewSitting is how somebody sits now, or that they stand.
type NewSitting struct {
	ID uint32
	Sitting
}

// rest is what only the characters of players have for resting.
type rest struct {
	// after is the last step before the character sat down. Those up to it that
	// come later do nothing.
	after uint32
	// lastWalk is the last step that led anywhere.
	lastWalk uint32
	wish     *restWish
	// seesResting: the page can show who sits.
	seesResting bool
}

// restWish is the wish to sit down after a step.
type restWish struct{ after, until uint32 }

func (one *character) isSitting() bool { return one.sits != Sitting{} }

// standUp ends sitting, and the wish for it. It takes no time.
func (one *character) standUp() { one.sits, one.rest.wish = Sitting{}, nil }

// sit lets a character sit down or stand up.
func (game *Game) sit(one *character, request *Request) items.Refusal {
	if !request.Down {
		one.standUp()
		return items.None
	}
	one.hero.attacks = false
	one.interrupt()
	one.rest.wish = &restWish{after: request.LastStep, until: game.tick + sitWaitTicks}
	game.sitDown(one)
	return items.None
}

// sitDown does what the player wished, once the steps before it are made. If
// later ones led away already, that is over.
func (game *Game) sitDown(one *character) {
	wish := one.rest.wish
	if wish == nil || one.lastStep < wish.after && game.tick < wish.until {
		return
	}
	one.rest.wish = nil
	if one.rest.lastWalk > wish.after {
		return
	}
	one.rest.after = wish.after
	if !one.isSitting() {
		one.sits = Sitting{From: game.tick, Seated: game.tick + sitDownTicks}
	}
}

// walksOff notes a step that leads somewhere. It says whether the character
// makes it.
func (one *character) walksOff(number uint32) bool {
	one.rest.lastWalk = number
	if one.isSitting() && number <= one.rest.after {
		return false
	}
	one.sits = Sitting{} // A wish for after a later step stays.
	return true
}

// takeSeat lets a creature sit down at its place if the world says that it sits
// there. That takes so many ticks, or none if nobody was there to see it stand.
func (one *character) takeSeat(tick, ticks uint32) {
	if kind := one.creature.kind; kind.Sits && !one.isSitting() {
		tick = max(tick, 1) // 0 is nothing for browsers.
		one.facing, one.sits = kind.Faces, Sitting{From: tick, Seated: tick + ticks}
	}
}

// takesBlow makes a blow worse for whoever sits, or is sitting down, and lets
// them stand up. It returns the harm.
func (one *character) takesBlow(harm int64) int64 {
	if harm <= 0 {
		return harm
	}
	if one.isSitting() {
		harm += harm / 2
	}
	one.standUp()
	return harm
}

// recovery is how many times as much comes back in this second. Only a whole
// second on the ground counts, so that nobody gains from sitting down just for
// the moment.
func (one *character) recovery(tick uint32) int64 {
	if one.outside.isTired() {
		return 0
	}
	if one.isSitting() && tick >= one.sits.Seated+ticksPerSecond {
		return restTimes
	}
	return 1
}
