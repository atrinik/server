package game

import (
	"cmp"
	"math/bits"
	"math/rand/v2"
	"slices"
	"time"

	saved "github.com/atrinik/server/internal/character"
	"github.com/atrinik/server/internal/fight"
	"github.com/atrinik/server/internal/items"
	"github.com/atrinik/server/internal/session"
	"github.com/atrinik/server/internal/story"
	"github.com/atrinik/server/internal/world"
	"github.com/seraphinastudios/tilewright-world/go/walk"
)

const (
	// poisonSeconds is how long poison takes to do its harm. More of it begins
	// this time anew.
	poisonSeconds = 10
	// weakTicks is how long somebody is weak after dying, while playing.
	weakTicks = 5 * 60 * ticksPerSecond

	// Whoever was in a fight so shortly ago has to wait before leaving.
	dangerTicks = 10 * ticksPerSecond
	leaveTicks  = 30 * ticksPerSecond

	// noWayTicks is after how long a creature gives up that was hurt and finds
	// no way.
	noWayTicks = 5 * ticksPerSecond

	// For keepTicks only those may open a corpse who had a share in the fight,
	// and after corpseTicks it is gone.
	keepTicks   = 60 * ticksPerSecond
	corpseTicks = 5 * 60 * ticksPerSecond
)

// The names under which effects are saved.
const (
	effectWeakness = "weakness"
	effectPoison   = "poisoning"
)

const skillWizardry = "skill_wizardry_spells"

// fighter is what those have who can be hurt: the characters of players, and
// creatures that are their enemies.
type fighter struct {
	fight.Body
	level  int64
	health int64 // in thousandths, as everything
	// ready is the first tick in which the next action is possible.
	ready  uint32
	poison poison
}

// poison does harm once a second.
type poison struct {
	each int64
	left int // seconds
	// by is who gets the experience, with a skill.
	by    *character
	skill string
}

// share is the harm that somebody has done to a creature with one skill.
type share struct {
	who   *character
	skill string
	harm  int64
}

// hero is what only the characters of players have for fights.
type hero struct {
	base   fight.Player
	skills []saved.Skill // as they are saved, those that the world does not know included
	// total is the experience that counts for the character.
	total int64
	mana  int64

	// gear is what geared does in a fight, and weapon what is in the hand.
	gear   fight.Gear
	geared *items.Carried
	weapon *fight.Weapon
	has    fight.Attributes

	target  *character
	attacks bool
	// waiting is the shot for which the bow is drawn.
	waiting *wanted
	// stillUntil is the tick in which the character can walk again after a shot
	// or spell, if no bow is drawn then. Steps up to lastFree count all the same.
	stillUntil, lastFree uint32
	// isAimless: the player has to be told that there is no target, even if it
	// was so before.
	isAimless bool

	weak int // ticks left
	// fought is the last tick in which somebody struck at the character, or it
	// struck.
	fought    uint32
	hasFought bool
	// hurts are what will do harm in the next tick.
	hurts []hurt
	// died is there until the player is told.
	died *death

	// version goes up when anything but health and mana is different.
	version uint64
	// What has been saved last.
	savedVersion uint64

	// hits and busy are for the next update.
	hits []hit
	busy int

	// quick has what is in the quick slots, for what was carried as slotted.
	quick        [saved.QuickSlots + 1]quickSlot
	slotted      *items.Carried
	quickVersion uint64
}

type hurt struct {
	damage int64
	attack fight.Percents
}

type death struct{ by *character }

type hitResult uint8

// The results, as in the protocol.
const (
	Hurt hitResult = iota + 1
	Missed
	Healed
)

// hit is what the player's character did or got.
type hit struct {
	by, on *character
	result hitResult
	amount int64
	kind   fight.Kind
}

func (game *Game) random() *rand.Rand { return game.piles.random }

// isPrey says whether players may attack somebody.
func (one *character) isPrey() bool { return one.creature != nil && one.fighter != nil }

// percent is the health in steps of 5, rounded up, or 0 for whom nobody can
// hurt.
func (one *character) percent() uint8 {
	if one.fighter == nil {
		return 0
	}
	return uint8(min(max((one.fighter.health*20+one.fighter.MaxHealth-1)/one.fighter.MaxHealth, 1), 20) * 5)
}

// shows notes what others see the character do in this tick.
func (game *Game) shows(one *character, act ActKind) {
	one.struck, one.act, one.actTicks, game.struckAt = game.tick, act, 0, game.tick
}

func inTicks(delay time.Duration) uint32 {
	return max(uint32((delay+TickTime-1)/TickTime), 1)
}

// arm makes a creature ready to fight, if it is one that can.
func (game *Game) arm(one *character) {
	creature := one.creature
	kind := creature.kind
	if kind.Fighter == nil {
		return
	}
	random := creature.den.random
	level := int64(kind.Level)
	if kind.MostLevel > kind.Level {
		level += random.Int64N(int64(kind.MostLevel-kind.Level) + 1)
	}
	one.fighter = &fighter{Body: kind.Fighter.Body(level), level: level}
	one.fighter.health = one.fighter.MaxHealth
	for index := range kind.Fighter.Carries {
		if carries := &kind.Fighter.Carries[index]; carries.OneIn <= 1 || random.Int64N(carries.OneIn) == 0 {
			creature.loot = append(creature.loot, items.Found{Item: carries.Item, Count: carries.Count})
		}
	}
	for index := range kind.Fighter.Finds {
		if find := &kind.Fighter.Finds[index]; find.OneIn <= 1 || random.Int64N(find.OneIn) == 0 {
			creature.finds = append(creature.finds, &find.Find)
		}
	}
	if kind.Fighter.Loot != "" {
		creature.loot = append(creature.loot, game.options.World.Items().Roll(kind.Fighter.Loot, level, random)...)
	}
}

// recover makes a creature as it was before a fight.
func (one *character) recover() {
	creature := one.creature
	creature.shares, creature.noWay = nil, 0
	if one.fighter != nil {
		one.fighter.health, one.fighter.poison = one.fighter.MaxHealth, poison{}
	}
}

func (one *character) giveUp() {
	one.calmDown()
	one.recover()
	one.creature.mood = returning
}

// fights lets everybody strike who can, players first. It happens before
// anybody is counted for the tick, because the dead are elsewhere afterwards.
func (game *Game) fights() {
	isSecond := game.tick%ticksPerSecond == 0
	for _, one := range game.characters {
		one.flight = nil
		game.contain(one, game.noteTile) // They have walked since it was noted.
	}
	game.landShots()
	for _, one := range game.characters {
		game.contain(one, game.takeHurts)
		if isSecond {
			game.contain(one, game.passSecond)
		}
		game.contain(one, game.takeTurn)
		game.contain(one, game.strikeTarget)
	}
	for _, den := range game.awake {
		if den.who == nil || den.who.fighter == nil {
			continue
		}
		if isSecond {
			game.contain(den.who, game.passSecond)
		}
		// Poison may have ended it.
		if den.who != nil {
			game.contain(den.who, game.strikePlayer)
		}
	}
	game.tidyCorpses()
}

// canStrike says whether one can reach two, with nothing between them.
func (game *Game) canStrike(one, two *character) bool {
	return !two.hasLeft && !two.broken && one.plane == two.plane && one.level == two.level && !one.inWall && !two.inWall && one.inRoom == two.inRoom &&
		isWithin(one.at, two.at, reachTiles) && game.gridOf(one.plane).isFree(one.level, one.at, two.level, two.at)
}

// strikeTarget lets a character strike, if its player wants that and it can.
// Without a connection it does not.
func (game *Game) strikeTarget(one *character) {
	hero := one.hero
	target := hero.target
	if one.visit == nil || !one.seesFights || !hero.attacks || target == nil || !target.isPrey() || target.creature.mood == returning ||
		game.tick < one.fighter.ready || one.isDrawing() || !game.canStrike(one, target) {
		return
	}
	blow := fight.Strike(&one.fighter.Body, game.bodyOf(target), target.creature.den.random)
	delay := inTicks(one.fighter.Delay)
	one.acts(game, strikes, delay)
	hero.isFighting(game.tick)
	if one.idle >= stoppedTicks {
		one.turnTo(target.at)
	}
	skill := hero.weapon.Skill
	game.strike(one, target, blow, skill)
}

// strikePlayer lets a creature strike whom it is after.
func (game *Game) strikePlayer(one *character) {
	creature := one.creature
	target := creature.target
	if creature.mood != hunting || target == nil || !game.canBeStruck(target) || one.fighter.Damage <= 0 || game.tick < one.fighter.ready || !game.canStrike(one, target) {
		return
	}
	one.acts(game, strikes, inTicks(one.fighter.Delay))
	one.turnTo(target.at)
	game.strike(one, target, fight.Strike(&one.fighter.Body, game.bodyOf(target), creature.den.random), "")
}

// canBeStruck says whether creatures strike a player: not if the page shows no
// fights. But whoever changes to such a page in a fight does not get out of it.
func (game *Game) canBeStruck(one *character) bool { return one.seesFights || game.isInFight(one) }

func (game *Game) isInFight(one *character) bool {
	return one.hero.hasFought && game.tick-one.hero.fought < dangerTicks
}

func (hero *hero) isFighting(tick uint32) { hero.fought, hero.hasFought = tick, true }

// strike does what came of a strike.
func (game *Game) strike(one, target *character, blow fight.Blow, skill string) {
	result := Hurt
	if !blow.IsHit {
		result = Missed
	}
	isDead := game.harm(target, one, target.takesBlow(blow.Harm), skill, hit{by: one, on: target, result: result, kind: blow.Kind})
	one.fighter.health = min(one.fighter.health+blow.Stolen, one.fighter.MaxHealth)
	if isDead {
		return
	}
	if blow.Poison > 0 {
		target.fighter.poison.add(blow.Poison, one, skill)
		target.changeState()
	}
	if target.hero == nil {
		if !one.hasLeft && one.plane == target.plane { // What flew can come late.
			target.provoke(game, one)
		}
	} else {
		if target.seesFights {
			target.hero.isFighting(game.tick)
		}
		// Being hit starts no fight. Only who wants to strike anyway gets a target.
		if target.hero.attacks && target.hero.target == nil && target.view.finds(one) != 0 {
			target.hero.target = one
		}
	}
}

func (poison *poison) add(harm int64, by *character, skill string) {
	harm += poison.each * int64(poison.left)
	poison.each, poison.left = max(harm/poisonSeconds, 1), poisonSeconds
	poison.by, poison.skill = by, skill
}

// changeState says that something about a player's character has changed.
func (one *character) changeState() {
	if one.hero != nil {
		one.hero.version++
	}
}

// provoke makes a creature go for whoever attacks it, unless it is after
// somebody whom it sees and can strike.
func (one *character) provoke(game *Game, by *character) {
	creature := one.creature
	if creature.mood == returning || creature.mood == hunting && game.canBeStruck(creature.target) && game.sees(one, creature.target) {
		return
	}
	one.calmDown()
	creature.mood, creature.target = hunting, by
	creature.last, creature.seenAt = by.at, game.tick
}

// harm takes health away, tells those who take part, and lets whoever has none
// left die. It says whether that happened.
func (game *Game) harm(target, by *character, amount int64, skill string, told hit) (isDead bool) {
	taken := min(amount, target.fighter.health)
	told.amount = amount
	for _, one := range [...]*character{by, target} {
		if one != nil && one.hero != nil && one.visit != nil && one.seesFights {
			one.hero.hits = append(one.hero.hits, told)
		}
	}
	if taken <= 0 {
		return false
	}
	target.fighter.health -= taken
	if target.creature != nil && by != nil && by.hero != nil {
		target.creature.addShare(by, skill, taken)
	}
	switch {
	case target.fighter.health > 0:
		return false
	case target.creature != nil:
		game.slay(target)
	default:
		game.die(target, by)
	}
	return true
}

func (creature *creature) addShare(who *character, skill string, harm int64) {
	index := slices.IndexFunc(creature.shares, func(one share) bool { return one.who == who && one.skill == skill })
	if index < 0 {
		index = len(creature.shares)
		creature.shares = append(creature.shares, share{who: who, skill: skill})
	}
	creature.shares[index].harm += harm
}

// passSecond is what happens to somebody once a second.
func (game *Game) passSecond(one *character) {
	if one.hero != nil {
		game.feel(one)
	}
	fighter, times := one.fighter, one.recovery(game.tick)
	if one.hero != nil {
		hero := one.hero
		hero.mana = min(hero.mana+fighter.Recovering*times, fighter.MaxMana)
	}
	fighter.health = min(fighter.health+fighter.Healing*times, fighter.MaxHealth)
	if fighter.poison.left > 0 {
		acting := fighter.poison
		if fighter.poison.left--; fighter.poison.left == 0 {
			fighter.poison = poison{}
			one.changeState()
		}
		game.harm(one, acting.by, acting.each, acting.skill, hit{by: acting.by, on: one, result: Hurt, kind: fight.Poison})
	}
}

// takeHurts does the harm of traps, and of what one should not have eaten. It
// also counts down the weakness, which only passes while somebody plays.
func (game *Game) takeHurts(one *character) {
	hero := one.hero
	if hero.weak > 0 && one.visit != nil {
		if hero.weak--; hero.weak == 0 {
			game.embody(one)
		}
	}
	hurts := hero.hurts
	hero.hurts = nil
	for index := range hurts {
		blow := fight.Hurt(hurts[index].damage, &hurts[index].attack, game.bodyOf(one), game.random())
		if blow.Poison > 0 {
			one.fighter.poison.add(blow.Poison, nil, "")
			one.changeState()
		}
		if game.harm(one, nil, one.takesBlow(blow.Harm), "", hit{on: one, result: Hurt, kind: blow.Kind}) {
			return
		}
	}
}

// slay ends a creature. It is gone before anything is made of it, so that a
// mistake cannot make it twice.
func (game *Game) slay(one *character) {
	creature, fighter := one.creature, one.fighter
	den, shares, loot := creature.den, creature.shares, creature.loot
	one.hasLeft = true
	finds := creature.finds
	creature.loot, creature.finds, creature.shares, creature.target = nil, nil, nil, nil
	den.who = nil
	den.wait(game.tick + max(uint32(den.spawn.Every/TickTime), 1))

	var owners []session.Character
	var all int64
	for _, share := range shares {
		all += share.harm
		if !slices.Contains(owners, share.who.id) {
			owners = append(owners, share.who.id)
		}
	}
	game.layCorpse(one, owners, loot, finds)
	for index := range shares {
		who := shares[index].who
		if !who.hasLeft && !who.broken && !slices.ContainsFunc(shares[:index], func(before share) bool { return before.who == who }) {
			game.countKill(who, finds)
		}
	}
	levels := game.options.World.Levels()
	// The level is the one from before, whatever was learnt in this fight.
	before := make([]int64, len(shares))
	for index := range shares {
		before[index] = shares[index].who.fighter.level
	}
	for index, share := range shares {
		if share.who.hasLeft || share.who.broken {
			continue
		}
		reward := levels.Reward(creature.kind.Fighter.Experience, fighter.level, before[index])
		high, low := bits.Mul64(uint64(reward), uint64(share.harm))
		part, _ := bits.Div64(high, low, uint64(all)) // No share is more than all.
		game.learn(share.who, share.skill, int64(part))
	}
	if len(owners) > 0 && game.options.Fought != nil {
		game.options.Fought(fighter.level, true)
	}
}

// layCorpse leaves what a creature had. Where it leaves no corpse, that lies on
// the ground.
func (game *Game) layCorpse(one *character, owners []session.Character, loot []items.Found, finds []*story.Find) {
	at, look := one.position(), one.creature.kind.Fighter.Corpse
	if look == 0 {
		for _, found := range loot {
			if found.Trap == "" && !game.isFull(at) {
				game.lay(game.heapAt(at), found.Item, found.Count)
			}
		}
		return
	}
	corpse := game.newPile(at)
	corpse.at = walk.Position{X: one.at.X, Y: one.at.Y}
	corpse.chest = &world.Chest{At: at, Facing: one.facing, Look: look, IsCorpse: true}
	corpse.isFilled, corpse.owners, corpse.opensAt, corpse.vanishesAt = true, owners, game.tick+keepTicks, game.tick+corpseTicks
	for _, found := range loot {
		if found.Trap != "" {
			corpse.trap, corpse.trapLevel = found.Trap, one.fighter.level
		} else if len(corpse.stacks) < mostInChest {
			game.layAs(corpse, found.Item, found.Count, false)
		}
	}
	corpse.finders = owners
	for _, find := range finds {
		if !find.IsKill {
			game.addFind(corpse, find)
		}
	}
	game.piles.corpses = append(game.piles.corpses, corpse)
	game.show(corpse)
}

// tidyCorpses opens corpses for everybody, and lets them vanish. All of them
// have the same time, so the oldest are first.
func (game *Game) tidyCorpses() {
	all := &game.piles
	for ; all.opened < len(all.corpses) && all.corpses[all.opened].opensAt <= game.tick; all.opened++ {
		all.corpses[all.opened].owners = nil
		game.show(all.corpses[all.opened])
	}
	for len(all.corpses) > 0 && all.corpses[0].vanishesAt <= game.tick {
		game.removeCorpse(0)
	}
}

func (game *Game) removeCorpse(index int) {
	all := &game.piles
	corpse := all.corpses[index]
	all.corpses = slices.Delete(all.corpses, index, index+1)
	if index < all.opened {
		all.opened--
	}
	corpse.isRemoved, corpse.stacks = true, nil
	game.forget(corpse)
	game.show(corpse)
}

// clearLooted lets the corpse of a creature vanish once somebody has taken the
// last of it. One from which nothing was taken stays for its time, so that nobody
// sees a creature vanish as it dies.
func (game *Game) clearLooted(pile *pile) {
	if pile.vanishesAt == 0 || pile.isRemoved || !pile.isTouched || len(pile.stacks) > 0 || pile.trap != "" || game.awaitsFinder(pile) {
		return
	}
	if index := slices.Index(game.piles.corpses, pile); index >= 0 {
		game.removeCorpse(index)
	}
}

// awaitsFinder says whether somebody may still find something in a corpse. It
// waits for those who are away, because they can come back.
func (game *Game) awaitsFinder(pile *pile) bool {
	return len(pile.finds) > 0 && slices.ContainsFunc(pile.finders, func(id session.Character) bool {
		one := game.find(id)
		return one == nil || len(game.findsFor(one, pile)) > 0
	})
}

// mayOpen says whether a pile is not kept for others.
func (pile *pile) mayOpen(one *character) bool {
	return pile.vanishesAt == 0 || pile.owners == nil || slices.Contains(pile.owners, one.id)
}

// learn adds experience to a skill, and so to the character.
func (game *Game) learn(one *character, skill string, experience int64) {
	hero := one.hero
	if experience <= 0 {
		return
	}
	skills := slices.Clone(hero.skills) // What is saved is shared.
	index := slices.IndexFunc(skills, func(known saved.Skill) bool { return known.Name == skill })
	if index < 0 {
		index = len(skills)
		skills = append(skills, saved.Skill{Name: skill})
	}
	skills[index].Experience = min(skills[index].Experience+experience, mostExperience)
	hero.skills = skills
	level := one.fighter.level
	game.embody(one)
	if one.fighter.level != level {
		one.mustSave, game.mustSave = true, true
	}
}

// mostExperience is far more than the last level needs.
const mostExperience = 1 << 50

// levelOf is the level of a skill.
func (game *Game) levelOf(hero *hero, skill string) int64 {
	index := slices.IndexFunc(hero.skills, func(known saved.Skill) bool { return known.Name == skill })
	if index < 0 {
		return 1
	}
	return game.options.World.Levels().Of(hero.skills[index].Experience)
}

// embody works out how a character fights, after anything has changed that
// counts for it.
func (game *Game) embody(one *character) {
	hero, fighter := one.hero, one.fighter
	if hero.geared != one.carried {
		hero.gear, hero.geared = one.carried.Gear(), one.carried
	}
	if hero.weapon = hero.gear.Weapon; hero.weapon == nil {
		hero.weapon = game.options.World.Unarmed()
	}
	hero.total = 0
	for _, skill := range game.options.World.Skills() {
		if index := slices.IndexFunc(hero.skills, func(known saved.Skill) bool { return known.Name == skill.ID }); index >= 0 {
			hero.total += hero.skills[index].Experience / 100 * skill.Percent
			hero.total += hero.skills[index].Experience % 100 * skill.Percent / 100
		}
	}
	fighter.level = game.options.World.Levels().Of(hero.total)
	fighter.Body, hero.has = hero.base.Body(&hero.gear, hero.weapon,
		fight.Skills{Level: fighter.level, Weapon: game.levelOf(hero, hero.weapon.Skill), Wizardry: game.levelOf(hero, skillWizardry)}, hero.weak > 0)
	fighter.health, hero.mana = min(fighter.health, fighter.MaxHealth), min(hero.mana, fighter.MaxMana)
	hero.version++
}

// die lets the character of a player wake up at its safe place.
func (game *Game) die(one, by *character) {
	hero := one.hero
	hero.weak, hero.hurts = weakTicks, nil
	if one.visit == nil || one.seesFights {
		hero.died = &death{by: by}
	}
	hero.target, hero.attacks, hero.isAimless = nil, false, true
	one.interrupt()
	hero.stillUntil = 0
	for _, flight := range game.flights {
		if flight.by == one {
			flight.target = nil // The fight is over.
		}
	}
	one.fighter.poison = poison{}
	game.embody(one)
	one.fighter.health = one.fighter.MaxHealth
	at := game.options.World.Start()
	if one.state.Self != nil && one.state.Self.Safe != nil && game.makeWay(world.Position(*one.state.Self.Safe)) {
		at = world.Position(*one.state.Self.Safe)
	}
	game.moveTo(one, at)
	one.facing = facingSouth
	// Also if whom it was talking to is where it wakes up.
	if one.talk != nil {
		one.talk, one.speech, one.talkEnded = nil, nil, !one.view.arrives // The page knows then.
	}
	if one.shop != nil {
		one.shop, one.shopEnded = nil, !one.view.arrives
	}
	for _, den := range game.awake {
		if two := den.who; two != nil && two.creature.target == one {
			game.leaveAlone(two, one)
		}
	}
	if game.options.Fought != nil {
		game.options.Fought(one.fighter.level, false)
	}
}

// leaveAlone lets a creature go for the nearest of the others who have hurt it,
// or else go back.
func (game *Game) leaveAlone(one, dead *character) {
	creature := one.creature
	var next *character
	for _, share := range creature.shares {
		if two := share.who; two != dead && game.sees(one, two) && (next == nil || squared(one.at, two.at) < squared(one.at, next.at)) {
			next = two
		}
	}
	if next == nil {
		one.giveUp()
		return
	}
	one.calmDown()
	creature.mood, creature.target, creature.last, creature.seenAt = hunting, next, next.at, game.tick
}

// eat does what eating or drinking something does. What does harm waits for the
// next tick, when somebody can die of it.
func (game *Game) eat(one *character, meal items.Meal) {
	hero, fighter := one.hero, one.fighter
	if meal.Health < 0 && !one.seesFights {
		meal.Health = 0
	}
	if meal.Health < 0 {
		// It is certain, whatever protects one from outside.
		one.hero.hurts = append(hero.hurts, hurt{-meal.Health, fight.Percents{fight.Internal: 100}})
	} else if healed := min(meal.Health, fighter.MaxHealth-fighter.health); healed > 0 {
		fighter.health += healed
		if one.seesFights {
			hero.hits = append(hero.hits, hit{by: one, on: one, result: Healed, amount: healed})
		}
	}
	hero.mana = min(max(hero.mana+meal.Mana, 0), fighter.MaxMana)
}

// springTrap lets the trap of a pile go off.
func (game *Game) springTrap(one *character, pile *pile) {
	trap := game.options.World.Items().Trap(pile.trap, pile.trapLevel)
	pile.trap = ""
	if trap.Damage > 0 && one.seesFights {
		one.hero.hurts = append(one.hero.hurts, hurt{trap.Damage, trap.Attack})
	}
}

// inSightAs returns the creature or player that a player sees under a number.
func (one *character) inSightAs(number uint32) (*character, items.Refusal) {
	view := &one.view
	if view.arrives {
		return nil, items.Gone
	}
	var found *character
	if number == view.own {
		found = one
	} else if index := slices.IndexFunc(view.others, func(known other) bool { return known.newest.ID == number }); index >= 0 {
		found = view.others[index].character
	}
	switch {
	case found == nil && view.thing(number) != nil:
		return nil, items.WrongTarget
	case found == nil || found.hasLeft || found.broken:
		return nil, items.Gone
	}
	return found, items.None
}

// aim takes the target that a player has picked.
func (game *Game) aim(one *character, request *Request) items.Refusal {
	hero := one.hero
	if request.Thing == 0 {
		if request.Attack {
			one.standUp()
		}
		hero.target, hero.attacks = nil, request.Attack
		return items.None
	}
	target, refusal := one.inSightAs(request.Thing)
	if refusal != items.None {
		return refusal
	}
	if request.Attack && !target.isPrey() {
		return items.WrongTarget
	}
	if request.Attack {
		one.standUp()
	}
	hero.target, hero.attacks = target, request.Attack
	return items.None
}

// WaitToLeave returns a channel that gets how long a character has to stay
// before it may leave. It gets nothing if the game has ended.
func (game *Game) WaitToLeave(id session.Character) <-chan time.Duration {
	wait := make(chan time.Duration, 1)
	game.later(func() {
		one := game.find(id)
		if one != nil && game.isInFight(one) {
			wait <- cmp.Or(game.options.LeaveAfterFight, leaveTicks*TickTime)
		} else {
			wait <- 0
		}
	})
	return wait
}

// prepare makes a character ready to fight as it was saved.
func (game *Game) prepare(one *character, entry *Entry) {
	hero := &hero{base: entry.Fighter}
	one.hero, one.fighter = hero, &fighter{}
	state := &one.state
	if state.Skills != nil {
		hero.skills = state.Skills.List
	}
	if state.Effects != nil {
		for _, effect := range state.Effects.List {
			var left int64
			if effect.Left != nil {
				left = *effect.Left
			}
			switch effect.Name {
			case effectWeakness:
				hero.weak = int(min(left/TickTime.Milliseconds(), weakTicks))
			case effectPoison:
				if seconds := min(left/1000, poisonSeconds); seconds > 0 && effect.Strength > 0 {
					one.fighter.poison = poison{each: min(effect.Strength, 1e9), left: int(seconds)}
				}
			}
		}
	}
	one.fighter.health, hero.mana = mostExperience, mostExperience // embody makes that the most there can be.
	if self := state.Self; self != nil {
		if self.Health != nil {
			one.fighter.health = max(*self.Health, fight.Whole)
		}
		if self.Mana != nil {
			hero.mana = max(*self.Mana, 0)
		}
	}
	game.bringSlots(one)
	game.embody(one)
	hero.savedVersion = hero.version
}

// copyFight brings what fights have changed into the state of a character.
func (one *character) copyFight() {
	hero, fighter := one.hero, one.fighter
	hasEffects := hero.weak > 0 || fighter.poison.left > 0
	if hero.version == hero.savedVersion && !hasEffects {
		return
	}
	hero.savedVersion = hero.version
	if one.state.Skills == nil && len(hero.skills) > 0 || one.state.Skills != nil && !sameSkills(one.state.Skills.List, hero.skills) {
		one.state.Skills = &saved.Skills{List: hero.skills}
	}
	var effects []saved.Effect
	hadEffects := false
	if one.state.Effects != nil {
		for _, effect := range one.state.Effects.List {
			if effect.Name == effectWeakness || effect.Name == effectPoison {
				hadEffects = true
			} else {
				effects = append(effects, effect) // It is kept, whatever it is.
			}
		}
	}
	if !hasEffects && !hadEffects {
		return
	}
	add := func(name string, strength, left int64) {
		effects = append(effects, saved.Effect{Name: name, Strength: strength, Left: &left})
	}
	if hero.weak > 0 {
		add(effectWeakness, 0, int64(hero.weak)*TickTime.Milliseconds())
	}
	if fighter.poison.left > 0 {
		add(effectPoison, fighter.poison.each, int64(fighter.poison.left)*1000)
	}
	one.state.Effects = nil
	if len(effects) > 0 {
		one.state.Effects = &saved.Effects{List: effects}
	}
}

// vitals are health and mana as they are saved: nil if there cannot be more.
func (one *character) vitals() (health, mana *int64) {
	if now := one.fighter.health; now != one.fighter.MaxHealth {
		health = &now
	}
	if now := one.hero.mana; now != one.fighter.MaxMana {
		mana = &now
	}
	return health, mana
}

func isSame(one, two *int64) bool { return one == two || one != nil && two != nil && *one == *two }

// sameSkills says whether two lists are the same one. A list is never changed.
func sameSkills(one, two []saved.Skill) bool {
	return len(one) == len(two) && (len(one) == 0 || &one[0] == &two[0])
}
