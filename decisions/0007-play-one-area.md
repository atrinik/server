# ADR 0007: play one area

Status: design for step 3 of the [server
roadmap](https://github.com/atrinik/classic/issues/684), 2026-12-24. Of its rows, S1 and
S2 are built.

At the end of step 3 a friend with an invite code makes a character in the browser, fights
rats in the sewers of Brynknot, trades with the people in town, learns a spell, finishes a
quest, and finds everything as it was after the server has restarted. This document says how
that works, what it needs from the other repositories, and in which order it is built. It
continues [Walk around](0006-walk-around.md), whose rules stay as they are unless this one
says otherwise.

## Decisions by the owner, 2026-12-24

| Question | Decision |
| --- | --- |
| Area and quest | Brynknot with "Melanye's Lost Walking Stick" first. Then the Deserted Island with "Escaping the Deserted Island", where new characters begin |
| Classic characters | Players keep **everything**: characters, levels, items, money and quests |
| Fighting | Pick a target; the character strikes by itself when it is in reach and ready |
| Numbers | Classic's values for creatures and items, with new, simple rules, tuned until fights last about as long as in Classic |
| Shops | No walk-in shops. All trade is a window with a character in the world, made for goods, barter and services alike |
| Death | Wake up at the last safe place, weakened for 5 minutes. Items and experience stay. A priest ends it for money |
| Names | Everyone who sees a player sees the character's name |
| Creatures finding their way | The path finder of `tilewright-world` as it is |
| Inventory | [Groups and bags](https://github.com/atrinik/server/issues/122); its open points as [below](#items) |
| New accounts | With an invite code from the operator |
| Several players, one creature | Experience by share of the damage. Whoever had a share may open the corpse; after a minute, anybody |

Added on 2026-12-24 and 25, all about [what others see](#what-others-see):

| Question | Decision |
| --- | --- |
| Worn gear | Everybody sees how it and its dyes look, small things such as amulets included. Names, numbers, what an enchantment does, its strength and curses stay private |
| Dyes | A fixed set with names. Players find, make and trade them, and new ones can come at any time |
| Magic on gear | Everybody always sees it, also on items that are not identified. What does harm by fire, cold or lightning shows flames, frost or sparks. All other magic shows the same gleam |
| Special items | Once identified, others see their own look, even if no other item in the world has it |
| Conditions | Everyone in sight sees those of players and creatures: weakened, poisoned, diseased, asleep, confused, paralysed, slowed, scared, blind. Not that somebody is invisible |
| The Classic server | Does not change |

"Everything" ends the question that 0006 left open, and replaces what [ADR
0003](0003-fresh-world.md) says about accounts and characters. The import itself belongs to
step 5, because it needs the skills, guilds and houses of step 4. But it decides now how
items, skills and quests are saved. See [Classic characters](#classic-characters).

## The area

Counted in the world converted from `atrinik/content` 134b481c8.

**Why Brynknot.** People already walk there, and all that step 3 needs is within a short
walk:

| What | Where (`overworld`) |
| --- | --- |
| Creatures for beginners | 47 rats, 18 frogs and 14 snakes on the first level of the sewers, whose difficulty is 3. A sewer plate is 7 tiles from the start |
| The next step up | 34 slimes and oozes in the south of the second level, difficulty 7 |
| The quest's creatures | Three evil treants and three quickwoods, level 5, around 82,1643. The treant at 82,1646 has the stick. They attack only when attacked |
| Melanye, who gives the quest | In the tavern, 30,1627 |
| Goods | Conbran Strongfist, the smith, 22,1667 |
| Food and drink | Kestrei, in the tavern |
| Spells | Feldain Goodwin, 36,1659: magic bullet, minor healing, cause light wounds |
| Priest and safe place | Conuld Burch at the altar of Elathiel, 49,1638 |

A path search over this world, with doors that need no key open, found the whole way for a
round body: 27 tiles from the start to Melanye, 64 to the treants and 64 back. **Levels.**
Most creatures in the sewers have no fixed level. The world gives a colour from green (easy)
to purple (deadly), which means a random level that has this colour for the difficulty of
the place. The table of colours is not in the content, so C3 adds it.

**Dangers.** Three oty of level 50 stand on the first level of the sewers, and the rest of
the second level, with its ghouls, has difficulty 60. Both are behind a gate at 48,1639, whose key
comes only late in the quest "Portal of Llwyfen". This text first said that a new player can
walk into both. A search over every way in the world, done for S8, found none without the key, so nothing is moved or closed.

**Why Melanye's stick.** One quest, one part, and yet every piece of a quest: talking with
choices, a creature to beat, an item that only those on the quest find, bringing it back, a
reward. No script is involved. The other quests that start in Brynknot lead far away or need
creatures of a much higher level.

**Then the Deserted Island.** New characters of Classic start there, and its quest teaches
how to play in five parts. It has no fighting and no trade, and five Python scripts that
must become data: finding the lake, the mushroom cave (two), filling the barrel and sawing
branches. Those are the first general **triggers**, so the island comes last. They need no
script language; [ADR 0008](0008-starlark-scripts.md) adds one afterwards, for what data
cannot say. In Classic the
boat then goes on to Incuna. Until step 4 has Incuna, it goes to the harbour of Brynknot,
where Sam Goodberry already stands.

## Characters

- **An account** is made with an invite code, a name and a password. `atrinik-server invite
  add` makes a code, for a number of accounts and days; the server stores only its hash. A
  wrong code is refused before the name is looked at, so only those with a code can find out
  which login names exist. Registering has the limits of failed logins, also when it
  succeeds, because each new password costs work.
- **An account has up to 16 characters**, as in Classic. After login the browser shows them
  with name, look, level and place, and the player picks one or makes a new one.
- **A character** has a name and a look. Looks are Classic's: human, half-elf, dwarf and
  thelra, each male or female. They come from the world, with their attributes and starting
  clothes.
- **A character's name** is unique without regard to case, and is separate from the login
  name. It has 4 to 20 letters, digits, spaces, hyphens and apostrophes, which is Classic's
  rule, so old names fit. A list of words in the settings can be refused. These are plain
  ASCII letters. A name starts and ends with a letter or digit and has no two spaces in a
  row, so that none looks like another. Characters from step 2 have their login name; they
  get a new one at the next login.
- **What others see:** look, name, how healthy someone is, what they wear and what is the matter
  with them. [What others see](#what-others-see) says how. Until the browser shows it, worn items do not change the look.
- A new character starts on the island. Until W8 it was where step 2 starts, at 36,1651 in
  Brynknot.

### Login, list, enter

Several characters change what 0006 and `spec/play.md` say about login, where the token
belongs to a character:

1. `Login` opens the **account**. The server answers with the list of characters. `Arrived`
   comes only after one has been entered.
2. The token belongs to the account's one session, together with the character that is in
   the world, or none. `Resume` leads back into the world with that character, or to the
   list.
3. An account has one session, and one character in the world. `Login` ends the earlier
   token and connection of the whole account. If its character is still in the world,
   entering it goes on where it stands. Entering another one first makes that one leave, by
   the rule in 4, and waits for it.
4. A message to leave leads back to the list. Leaving takes 30 seconds if something has
   attacked the character in the last 10; the player sees the time and can stop it.
5. This feature is required, now that W2 is built. An older page gets `REASON_FEATURE_MISSING`
   and asks the player to reload. All later features are optional.

**As built in S2.** What the text above leaves open, or says otherwise:

- **Pages without the list** entered at once between S2 and W2, so that the browser could be used.
  Since 2026-12-24 the server requires the list.
- **Characters from step 2** lose their name instead of keeping it until the next login. It
  is the login name, which nobody else should see. They get a new one in the list.
- **Nobody waits before leaving** yet, because nothing can attack. `Leaving` comes with S4.
- **The level** in the list is 0 until there are levels.
- **An invite code** has 16 letters and digits that cannot be taken for each other, good for one
  account and 7 days unless the operator says otherwise.
- **A place where nobody can stand any more**, because the world has changed, leads to the start.
  A closed door there opens.
- **What the server cannot read** of a character keeps it out of the world and is reported in the log, because
  playing on without it would lose it.

**Somebody whose connection breaks in a fight** stays in the world for the 30 seconds of
0006, can be hit and can die, and does not strike. So neither closing the page nor leaving
is a way out of a fight.

## Items

An item is a **definition** from the world, a count, and only **what differs** from the
definition: quality, condition, whether it is identified, curse, artifact, fuel, a name
given by a player. Equal items form one stack. An item that is not identified never joins
another, because a pair that does not stack would show that they differ.

**Groups.** Every item belongs to one, by what it is used as. A magical sword is a weapon.

| Group | Kinds in the world |
| --- | --- |
| Weapons | Weapons, bows, ammunition, things to throw |
| Clothing | Armour, shields, helmets, gloves, boots, cloaks, bracers, girdles, trousers, underclothes, socks |
| Jewellery | Rings, amulets, talismans. Since December 2026 also what only looks good, such as earrings and hair ornaments |
| Magic | Wands, rods, scrolls, spell books, mana crystals |
| Potions | Potions |
| Food | Food, drink |
| Valuables | Gems, pearls, jewels, nuggets |
| Books | Books |
| Tools | Lamps, oil, compass, maps, writing pens |
| Materials and other things | The rest |
| Keys and quest items | Weigh nothing, need no bags |

Money is a line of its own with one amount, shown and weighed as the fewest coins. Skills
and spells are not items, as they are in Classic. They have lists of their own.

**Weight and bags.** The server decides, the browser shows.

- One limit by weight, from the character's strength. No limit on the number of items,
  except a technical one of 1,000 stacks.
- A new character has one bag slot for each group. Quests can unlock more.
- A bag makes the carried items of its group lighter. Ordinary bags fit any group; quivers
  and pouches fit one and help more. A second bag lightens what is left. For bags of holding
  the world has the numbers: they count their contents as 85 to 30 %. Quivers and pouches
  have none, so C3 gives them some, shown to the owner.
- Worn items keep their full weight, and so do the bags themselves.
- Over the limit a character gets slower, down to half its speed at twice the limit. Beyond
  that, or with 1,000 stacks, nothing can be picked up or bought. Rewards, gifts in a talk,
  quest items and money always go in, so that a quest can always end. Taking off a bag is
  always allowed.

**What one can do:** pick up, drop, wear, take off, put a bag into a slot, use (eat, drink,
read, light), and look at the details. Reach is 1.5 tiles, with nothing in between.

- Dropped items lie where the player stands, and anybody can take them. They vanish after 10
  minutes.
- Chests stay as in Classic: they open in a window and can be locked or trapped. What is
  inside is made from the world's treasure lists.
- The value of an item that is not identified is not told, nor its curse, nor its magic
  before [it is worn](#what-others-see). Its name says only what everyone sees. Merchants buy such an item at the price of its plain
  definition.

**As built in S3.** What the text above leaves open, or says otherwise:

- The limit is 5 kg for each point of strength. Beyond it a character gets slower in ten even
  steps. The browser is told from which step on, so that both walk alike.
- Items that weigh nothing, quest items and money always go in.
- An item that is not identified is its plain kind to its owner: no magic, no quality, no text. Once
  [others see worn gear](#what-others-see), wearing it shows that it is magical.
  A cursed one can be put on, but not taken off. Only trying that shows the curse.
- A two-handed weapon and a shield push each other off. A lamp is lit exactly while it is worn as
  the light. It burns down, and oil refills it.
- The world's artifacts are used as they are. Treasure lists that ask for a magical bonus give one to weapons
  and clothing only, of which one in twenty is negative and cursed. Potions, scrolls and jewellery get a real effect of
  the world instead. Since S7, wands and rods that name no spell get one
  that works here. Spell books are still left out.
- **A chest is not storage.** An hour after the last change it is filled as new, once nobody
  looks into it. It holds at most 100 stacks and the weight that the world says. Items that belong to the
  world come back an hour after they were taken.
- What the world marks as impossible to pick up is shown in a chest and can be looked at, but not
  taken. In the converted world that is most of what chests hold, above all the books in libraries.
  Reading them there needs a change of the protocol, because only what one carries can be used.
- A chest whose content depends on a script is locked until there are [scripts](0008-starlark-scripts.md). A key opens a chest
  while it is carried, and is kept. A trap goes off once.
- Quest items, and those that the world lets vanish, are gone when dropped. Nothing can be dropped in a
  secret passage, because it would show where that is, and what the world has there is not shown.
- At most 500 stacks lie on a tile and 20,000 in the world. Beyond that the oldest go early, which is counted.
- Potions and scrolls can be used since S7, if they hold a spell that works here. Locked doors
  do not open with keys yet.
- New characters get the starting items of their look, identified and with the clothes on. Characters from before S3 get
  them once.
- Nothing is ever there twice: a save has all characters at the end of the same tick, and what
  lies in the world is never saved. So a crash can take back a trade, but for both sides. What lay on the
  ground is lost. Tested with 18 killed servers while two players handed things to each other,
  and with a full disk.

**Measured** on 2026-12-24 with `cmd/play-load`, 500 players in the converted world, saving on, the
servers before and after S3 in turns. Three runs of 20 seconds each count. A rule set beforehand left out
three more, in which other programs used more than 4 of the computer's 28 processor cores.

| 500 players | Before S3: half within, 99 of 100 within | Now |
| --- | --- | --- |
| Walking around | 3.4 to 3.5 ms, 6.1 to 8.9 ms | 3.5 to 3.7 ms, 6.1 to 8.4 ms |
| All on one spot | 5.3 to 5.6 ms, 7.3 to 7.8 ms | 5.7 to 5.9 ms, 7.5 to 8.8 ms |
| All on one spot, each taking or dropping something twice a second | | 7.8 to 8.3 ms, 10.6 to 12.0 ms |

The last row is slightly over the 10 ms, but far below the 50 ms that a tick has. Nearly 800 things a second changed
hands there, and most of the time goes into telling everybody. Moving the items themselves took at most
0.3 ms in 99 of 100 ticks.

## Creatures

**Where they come from.** The 82 spawn points on the first level of the sewers, and all
others, are in the world with their creatures, chances and times. The server follows them. A
creature carries its loot from the beginning, by the treasure lists.

**What they do.**

1. Sleep, while no player is within 32 tiles. A sleeping creature costs nothing.
2. Stand or wander around their place, as the world says.
3. Notice a player within their range and in line of sight. A rat notices at 3 tiles, a
   guard at 6. Some act only when attacked.
4. Go to the target, stay in reach, strike.
5. Give up when the target is out of sight for 5 seconds, they are 20 tiles from their
   place, or they are hurt and find no way for 5 seconds. They walk back, take no damage
   meanwhile, and heal; the shares of damage start anew.

**How they walk.** By the same movement rule as players, at the speed that the world gives:
twice the base number when calm, and eight times when after somebody. That is twice as fast as in
Classic, so that shooting from afar is a risk. A rat then makes 3.4 tiles
a second and a player 6.8, so one can always run. No creature that attacks by itself makes more
than 5.1. A few that only fight back make 9.6, and somebody who carries far too much is slower than most. For the last bit they
slow down, so that they stop about a tile away. Doors open only for those whom the world
lets open them; for others a closed door is a wall. If the straight way is clear, they take
it. Otherwise `go/nav` finds one. It is for short ways on one level, so in step 3 no
creature follows over stairs. That is a way to escape, and it is meant to be one.

Measured in the sewers on 2026-12-24 with 14,400 searches between spawn points up to 12
tiles apart (Ryzen 9 9950X3D, other programs running, one run):

| Limit for one search | p50 | p99 | Longest | Gave up early |
| --- | --- | --- | --- | --- |
| 4,000 places | 0.02 ms | 0.8 ms | 3.7 ms | 10 % |
| 20,000 places | 0.02 ms | 1.7 ms | 2.6 ms | none |

A goal that cannot be reached is what costs: with a limit of 131,072, one such search in the
town took about 100 ms. So a search looks at 4,000 places at most, all searches of a tick
together at 8,000, and the rest wait for the next tick. A creature searches again only when
its target has moved a tile or it is stuck, and at most twice a second. A search that gave
up still leads nearer. If the next one leads no further, the creature has found no way. All
searches of a tick have to stay below 2 ms in 99 of 100 ticks; if S1 measures more, the
limits go down.

**As built in S1.** What the text above leaves open:

- A creature comes within one tile, and goes on when its target is more than 1.5 tiles away.
- It goes to where it last saw the target. Leaving by an exit, logging out and going out of
  sight look the same to it.
- It also searches again at the end of its way: at most twice a second if the target has moved a
  little since, and every 5 seconds if the way did not lead there, as a door may have opened.
- One that finds no way back for 5 seconds is put at its place once nobody has seen it for a
  moment.
- Secret passages, and the ways into hidden rooms, are walls for creatures, and they neither
  notice nor follow anybody through them. Otherwise they would show where these are.
- Every place has a chance of its own, and creatures that a player sees are the first to get
  a way. So what a player sees does not depend on how many others are out of their sight. One case
  is left: a creature may wait for a tick because of those that other players see.
- A place where nobody can stand has no creature. In the converted world these are 23 of
  3,151, four of them near Brynknot, such as the small water dragon in its pond. Creatures of more
  than one tile are left out as well. Those that walk along a way set by the author stand still.
- The hours in which some appear do not count until the server has a time of day.

**Measured** on 2026-12-24 with 500 players in the converted world. The first two rows are
`cmd/play-load`, three runs of 20 seconds each; the others are `BenchmarkTick`, 1,200 ticks. The PC
was busier during the runs before S1 than during those now.

| 500 players | Creatures awake | After somebody | Before S1: p50 / p99 | Now: p50 / p99 |
| --- | --- | --- | --- | --- |
| Walking freely | 440 | 2 | 4.0 to 4.1 / 6.3 to 8.2 ms | 3.3 to 3.4 / 5.3 to 5.6 ms |
| Walking on one spot | 100 | none | 6.0 to 6.3 / 8.4 to 11.0 ms | 5.3 to 5.4 / 7.0 to 8.1 ms |
| Walking in the sewers | 286 | 40 | | 2.9 / 3.8 ms |
| Standing in the sewers | 286 | 55 | | 2.1 / 2.7 ms |

- Finding ways took about 0.2 ms in 99 of 100 ticks, far below the 2 ms, and no search had to
  wait. So the limits stay as they are.
- What costs is that 440 more things can be in sight. With creatures alone, 99 of 100 ticks took
  8 to 11 ms walking freely, so the goal was missed at times. Now up to four goroutines share the work of
  finding who sees whom. They only read, the loop waits for them, and it notes the results in the
  old order. So the world still has one owner, and what players are told does not depend on it.
- So 500 players need a computer with several processor cores that nothing else takes. In these
  runs the server could use seven.

**Bodies.** Creatures and players walk through each other, as players do. Then nobody can be
shut in by a crowd in a narrow sewer, and the browser never foresees a step that a moving
creature spoils. Creatures keep apart from one another when they stand. In Classic they
block the way, so this will feel different; it is judged in the row that builds it, and
could be changed for single creatures later.

Townspeople neither fight nor can be attacked in step 3, and neither do players each other.
The world's factions decide who is an enemy of whom.

## Fighting

**The player** clicks a creature or takes the next one with a key. While attacking is on,
the character strikes whenever the target is within 1.5 tiles, nothing is between them, and
the last action is over. The player walks freely meanwhile, but [stands still to shoot or cast](#standing-still). Being hit starts
no fight: it changes neither the target nor whether one attacks. Only who has attacking on, but no target, gets the attacker
as target. Bows, thrown weapons and spells need a press for each shot, and
[nothing waits](#nothing-waits). All actions share one timer. A bow is [drawn before each arrow](#drawing-a-bow).

**The rules** are new and short. The world has the values, and `WORLD_FIELDS.md` in
`atrinik/content` says what they mean:

| Step | Rule |
| --- | --- |
| Does it hit? | A chance that grows with the attacker's hit bonus and level and shrinks with the target's armor class and level; never below 5 % or above 95 % |
| How much? | The damage of weapon or creature, grown with the level, times a random factor from 0.8 to 1 |
| What is left? | The damage is split by kinds, such as slash and poison. For each the target's protection takes its percentage |
| Afterwards | Side effects such as poison, which last a time and are listed for the player |

Everything counts in whole thousandths, and chance comes from a random source with a known
seed. So a fight can be replayed exactly in a test.

**Tuning.** One row compares with Classic. It is measured from outside, by playing a local
Classic server: seconds to beat a rat, a slime and the treant, each of a fixed level, with a
character of level 1, 3 and 5; health lost; and experience for each. The new rules are
adjusted until they are within a fifth. No Classic code is read for that.

**Experience** goes to the skill that was used and to the character, as in Classic. The
table of levels is Classic's, up to 115, because old characters must keep their level. Where
several fought, each gets the share of the damage they did.

**Death of a creature.** It leaves a corpse with what it carried. Those who had a share may
open it, and after a minute anybody. It vanishes after 5 minutes, or at once when somebody takes the
last of what is in it.

**Death of a player.** The character wakes up at once at its safe place with full health. It
is weakened for 5 minutes: a fifth less health and damage. The time only counts while
playing, and dying again starts it anew. A priest takes it away for money. Talking to a
priest or using a bed sets the safe place.

**Spells** cost mana. Magic bullet and cause light wounds fly at up to 12 tiles in a line
and hit the first enemy; walls stop them. Minor healing heals the caster or a selected
player. Health and mana come back by themselves.

**As built in S4.** What the text above leaves open:

*Who fights*

- Players can attack a creature if the world's factions make it their enemy and it can be hurt.
  Townspeople and other players never.
- A creature gets a level when it appears. If the world gives it a colour, that is a level at random
  among those which the table of levels gives this colour at its difficulty.
- It keeps its target while it sees it, and otherwise turns to whoever strikes it. When its target
  dies, it goes for the nearest of those who have hurt it, or gives up. Nobody can hurt it on its way back.
- Creatures, traps and bad food do no harm to players whose page cannot show a fight. Nor do such players open
  corpses that are kept for others. A creature that follows such a player turns to whoever attacks it.
  Changing to such a page in a fight is no way out: it goes on for 10 seconds, and leaving takes as long as before.
- Nothing protects those who just came into the world.

*Strikes*

- The chance to hit is that a roll from 1 to 20, or as the world says, plus the attacker's bonus reaches the armor class.
  A shield blocks at most half of what hits. A weapon made against a race does three quarters more to it.
- Bare hands do a little over 1 point at level 1, nearly as in Classic, but more with the skill. A new character of the usual kind has 32 health; each level adds a quarter of that.
- Worn items count with their real values, also when they are not identified. Then the own state shows
  what they do: this is trying them out. Those in bad condition help less.
- All health and mana come back in 2 minutes, sooner with some items. That goes on in a fight.
- Poison does its harm over 10 seconds. More of it adds to what is left, and starts the time anew.
- Draining, blinding, confusing, paralyzing and slowing do nothing yet.

*Experience*

- What a creature is worth is [as in Classic](#as-in-classic). Grey ones are worth nothing.
- It goes to the skill of the weapon. All skills together make the character's level, by the
  parts that the world gives them. So finding and removing traps count a fifth.
- Whoever has left the world before the end gets none, but may open the corpse on coming back.

*Death*

- What a creature carries is decided when it appears. What an event needs is left out.
  A creature without a picture for its corpse drops its things on the ground.
- A corpse from which everything was taken stays while somebody who had a share still needs something from it
  for a quest. If it has such things, it also waits for those who are away. What counts is what they need when the
  last thing is taken, not what they may need later. One from which nothing was taken stays its 5 minutes.
- A corpse has the picture of its race, and names the animation of its creature. A page that has pictures of
  how the creature falls shows it lying there.
- Nothing can be put into such a corpse. Each player is told only whether they themselves may open
  it, and never who else may.
- A player loses neither items nor experience.
- Whoever dies while the server has not yet noticed that the line is broken hears of it only by where they are and by the weakness.
- A new level and a death are saved early. A crash in a fight takes both sides back to the same moment: what was
  learnt and taken since is gone together, and the creatures are new.

*Items*

- Food heals a point for each 50 of its nutrition. Nobody gets hungry. Cursed food hurts as much.
- A trap goes off once, and hurts whoever opened the chest or corpse. Those that would cast a spell do nothing yet.
- What traps and bad food do comes a tick after the answer to the request, together with all else that hurts in that tick.

*Leaving*

- Whoever struck or was struck at in the last 10 seconds waits 30 seconds, and can go on playing meanwhile. The same
  holds for entering with another character while the first is in a fight.

**As built in S7.** What the text above leaves open for shots, spells and quick slots:

*Shots*

- Everything flies 16 tiles a second, and hits the first enemy whose middle is at most half a tile beside its way. Who that is
  is settled at the start, so nobody can step aside, and the harm is done when it arrives. Players, and creatures that are nobody's enemy, are
  never hit. A shot flies at most 18 tiles.
- One can shoot at somebody who is out of range. It then falls short. Without a target or a direction the request is refused.
- What one can see through does not stop a shot. Nobody can shoot out of a wall or a secret passage, because it would show where that is.
- A bow reaches as far as the world says for the bow and what it shoots together. Both also add up for harm, hitting and time.
  The skill does not add to the range.
- What has been shot breaks by the chance that the world gives, or lies where the way ended and can be picked up. A weapon that
  returns stays with its owner, and only its picture flies, so nothing can happen to it on the way. A crash loses what is in the air, like all that lies on the ground, but nothing is ever there twice.
- <a id="nothing-waits"></a>**Nothing waits**, decided by the user on 2026-12-28: a press that comes before the last action is over is refused, for thrown weapons, wands, rods, spells
  and bows. Only with a bow the last 0.4 seconds count already, because it is [drawn](#drawing-a-bow) in them. It costs nothing, and does not make anybody stand up. Before, the newest press waited for its turn and went before the next strike.
  That includes the pause after a blow, and the next blow comes as soon as it is over. So whoever attacks has to switch that off, and let the pause end, to cast, throw, or use a wand or rod. The user decided that too. Potions and
  scrolls that help work at any time, and a bow can be drawn at the end of the pause after a blow like after any other.
  The browser is told how long each action takes, so it can show that. What somebody had in the air does no more harm once they have died.

<a id="drawing-a-bow"></a>*Drawing a bow*, decided by the user on 2026-12-28

- Archers draw the bow before every shot, so that everybody sees the whole movement. It takes 0.4 seconds, which is one value in
  [`shots.go`](../internal/game/shots.go). So the first arrow of a fight, or after a break, flies that much later than before.
- The drawing begins with the press. A press in the last 0.4 seconds of the pause counts, and an earlier one is refused. So archers are as fast as without the drawing. That time is the same value as
  the one for drawing, so they cannot drift apart.
- What a shot needs is checked when it is asked for, and when the arrow flies. Only then is the arrow used up. It leaves from where the archer is then,
  towards where the target is then. Changing one bow for another meanwhile changes nothing about the time.
- The archer turns to exactly where the arrow is to go when the drawing begins, and again when it flies. So does whoever throws, uses a wand or rod, or casts a spell that flies.
- Pressing a key to walk and being hit do not end the drawing. Death, sitting down, being taken to another plane, a spell, and something else in the place of the bow do. If the target is gone
  or the arrows are put away, no arrow flies. Nothing is lost by any of this, and no pause begins.
- A new press takes over the drawing and only changes where the arrow goes. So pressing often never makes it later.
- Meanwhile the character neither strikes nor uses a scroll whose spell flies.
- Only what shoots arrows is drawn. Crossbows and slings have no picture in the hand yet, and shoot at once as before. So do thrown weapons, wands, rods and spells.
- Creatures do not shoot.

<a id="standing-still"></a>*Standing still*, decided by the user on 2026-12-28

- Whoever draws a bow, shoots, throws, uses a wand or rod, or casts stands still while doing it. Before, the legs slid along under
  somebody who stood to shoot. Blows do not stop anybody, nor do food, potions and scrolls that help whoever uses them.
- That is while the bow is drawn, for 0.3 seconds from a shot on, and for 0.6 seconds from a spell on, because the movement of casting takes as long. These are two values in [`shots.go`](../internal/game/shots.go).
  So a shot with a bow takes 0.7 seconds of standing. In the rest of the pause the player runs.
- Steps meanwhile count like standing: they are used up, and neither refused nor kept. So whoever holds the key runs on by themselves. Those that had arrived when
  the standing began still count, because the browser made them before. A changed browser can hold back about five
  steps for this, so it need not stand at all to throw or to use a wand or rod, and stands only about half as long to cast. It gains no speed by that. The user
  knows this and decided to leave it.
- If a drawing comes to nothing, the character can walk at once, unless a spell just before still holds it. So can one who dies or gets to another plane.
- The browser follows the same rule by itself, so that nobody is pulled back. No message says it. A page that does not know the rule is corrected at every shot on the run.
- The same holds for creatures and townspeople. No creature shoots or casts in a fight yet. Townspeople who cast for a customer do not wander off for as long.

*Spells*

- Which spells work is decided by what the world says about them, not by a list of names: those that fly in a line and hurt the first
  enemy without bursting, and those that heal somebody or cure poison and do nothing else. In the converted world these are magic bullet, cause light wounds and minor healing, and
  greater healing and cure poison, which nobody teaches. The other 47 are refused, also for sale, in talks, and in items.
- Spells always hit. Protection counts as with weapons.
- The mana is paid when the spell begins. If the target is gone, too far away for healing, or there is too little mana, nothing is paid.
- Healing gives no experience. Whoever heals somebody else is told how much the spell heals, and not how much was missing.
- A spell is known once and for good. Buying one twice is refused. Money and spell are saved in the same moment.

*Items with spells*

- Wands and rods are worn at the bow's place and used by shooting. They need no mana. A wand loses a charge each time and does
  nothing without one. The charges of a rod come back before it can be used again, so they are not counted.
- A scroll or potion that heals or cures works at once on whoever uses it. A scroll whose spell flies goes to the target, and is refused
  before the last action is over.
- Once identified, a scroll or potion with a spell that does not work here is not shown as usable. Before that, trying says so, and it is kept.

*Quick slots*

- There are 32, saved with the character. Each item and spell is in one at most.
- When an item is used up its slot stays, and shows its name, unless there are others like it in another slot. The next identified item of the same kind takes the place.

*Still refused:* spell books, potions with an effect other than a spell, balm and dust, all other spells, and weapons that bounce off walls,
which only fly on. Traps that would cast a spell do nothing.

**Measured** on 2026-12-24 with `cmd/play-load`, 500 players in the converted world, saving on, the server on 7 of 28 processor
cores. Each kind ran three times for 20 seconds, before and after in turns, while other programs used
less than 4 cores. The range is over the three runs.

| 500 players | Before S4: half within, 99 of 100 within | Now |
| --- | --- | --- |
| Spread out, walking | 3.5–3.7 ms, 6.1–9.3 ms | 3.8–5.1 ms, 6.3–9.8 ms |
| All in one place (`-crowd`) | 5.9–6.9 ms, 11.1–18.0 ms | 5.9–6.2 ms, 9.2–11.0 ms |
| Standing where creatures appear, and fighting (`-fights`) | | 3.7–3.8 ms, 4.6–5.3 ms |

- Fighting itself takes 0.1 to 0.3 ms of a tick. In the runs with fights, 47 creatures and 15 players died in 20 seconds each.
- 99 of 100 ticks stay below 10 ms, except in the crowd. There the server from before S4 missed it as well, though it
  had kept it when S3 was measured, so the computer was slower this time. The crowd differs so much from run to
  run that its better numbers now mean nothing.
- New levels and deaths save early: 14 times in 20 seconds instead of 2. No save took longer than 8.3 ms there, beside the ticks.

**Measured for S7** on 2026-12-25 in the same way: the servers before and after S7 in turns, three runs of 20 seconds of each kind.

| 500 players | Before S7: half within, 99 of 100 within | Now |
| --- | --- | --- |
| Spread out, walking | 3.8–4.0 ms, 6.4–7.2 ms | 3.8–4.0 ms, 6.0–7.0 ms |
| All in one place (`-crowd`) | 6.2–6.5 ms, 7.9–8.5 ms | 6.3–6.6 ms, 7.6–9.1 ms |
| Fighting (`-fights`) | 3.8–4.0 ms, 5.1–5.5 ms | 3.9–4.1 ms, 4.9–5.9 ms |
| Shooting and casting (`-shots`) | | 3.0 ms, 4.1–5.0 ms |

- 99 of 100 ticks stay below 10 ms in all of them. In 20 seconds of shooting there were about 1,020 shots with bows and 870 spells, and
  46 creatures and 13 players died.
- Three runs were left out and repeated, none for its result. In two, other programs used more than 4 cores. The third
  stayed below that, but a check of the maps ran on the computer meanwhile.

### As in Classic

**As built in S8.** Fights on a local Classic server 5.151.0 were watched from outside, by a player who used nothing
but the messages of the game. No Classic code was read. The character is a human with the clothes of a new one and a short sword.
Each cell is Classic, then the new server. The time goes from the first strike to the last.

| Creature | Player | Seconds | Health lost | Experience |
| --- | --- | --- | --- | --- |
| Rat, level 1 | Level 1 | 11.3, 9.8 | 5.0, 4.7 | 102, 102 |
| Rat, level 1 | Level 3 | 6.2, 6.5 | 2.6, 3.0 | 30, 30 |
| Rat, level 1 | Level 5 | 5.4, 5.8 | 2.2, 2.6 | 0, 0 |
| Rat, level 3 | Level 1 | 25.7, 24.8 | 54.6, 48.9 | 267, 267 |
| Rat, level 3 | Level 3 | 17.3, 18.5 | 16.3, 17.2 | 178, 178 |
| Rat, level 3 | Level 5 | 14.3, 12.7 | 13.1, 12.1 | 53, 53 |
| Slime, level 3 | Level 1 | 22.5, 22.3 | 39.2, 44.0 | 246, 246 |
| Slime, level 3 | Level 3 | 15.5, 16.8 | 17.5, 15.6 | 164, 164 |
| Slime, level 3 | Level 5 | 10.7, 11.5 | 13.3, 10.9 | 49, 49 |
| Slime, level 5 | Level 1 | 50.2, 44.6 | 221.5, 211.4 | 500, 500 |
| Slime, level 5 | Level 3 | 35.1, 32.8 | 66.2, 64.6 | 775, 775 |
| Treant, level 5 | Level 1 | 69.3, 63.6 | 341.0, 355.3 | 500, 500 |
| Treant, level 5 | Level 3 | 43.4, 46.2 | 93.4, 107.9 | 825, 825 |
| Treant, level 5 | Level 5 | 32.4, 33.2 | 58.1, 55.6 | 550, 550 |

- All are within a fifth. `TestAgainstClassic` checks that they stay so.
- Between 4 and 28 fights were watched for each row. Classic shows whole points and loses the rest, so half a point is
  added to each strike of a creature.
- *What a creature is worth* grows with its level: 1, 1.1, 1.8, 3.2, 5.5, 10, 20, 35, 66 and 137 times what the world says, and from level 11 on
  400 L / (L + 8) times. That was watched up to a creature of level 16 and is a guess above. A green one gives 30 % of that, blue 40 to 70 %, yellow all, orange 140 %, red and
  purple 150 % and 10 % more for each level above the first red one. One creature gives at most a quarter of what the next level needs.
- *Creatures above the level of a player* hit harder: 60 % more for each time that the player's level fits into the difference.
- *Bare hands* do 1 point at any level in Classic. Here they get better with the skill, and stay at about half of a short sword.
- *The speed of creatures* after somebody is not Classic's, but twice that. A bow needs 6 to 20 arrows for one creature of the sewers, and
  mana is enough for 4 magic bullets.

**Measured** on 2026-12-25 with 500 players who wear gear, `main` and this in turns, on 7 threads and with other programs below half a core.
99 of 100 ticks, over three runs each:

| | Before | S8 |
| --- | --- | --- |
| Fighting with weapons | 4.5 to 4.7 ms | 4.5 to 5.1 ms |
| Shooting and casting | 4.7 to 5.3 ms | 4.8 to 5.5 ms |
| All on one spot | 5.8 to 6.5 ms | 6.2 to 6.4 ms |

The goal is 10 ms. Four times as many of these players die as before. They fight whatever comes, with no care at all.

What else was decided by the owner on 2026-12-25:

- Weakness stays a fifth less health and damage.
- A priest ends it for nothing up to level 5. The world says so with `free_up_to_player_level` for an offer.
- Feldain's three spells cost a tenth of what they do in Classic: 400 to 600 copper. The prices are in the world.
  A very careful guest who only fights easy rats that stand alone beats about 30 an hour and earns 150 to 200 copper with them, without
  dying, and reaches level 2 after 50 minutes. For them the first spell takes three to four hours; a braver player should be faster.
- Sitting down makes health and mana come back faster, as [Resting](#resting) says. In Classic both come back about four times as fast some time after
  a fight. Whoever stands still needs 2 minutes.

### Resting

The owner asked for it on 2026-12-25: a player can sit down, and health and mana come back faster. It is possible at any time, at a risk, and sitting down
is seen and takes its time.

| | |
| --- | --- |
| Sitting down | 1.5 seconds. Everybody in sight sees it |
| From nothing to full health and mana | About 40 seconds seated, 2 minutes standing. Seated each second gives three times as much |
| A blow at somebody who sits, or is sitting down | Does half as much harm again, and they stand up at once |
| Standing up | Takes no time |

- **The faster recovery begins** with the first whole second on the ground. So sitting down for a moment gives nothing.
- **It is possible in a fight**, but sitting down ends the attack, and no arrow flies from a bow that is being drawn. Creatures notice whoever sits like anybody else.
- **It ends** with walking, attacking, shooting, casting, an exit, death, and a blow, shot, spell or trap that does harm. Talking, trading, and sorting and
  using items go on. A blow that misses and poison do not end it, and poison does no more harm than usual.
- **A step counts only if it was made after the wish to sit down.** The request names the last step before it, because steps and requests can overtake each other. The
  server waits up to a second for that step.
- **Nobody who sits is pushed** to make room for others; the others go.
- **If the connection breaks** the character goes on sitting, with the same gain and risk. It is not saved: whoever enters the world stands.
- **Others are told** two ticks, when it began and when the character is seated. So nothing has to be sent in between, and whoever comes later sees the same.
- **People of the world can sit too**, since December 2026, where the world says so. They sit from the start, and gain and risk the same as players.
- An old page can do and see none of this. For it somebody who sits stands there.
- The values are in the server's code, not in the world, because they belong to the rules and not to a place.

## What others see

Decided on 2026-12-25. Rows G1 to G4 [below](#order-of-the-work) build it. The server tells it since G3; the browser shows it with G4.

### Worn gear

The server tells everybody in sight a **figure**: what a character's worn items look like, never the names of the
items, though [some can be recognised](#what-a-changed-page-could-conclude). The browser puts it together from the pictures in `atrinik/content` (`figures/`).

A figure is a list of at most 20 **parts**. Each has:

| | | Limit |
| --- | --- | --- |
| Slot | Where the item is worn, by the numbers of `Slot` | |
| Name | What to draw, such as `sword` or `plate`. Empty if there is no picture of it yet | 40 letters `a`–`z`, digits and `_` |
| Colours | For each area that can have a colour, in the order of the content. As red, green and blue, so that a new dye needs no new page, or as the picture has it | 4 |
| Magic | None, gleam, flames, frost or sparks. An unknown one counts as gleam | |

**Where it comes from.** `figures/looks.json` says for each picture of an item which parts show it and in
which colours: plate mail is `plate` and `pauldrons`, a trident is a `spear`. The converter puts these lines and the
table of colours into the world (G1), so the server reads one file as before, and content and world always
fit together. An item made at random gets the line of its picture.

- **The picture is the one that the owner sees.** An item that is not identified has that of its plain kind. After
  it is identified it can have one of its own.
- **Only this decides about a part:** slot, picture, dyes, and the kind of its magic. So a sword and a better,
  worn out or cursed one with the same picture and kind of magic look the same.
- **Magic** is what the world calls magical, and every item with an enchantment, also a negative one. If such an item does harm
  by fire, cold or electricity, it shows the strongest of them, in this order if they are equal. All other harm, and every
  protection, only gleams. A cape against fire does not burn.
- **An item without a picture**, such as a ring or whip, is a part without a name if it is magical, so that the browser can
  show the magic at the hand. If it is not, nothing is told of it. Neither is anything of items that the world does not know any more.
- **Both weapon and bow** are told when both are worn. The browser shows the bow after a shot. To send only what is in the
  hands would mean a new figure, and new pictures for everybody in sight, with many shots.
- **Of two parts at one place** the browser draws the first. So the server sends a cloak before armour and leg armour before
  boots, as the content's `docs/FIGURES.md` says. Socks and then underclothes come last. They were added later (December 2026), and the browser draws them
  under everything else. The server sends them also when something covers them, because it does not know what covers what.
- **Jewellery that only looks good** came later still. It is told before socks, but not what is at brow, nose, lip and belly, because nobody could see it.
- **Of several talismans** that are worn at once one part is told, in a fixed order: flames, frost, sparks, gleam, no magic. An item gives at most two parts, which the content checks. Whatever
  still goes beyond 20 parts is left out. It never ends a connection. The protocol has room for 32 by now, but pages from before end the connection if there are more than 20.
- **What a browser does not know** it leaves out, and draws plain clothes there, as where nothing is
  worn. They follow from the character's name, by a rule in the content. So do skin and hair, until the player has
  chosen them. [ADR 0011](0011-look-choices.md) says how, and uses the numbers that the protocol sets aside in the figure.
- **Bodies.** The browser takes the body from `animation`, as before, until the player has chosen one by [ADR 0011](0011-look-choices.md). There are a man and a woman, for humans and half-elves.
  Dwarves and thelra keep their old pictures until they have bodies, and their figures are told all the same.
- **Creatures and townspeople** have no figure. What they carry stays unknown, as before. Clothes for guards can use the
  same field later, but must not show what one can win from them.

**The own character** has a figure in the same form, so the browser needs one way to draw people. It thereby shows its
player what others see. This is new: whoever puts on an item that is not identified learns that it is magical, and
whether it is fire, cold or lightning. The list of items still does not say so. The server already tells a player's own character like everybody in sight, so this needs no message of its own.

### Conditions

Beside the figure, the server tells which conditions a player or creature has, as a list of at most 16 kinds: weakness, poison, disease, sleep,
confusion, paralysis, slowness, fear, blindness. A browser ignores a kind that it does not know. Nothing else is told: not from whom, how strong, or how long. The own effects are told in full, as before.

Only weakness and poison exist today. Each other kind is told from the day on which the game has it. Being slow from a heavy load is
no condition. That somebody is invisible is never told as a condition.

### When it is told

| | |
| --- | --- |
| Somebody comes into sight | Figure and conditions come with all else about them |
| Gear, dyes or the chosen look change | The whole new figure, at most once a second for each character. What changes in between is told together afterwards. The player's own comes at once |
| Conditions change | The whole new list, in the same tick. At most 200 in one update, as with health; the rest follow in the next |

- A player gets at most 8 changed figures of others a tick. Those that wait longest come first. So 100 people who keep
  changing clothes cannot fill the connections of others.
- Nothing is told if the new figure equals the old one, for example after changing one ring for another without magic. A message would show that something was done.
- The figure is worked out when gear changes, not for each who sees it.

**Protocol.** One new feature, `FEATURE_FIGURES`. It needs `FEATURE_ITEMS`. A page without it gets exactly what it gets today, and
still plays. The server offers it only if its world has looks. New are fields in `Thing` for figure and conditions, and two lists in `Sight` for changes
of only one of them, as there is one for health. All take numbers that nobody has set aside. The rules in `spec/play.md` that nothing is told of what others wear and of their effects become the rules here, and both implementations refuse to
write figures beyond the limits.

### What it costs

Worked out and measured on 2026-12-25 with messages of this form, not yet in the server:

| | Bytes | Time to write |
| --- | --- | --- |
| Somebody new in sight, today | 67 | 0.2 µs |
| The same with 10 parts of 3 colours | 360 | 0.9 µs |
| With 20 parts of the longest names and 4 colours | 1,381 | |
| One changed figure of 10 parts | 295 | 1.4 µs |

- **500 people in one place.** Whoever arrives gets about 180 KB instead of 34 KB, once. If all 500 arrive together, for example after a restart, the server sends about 90 MB
  instead of 17 MB, as fast as the lines take it. Writing it takes about 0.2 s of processor time, spread over the connections and not in the tick.
- **All of them changing clothes** all the time cost each player 2.4 KB a tick, or 47 KB a second, with the limit of 8.
- **A new limit is needed.** Today one update can have 200 newcomers. With figures these could be 276 KB, but a message may have 64 KiB,
  and only 256 KiB may wait for a player. So newcomers, items on the ground, changed figures and who sits down share 32 KiB in one update, by their real size, and the rest
  follow in the next ticks. All else in `Sight` needs less than 24 KiB with the limits it has. 500 people of 360 bytes then take 6 ticks, 0.3 seconds.
- **Slow connections.** Once 64 KiB wait for a player, the server holds back new players, items on the ground and changed figures until less waits. So a
  crowd appears more slowly there, instead of ending the connection again and again. Creatures are not held back for a slow connection, because they have no figure and can attack. They come before
  the players in each update, and count towards the 32 KiB.
- **In the tick**, each pair that sees each other costs one more comparison of two numbers. G3 measures it as before, 500 players in one place and all with
  full gear, with and without changing it. The goal stays 99 of 100 ticks below 10 ms.

### Dyes

- The world has a table of dyes with names and colours. Adding one is a change of content only.
- A dyed item keeps the **names** of its dyes in up to four named fields, `dye.1` to `dye.4`. The number counts the different colours of the
  item's look, in the order in which they first come. So one dye for the metal of plate mail colours chest and shoulders alike.
- Once there are dyed items, a look in the content may get other colours, but which of its areas have the same one must not change, or old items would be dyed in other
  places. The content's check watches over it from G5 on.
- A missing or unknown dye means the colour of the look, and is kept. So does one with a number that the look does not have.
- Items with different dyes are not equal and do not form one stack. So that a player knows why, each item in a list, a chest, a shop or a talk
  names its dyes. That is true of items that are not identified, too, because dyes can be seen. G2 adds the field, which
  belongs to `FEATURE_FIGURES`. An item on the ground has its ordinary picture, so its dyes show when one opens what lies there.
- Barter never takes a dyed item, as it takes no magical one.
- Until dyes can be found (G5), nothing has any. G3 already reads and shows them.

How players find, make and use dyes, what one costs, and what can be dyed is in [ADR 0009](0009-dyes.md).

### Saving and upgrades

The figure is never saved. It is worked out from the worn items, and later from what the player [chose](0011-look-choices.md#saving), when a character comes into the world. So characters made before need no
change, and neither does the database: an item's dyes fit into its named fields, which older servers keep. Going back to an older server
loses nothing. G3 tests this with a dyed item.

### What a changed page could conclude

- **That somebody wears a special item, and at times which.** In the converted world 157 different looks show 220 pictures of items; 55 more pictures show nothing. 21 of the looks belong to
  special items alone, 43 items in all. For 14 of these the look tells exactly which one it is, such as Drula's Gloves. The owner decided that they may show.
- **Which ordinary item somebody wears, for many.** The server never sends a name, but for 127 of the 157 looks only one picture comes into question, and the
  content is public. 94 ordinary items have a look of their own, such as crystal mail.
- **What the content says about a recognised item**: its name, its usual numbers, and the level that it needs. So the character has at least
  this level. What differs from the usual stays unknown.
- **That somebody died** within the last 5 minutes of playing, from the weakness.
- **That an item was just identified**, when its look changes. Nothing shows by whom.
- **That something not identified is worth identifying**, by wearing it. Prices of traders do not change with that.
- **Not:** whether a gleam is good or bad. Items with a curse can gleam or not, as others do.

Tests hold this up: over every item of the world, the figure must be the same for any quality, condition, curse, level and name, and for any strength of
enchantment but none. And the part of an item that is not identified must be that of its plain kind but for its magic. The check in the content lists the looks that only special items have, so that a new one is noticed.

**As built in G3.** What the text above leaves open:

- **The world** has the looks in one definition, `item_looks`, with the colours by name and the parts by picture. The server does not start with one
  that it could not tell browsers in full. An empty colour name is as the picture has it. In a world without the definition the feature is not offered.
- **One second between two looks** counts for the character and not for each who sees it. So everybody who comes sees the same look as the others.
  Whoever changes something and back within that second shows nothing.
- **Conditions of the player's own character** come with the others, beside the full effects.
- **The limits** of 32 KiB and for slow connections are for pages with `FEATURE_FIGURES`. Who sits down counts for all who are told of it. All others get what they got before, but creatures come before
  players for them, too. The size that the server counts is the largest that somebody or something can have with these names.
- **The magic** is not in the world. The server works it out by the rule above, for each item as it is.
- **Three more looks** than counted above belong to special things alone: Yendor's amulet, a wizard's cloak and an ankh shield, which lie at single places.
  G1 found them, so the content's list has 24.
- **Items on the ground that change** are held back for a slow connection like new ones. That they are gone is told at once.
- **Telling of others is shared**, as finding who sees whom has been since S1: up to four goroutines each work for one player at a time,
  read the world, and change only what is that player's own. The loop waits for them and does all the rest itself, in the old order. What
  players are told does not depend on it.
- **What an item does and how it looks** is worked out once for each kind of item, and a figure is written once for all who see it.

**Measured** on 2026-12-25 as in S4, `main` and this in turns, other programs below 4 cores. "Dressed" are 500 players on one spot who
wear what a new character can. When they change clothes, each does so twice a second.

| 500 players, three runs of 20 s each | Before G3: half within, 99 of 100 within | With figures |
| --- | --- | --- |
| All on one spot (`-crowd`) | 6.1–6.3 ms, 8.1, 8.6 and 40.4 ms | 4.4 ms, 5.5–5.8 ms |
| The same, dressed (`-gear`) | | 5.0–5.1 ms, 6.5, 6.5 and 8.8 ms |
| The same, changing clothes (`-dress`) | | 5.5–5.7 ms, 6.9–7.3 ms |
| Fights (`-fights`) | 3.8–3.9 ms, 4.8–5.9 ms | 3.8 ms, 4.9–5.4 ms |

- No run was left out. The 40.4 ms are from one run of `main` with two ticks above 50 ms. Its cause is not known.
- Changing clothes sends 234 kB/s to each player instead of 186 kB/s.
- Before the telling was shared, 99 of 100 ticks took 10.8 to 13.2 ms while everybody changed clothes, and up to 10.3 ms dressed.

## Talking, trade and quests

### Talking

What people say is data. The interface files of `atrinik/content` become **dialogue**
definitions: what is said, the answers, when each is offered, and what it does. The server
works through them and sends the finished text with the answers that this player may give
now. The browser sends the number of the text and of the answer, so that a second click
never answers the next text.

- The 83 files mostly use the same few things: answers, conditions on quests, items,
  factions and gender, and effects such as giving, taking, starting and completing a quest,
  or sending somewhere. Each becomes a named condition or effect in Go, not an expression
  language.
- Some use more: code inside "Lost Memories", about 35 talks that wait for a typed word, and
  single effects such as casting. Step 3 needs none of these. C1 lists them for step 4, and
  the message for an answer keeps room for a typed one.
- What only Python said today (merchants, bartenders, bank, temple, smith) becomes a
  **service**.
- One can talk within 3 tiles in line of sight. Walking away closes the window.

### Trade and services

One window for all of them. A character in the world has a list of **offers**, and each is:

| Part | Examples |
| --- | --- |
| What you get | An item, a spell, a service such as ending weakness, healing or identifying |
| What it costs | Money, items, or both. So barter is an offer like any other |
| How many there are | Unlimited, or a stock that fills up again |
| When it is offered | The same conditions as in dialogue |

Merchants also say which groups of items they buy, and at what part of the value. The window
then shows what they would take from the player's inventory.

Every offer has a number of its own that always means the same thing at the same place. Accepting an offer names this
number, how many, and the price for one that the player was shown. If the price has changed since, or there are not so many left, nothing is
bought and the new price or stock is sent. A purchase happens completely or not at all. A bank or an
auction adds its own parts to this window in step 4, without a second way to pay.

**The walk-in shops go.** The world has 149 goods for sale on floors, in 11 chunks of the
map. In Brynknot 41 lie in a sealed room beside the smith that one enters and leaves only
over its two mats. Elsewhere another 225 floor tiles name a treasure list from which their
goods are made. The converter puts the goods into the offers of the merchant, the treasure
lists as a stock that is made anew from time to time, and leaves out mats and goods. A list
by hand says which merchant gets which shop. It also shows shops without one, which the
owner gives to someone. The empty rooms are changed later in the editor.

**As built in S6.** What the text above leaves open:

*The window*

- It opens with a talk or an answer, and closes when the player walks more than 3 tiles away, loses sight of the trader, dies (also right there), or the trader is gone. The trader stays there meanwhile.
  Ending the talk leaves it open, and the other way round.
- What a trader has to say about a purchase, a refusal or a sale is heard by the player alone. Most say nothing, as the world has no words for them.
- An offer with a condition is not told while the condition does not hold. Accepting it then gets the same refusal as a number that was never given out.
- Spells are shown to pages that can show fights. Those that do not work here yet cannot be bought.

*Goods*

- The stock belongs to the trade and not to the creature, so killing a trader brings no new goods. It is not saved: a new start of the server fills it.
- What is always offered keeps its number for the whole visit. What is made at random is new after each refill, for everybody at once, also if somebody is looking.
  Goods that are cursed or worth nothing are left out, and equal ones are put together. Sold out goods stay in the list with 0.
- What players sell is gone. No trader sells it again.

*Prices*

- The rules for the value of an item are those of the [world](https://github.com/atrinik/content/blob/main/docs/WORLD_TRADE.md). They also count for what `Examine` says.
- Four pictures and names stand for goods of several plain prices, such as two bottles for 40 and 2,800 copper. While these are not identified, all are worth
  what the cheapest is, because the price would tell them apart.
- A trader who wants an item for a price of its own pays that for one that looks like it. Known curses are never bought.
- Nothing worn, no bag in use, no quest item and nothing that has to stay with its owner is sold or taken as payment.

*Services*

- If the player can see that a service would do nothing, it is refused and costs nothing. The exception is removing curses: if something carried is not
  identified, it is always done and paid for, because the refusal would tell that nothing is cursed.
- It takes curses from everything carried, as its text says. What is cursed for good only comes off, and stays cursed.
- Feeding only helps characters that were hungry before nobody got hungry any more.
- Talking to anybody who ends weakness sets the place to wake up, and says so when it is a new one. The world has no beds that could do it.

*In the converted world* 72 characters trade. 66 do so with everybody, and five after their quest: Gwenty, Farmer Maggot, Lairwenn, Crimdon Crazymix and Frevia. Only the
priest Brelend Lee stays silent, because the world marks everything they say first as incomplete. Nothing that can be bought brings more
than it costs anywhere. One flower brings the same: Frevia sells it for 15 silver, and Crimdon Crazymix buys it for that.

### Quests

A **quest** has parts; each has a text, what is needed (items, creatures beaten, a place
reached), and what follows. The state of each part is saved with the character under the
names that the quest has in Classic. The journal in the browser lists running and finished
quests.

- A quest item is found only by those who need it and don't have it yet. Everyone with a
  share in the fight finds their own, so nobody waits for the next treant.
- Quest items cannot be sold, given away or taken by others. Whether one can be dropped is
  written in the world. Loot such as the stick vanishes then and can be found again. What a
  talk gives only once, such as Sam's barrel, cannot be dropped. C1 lists quest items from a
  talk that could be lost.
- Reward and end of a part happen in the same tick and are saved together, so a reward
  cannot be had twice.

**As built in S5.** What the text above leaves open:

*Talks*

- The rules are in `internal/story`: each condition and effect once, for triggers (S9) and scripts as well. All steps of an answer are worked
  out first, on copies. If one of them cannot be done, nothing happens, and the player reads that it is not possible.
- What the server cannot do yet is refused in the same way, and the [README](../README.md#talks-and-quests) lists it. In the converted world 165
  can talk, and 70 of them say nothing until S6, nearly all because they trade.
- If a condition cannot be decided yet, the talk is refused. It never counts as no, because the player would then hear something
  wrong. But if another condition beside it already says no, it does not matter.
- Whoever is talked to stands still and turns to the player. Everybody can talk to them at the same time, each on their own.
- An answer that sends the player away may go on there, without anybody near.
- What is said aloud reaches those who see the speaker. However many ask, the others hear it at most once a second.
- Typed words are never understood, and the refusal is the same whether somebody waits for one or not. Asking for words is not shown either.
- A place to wake up is set only by talks that send the player somewhere and say so. Priests came with S6.

*Quests*

- A quest is saved under its name in Classic, with the state of each part and the number of creatures beaten. What the world does not know any more is
  kept, and not shown.
- A quest item is found by those who still miss it: in a chest at any time, and in what a creature leaves only by
  those who had a share in the fight. It counts as identified, with the picture that the world gives it.
- When several are needed, one and the same chest gives a player the next one after an hour. That is not saved.
- A beaten creature counts for everybody who had a share and is there at the end.
- Dropped quest items vanish and can be found again. If a quest lets the player keep them, they become ordinary items at its end.
- Things that each player finds only once are remembered as a finished quest without parts. The journal does not show those.
- When a quest can be done again, it leaves the journal as soon as its time is over and somebody talks about it. The converted world has one such quest, which pays 5 silver
  every 5 minutes at most. So there is no further limit, and Classic's quest points are not taken over.
- The end of a part, a new part and a found item save early, like a new level.

**Measured** on 2026-12-24 as in S4: 500 players, three runs of 20 seconds of each kind, other programs below 4 cores. One more run
of the crowd before S5 is left out by that rule.

| 500 players | Before S5: half within, 99 of 100 within | Now |
| --- | --- | --- |
| Spread out, walking | 3.8–3.9 ms, 6.6–6.7 ms | 3.7–4.0 ms, 6.2–7.0 ms |
| All in one place (`-crowd`) | 6.3–6.7 ms, 9.7–11.5 ms | 6.1–6.3 ms, 8.2–8.8 ms |
| Standing where creatures appear, and fighting (`-fights`) | | 3.9–4.1 ms, 5.4–5.9 ms |
| Spread out, and 100 of them talking twice a second (`-talks`) | | 4.7–4.8 ms, 8.3–8.8 ms |

- Now 99 of 100 ticks stay below 10 ms in every run, and the longest took 12.2 ms. Before S5 one run of the crowd missed it.
- While 100 players talked, the server sent about 2,300 speeches in 20 seconds and refused about 1,270 of 3,770 requests. The players
  choose at random, also what is not built yet.

**Measured for S6** on 2026-12-25 on the same desktop computer, with saving, in the converted world. The server before S6 and the
one with it, mostly in turns:

| 500 players, three runs of 20 s each | Before S6: half within, 99 of 100 within | With trade |
| --- | --- | --- |
| Walking around | 3.7–3.9 ms, 6.4–8.6 ms | 3.7–5.1 ms, 6.2, 6.9 and 15.7 ms |
| All on one spot (`-crowd`) | 6.0–6.2 ms, 8.1–8.4 ms | 6.0–6.2 ms, 7.7–8.6 ms |
| Spread out, and 100 of them buying or selling twice a second (`-trades`) | | 5.1 ms, 8.3–8.9 ms |

- 99 of 100 ticks stay below 10 ms in all runs but one. That one was probably disturbed: another program loaded a language model at about
  that time, and saving and copying, which S6 does not change, took many times longer in it too. It counts all the same, because the
  rule from before the runs is only that other programs use fewer than 4 processor cores.
- One more walking run with trade does not count by that rule. It had 5.0 ms and 9.8 ms.
- Before S6 no tick took more than 10 ms. With trade 11 did in the nine runs, 6 of them in the disturbed one. The longest took 26.4 ms
  there and 17.0 ms elsewhere.
- Three of the runs before S6 are from about an hour earlier, with the same program. A trading run from then, with an earlier build of
  this change, had 9.4 ms.
- In 20 seconds the 100 players asked about 1,635 times to buy or sell, and the server sent about 2,140 messages about trade windows.

### Triggers

**As built in S9.** `docs/WORLD_TRIGGERS.md` in `atrinik/content` says what the data means. What it leaves open:

- `internal/story` has the triggers beside the talks, and both use the same conditions and effects. All conditions of a case are looked at before its
  first step, and if one step is not possible, none is done.
- A world with a trigger, a condition or an effect that the server does not know does not load. The same goes for a name that no thing has, for two triggers for
  one item, and for what makes no sense, such as a condition about a speaker where nobody speaks.
- **Reaching a place** is looked up in each step that leads to another tile, and after an exit has taken a player there. Logging in, waking
  up, being pushed aside, or being sent there by a talk or another trigger does not count.
- **Using an item** goes by its definition, wherever it comes from. Used on a tile, this has to be one of the next ones or within reach,
  with nothing in between. Used by itself, everything counts that is as close as the trigger says and in line of sight. The
  player's own tile never counts, and neither does a thing in a hidden room that the player has not found.
- An item can only be used on things of the ground and on walls, because these never go away.
- **Picking up** starts something only where the world has put the thing. Dropped again, it is like any other.
- **What stays for others** is counted for each player and pile, and is there again when the player comes back to the plane or logs in. So
  the count is not saved, a restart loses nothing, and no quest gets stuck. To keep anybody from collecting without end, the world has to let such
  things vanish when they are dropped, or it does not load. Such a trigger also
  gives nothing besides, and no trigger for picking up can be on money. What the loading does not see: such a thing must be no lamp that burns out, and
  no quest item that players may keep at the end. What somebody else drops there never joins them.
- **Nobody is told** where places are that start something, nor the name of a trigger. If nothing comes of using an item, the answer is the same for every reason.
- **Where new characters begin** is a setting, `-start`. Since W8 it is the ship at the island unless it says something else, and Brynknot in a world without
  the island. It is known while the world loads, because whatever nobody can get to counts as a hidden room. If new characters begin in Brynknot, that is the whole island. A new character also wakes up there until a talk or a priest
  sets another place. Characters who have been somewhere are not touched.
- People who can be talked to are there as soon as the server runs. Before, it took them up to 40 seconds.
- Not built: the voices on the ship, which are signs that speak by themselves, and the chests with scripts.

## Saving

**What is saved with a character:** look, name, place and safe place, health, mana,
experience by skill, money, items worn and carried, bags, spells, quests, hidden rooms
found, weakness and other effects with the time left. **Not saved in step 3:** creatures,
corpses, dropped items, opened chests and doors. After a restart the area is as new.

**How.** Everything goes into the SQLite database that already holds accounts and
characters.

1. Every 10 seconds the game copies all characters that changed, **all as of the same
   tick**. A purchase, a quest part, a new level and a goodbye ask for an earlier copy, but
   there is at most one a second.
2. A writer of its own puts that copy into one transaction. The game does not wait for it.
   Each copy holds all that is not saved yet, and at most one waits, so a newer one simply
   takes its place. A character counts as saved only when the transaction is through.
   Copying must not cost the tick much, so what did not change, such as most of the items,
   is shared with the last copy.
3. **A character that has left stays in memory until its last state is saved.** Who enters
   it again gets it from there, never an older one from the database. Otherwise somebody
   could drop a sword for a friend, leave, and come back with the sword while the disk is
   slow.
4. An orderly stop writes everything before the program ends.

After a crash everybody is back at the same earlier moment, at most 10 seconds ago as long
as saving works. That is why the copy has one tick for all: if one player drops a sword and
another takes it, either both know or neither. Nothing can be doubled; at worst, something
just dropped is gone.

If writing fails, the server tries again and reports itself as unhealthy. After 60 seconds
without success it lets nobody new in, says so to those who play, and goes on trying.

- The database gets a new version. The server copies the old file before it changes it, and
  an older server refuses the new one, as today.
- `atrinik-server backup FILE` makes a complete copy while the server runs.
- Only one server can use the database at a time. Another one would save the same characters.
- If the world no longer has the definition of a saved item, the item is kept, shown as
  unusable, and reported to the operator. Nothing is deleted.

**As built in S2.** Each character has six parts: itself (place, facing, safe place, health, mana, food,
money, hidden rooms), skills, spells, items, quests and effects. Each part is one row with a JSON document,
and only changed parts are written. All of the first table of [what a Classic character
holds](https://github.com/atrinik/content/blob/main/docs/CLASSIC_CHARACTERS.md) has a place, with
named extra fields for what comes later. Names that the world does not know are kept and never refused. Whoever adds a
field raises the version of the database, because an older server would otherwise lose it.

A hidden room is saved as its first tile, because its number changes with the world. The game makes a copy every
10 seconds and also in each tick in which somebody comes, goes or loses the connection. The
copies cost little; the writer is what is limited to one transaction a second.

**Measured** on 2026-12-24 on a desktop computer with its disk, in the converted world. The computer was busier during
the runs before, so the table shows only that saving does not slow the ticks:

| 500 players, three runs of 20 s each | Ticks before: half within, 99 of 100 within | With saving |
| --- | --- | --- |
| Walking around | 3.8 ms, 6.4 to 9.1 ms | 3.4 ms, 5.9 to 7.3 ms |
| All on one spot | 6.1 to 6.4 ms, 8.4 to 10.5 ms | 5.4 ms, 7.3 to 7.4 ms |

Copying all 500 took at most 0.2 ms of a tick, and writing them at most 66 ms beside the ticks. No connection was lost.

### Classic characters

The import comes with the switch in step 5. For it to be possible, these rules hold from now
on:

- **The same names.** Definitions, skills, spells, quests and parts keep the names that the
  converter gives them, and it takes them from Classic. A renamed or removed one needs an
  entry in a list of old names.
- **The same levels.** Total experience means the same level as in Classic.
- **Room for everything.** The first PRs include a list of all that a Classic character
  holds. The form in which items are saved must have a place for each entry, or the list
  says why it is dropped.
- **Old containers** become bags where they fit, and what they held goes into the groups.
  Key rings go. If somebody has more than 1,000 stacks, they keep them and can only not pick
  up more.
- **Old places** are found with `classic-maps.json`, which the converter already writes.
- **Two programs.** One in `atrinik/content`, beside the converter, reads Classic's files
  and writes a documented form. Another command here reads that form. So no GPL code comes
  in here, and whoever reads Classic's files does not write this server.
- **Passwords.** Stored passwords name their method, as 0006 says. Whether Classic's method
  can be checked here is a question for the list above. If not, everyone gets a way to set a
  new password.
- The import stops at what it does not know and says so, like the converter. It works on
  copies, on the operator's computer. No real character is ever part of a test, a log or a
  pull request.

Characters made on test servers before the switch are not promised to survive it.

## Messages

All are additions to `atrinik.play.v1alpha1`. Each group is a feature. Only the first is
required, so a page that does not know the others still walks around.

| Feature | From the browser | From the server |
| --- | --- | --- |
| Characters | Register, make a character, enter with one, leave | The list of characters, looks to choose from, refusals |
| Items | Pick up, drop, wear, take off, bag into a slot, use, also on something in the world, ask for details, open and close | What the character carries and wears, then only changes; details; contents of an open chest or corpse |
| Fighting | Target, attack on or off, shoot, cast | The own state (health, mana, experience, levels, money, weight, effects); health of others; what happened in a fight |
| Talking | Talk to, answer, close | Text and answers; the journal |
| Trade | Accept an offer, sell, close | Offers and what the merchant takes |
| Resting | Sit down, stand up | Who in sight sits, and since when |
| Figures | | What people in sight wear, as parts and colours; conditions of players and creatures |

- Every request has a number. A refusal names it and gives a reason from a list, never a
  finished sentence.
- Items and creatures are named by the numbers of this connection, as before.
- The speed of a character can change while it plays. The message says from which step on,
  so that the browser foresees with the right one.
- What a character carries, what is in a chest and what a merchant offers or takes come in
  as many messages as needed, each at most 64 KiB, with a mark on the last. The next one is
  sent only when the one before has gone out, so even the largest imported inventory never
  fills the 256 KiB that may wait.
- Limits: 1,000 stacks to pick up more, 16 answers, 4 KiB for a text. Requests share the 20
  messages a second that 0006 allows.

## What a player can learn

Someone with a changed client can see everything the server has sent.

| They could learn | They cannot learn |
| --- | --- |
| Of a creature in sight: look, name, health in steps of 5 %, whether it is easy or deadly for them, its conditions. From that and their own hits, roughly its health | Its level, protections, what it carries, whom it is after |
| Of a player in sight: look, name, health in steps of 5 %, conditions, whether and since when they sit, how worn gear and its dyes look, and that it is magical, by fire, cold or lightning if it does such harm | Login name, exact level, money, quests; what they carry, and of what they wear quality, strength and curses; how long a condition still lasts and whose work it is |
| Which item somebody wears, if its look is like no other, and with it what the public content says: its name, its usual numbers, and the least level of whoever wears it. Of a special item only once it is identified | Which one it is where several look the same, and how it differs from the usual |
| How much they hit for, and what hits them | How much others hit for |
| That there is a corpse, and whether it opens for them | What is in it before it is open, and who else may open it |
| The answers they can give now | Answers that are hidden from them, and why |
| Quests they have started | That there are others |
| That an item is not identified, and the price of its plain kind, or of the cheapest that looks the same | Its curse or real value, nor its magic before it is worn. What is worn shows that it is magical, and flames, frost or sparks |
| That a chest is there | That it is locked or trapped before they try it |
| | Where creatures appear, how often, and with what chance |

As before, a refusal never says that something exists that the player cannot see. The one
exception is making a character: a name that is taken is refused, at most five times a
minute. The random source is never told, and its seed is new at each start.

## What goes where

| Repository | Gets |
| --- | --- |
| `tilewright-world` | Nothing new. `go/nav` and its JavaScript twin are used from v0.42.0. Ways over stairs and for large crowds wait until something needs them |
| `atrinik/protocol` | The messages |
| `atrinik/content` | The converter writes dialogue, quests, services, bags, groups and levels as definitions. It adds what Classic keeps in its program and not in its content: the values of spells, the table of levels and the colours of creatures. The looks of worn items and the table of dyes, from `figures/looks.json` |
| `atrinik/server` | Everything that is decided |
| `atrinik/web-client` | The windows. Those for inventory, talking and fighting exist for Classic; they move behind the interface that both protocols share. The trade window is new |
| `atrinik/playtester` | The new protocol and the pack, in its own design |

The world conversion belongs to its own session, and its rows below are its stage 4 with
additions. Until the switch in step 1 all of it stays in the converter, and nothing is
written into the converted world by hand.

Code here and in the web client is written without reading Classic's. Sources are its
documents, `web-client/docs/wire`, the content's documents, and what can be observed by
playing.

## Order of the work

Each line is one small PR and ends in something to try. A line can start when those in
"After" are merged. Lines that do not wait for each other can be made at the same time.

| | Repository | What | After | Try it |
| --- | --- | --- | --- | --- |
| **S1** | `server` | Definitions are read; creatures appear, wander, notice, follow and give up. Until C3 is there, a creature without a fixed level has the difficulty of the place | | Rats run after the command-line client in the sewers |
| **P1** | `protocol` | Characters: register, list, make, enter, leave, refusals; the changed login. It also sets aside numbers for the other rows, so that they do not collide | | The command of step 2 writes and reads them |
| **C1** | `content` | Dialogue and quests become definitions | | A command prints Melanye's talk and quest; the report lists what is left |
| **C2** | `content` | The list of all that a Classic character holds. A document only | | Read it |
| C3 | `content` | Groups, bags, levels, colours, values of spells | | The report shows every item in a group |
| W1 | `web-client` | Creatures are drawn with their pictures and walk | S1, `web-client` 56 | **Rats run after you in the browser** |
| S2 | `server` | Invite codes, several characters, names, looks; saving place and hidden rooms; backup | P1, C2 | Make a character with the command-line client, restart the server, stand where you were |
| P2 | `protocol` | Items | P1 | As P1 |
| P3 | `protocol` | Fighting and spells, the own state, change of speed | P1 | As P1 |
| P4 | `protocol` | Talking, journal, trade | P1 | As P1 |
| W2 | `web-client` | Register, choose and make a character; names above heads | S2, step 2's row 8 | **A friend joins with a code** |
| C4 | `content` | Services and offers; walk-in shops are taken apart | C1, C3 | A command prints what the smith offers |
| S3 | `server` | Items: on the ground, carried, worn, bags, weight, chests; saved | S2, P2, C3 | The command-line client carries something over a restart |
| W3 | `web-client` | Inventory with groups, bags and weight | W2, S3 | Pick up, wear, drop |
| S4 | `server` | Fighting, experience, loot, death and weakness | S1, S3, P3 | The command-line client beats a rat, and a rat beats it |
| W4 | `web-client` | Target, health, fights, corpses | W1, W3, S4 | **Two people fight in the sewers together** |
| S5 | `server` | Dialogue and quests | S4, P4, C1 | Melanye's quest from beginning to end, by command line |
| W5 | `web-client` | Talking and journal | W4, S5 | **The quest in the browser** |
| S6 | `server` | Trade and services | S5, C4 | Buy a sword, sell a rat's loot |
| W6 | `web-client` | The trade window | W5, S6 | The same in the browser, and the priest |
| S7 | `server` | Bows, thrown weapons and the three spells | S6 | Learn magic bullet and shoot a rat |
| W7 | `web-client` | Spells, shots, quick slots | W6, S7 | The same in the browser |
| G1 | `content` | The converter writes the looks of worn items and the table of colours into the world, and lists looks that only special items have | [`content` 325](https://github.com/atrinik/content/pull/325) | The report shows for each item that can be worn its look, or that it has none on purpose |
| G2 | `protocol` | Figures, conditions, the dyes of an item | This design | As P1 |
| G3 | `server` | What [others see](#what-others-see): worn gear, its magic, dyes, conditions | S7, G1, G2 | Two command-line clients see each other's gear, and a poisoned rat |
| G4 | `web-client` | People in what they wear, magic on it, conditions | W7, G3, and the change of `web-client` that draws the new people in their own gear, which is planned beside this step | **A friend sees your new cloak** |
| S8 | `server` | Tuning against Classic, the way to the dangers in the sewers, and 500 players among creatures | W7, G3, step 2's row 10 | A table of fights in both games. **A new character plays Brynknot from beginning to end** |
| C5 | `content` | The island's scripts become triggers in the data | C1 | The report lists none of them any more |
| S9 | `server` | Triggers: reach a place, use an item on something, pick up. Each condition and effect exists once in Go, so that the scripts of [ADR 0008](0008-starlark-scripts.md) can use it too. A setting says where new characters start; it stays Brynknot | S8, C5 | The island's quest by command line |
| W8 | `web-client`, `server` | Use an item on something in the world. Then new characters start on the island | S9 | **From waking up on the boat to Melanye's thanks** |
| T1 | `playtester` | The new protocol; its own design first | S8 | The playtester does the same alone, the island as soon as it is there |

**G1 to G4 fit in beside W7.** G1 waits only for the list of looks in the content, and G2 for nothing. G3 changes the same game loop as S8 and
comes before it, so that S8 measures 500 players with their gear. G4 changes the same files as W7 and as the work that draws the new people, and comes after both. S8
does not wait for it. G5, finding and making dyes, comes after S8. Its design and rows are in [ADR 0009](0009-dyes.md).

**The first PRs are S1, P1, C1 and C2.** They do not wait for each other. S1 needs no new
message, because creatures already have a kind in `Sight`; W1 follows it at once. C1 and C2
share a repository but no file. C1 and C3 both change the converter and share its list of
definitions, so the later one takes in the earlier. P2 to P4 change the same files; they can
be written at the same time and are merged one after the other.

Of step 2, rows 8 (a private server for others) and 10 (simulated players) are needed where
the table says so; row 9 is not. The longest chain is P1, S2 to S7, W7, S8, S9, W8. The
`server` rows follow each other because they change the same game loop. Rules that need no
world (items and weight, a fight, quests, offers) get packages of their own, so they can be
written and tested ahead of their row.

## What is measured

| Metric | Answers |
| --- | --- |
| Tick time by part: creatures, paths, fights | Does it keep pace? |
| Creatures awake; searches, places looked at, searches that waited | Are the limits right? |
| Time to save, characters in a save, failures, age of the last one | How much could a crash cost? |
| Requests refused, by reason | Is something hard to understand, or someone trying things? |
| Fights won and lost by level, money made and spent | Is it too hard, and does money keep its worth? |

No names, texts or places are in metrics or logs.

**Step 3 keeps its pace** when 500 simulated players walk and fight around Brynknot for 30
minutes with every creature there awake, and a tick stays below 10 ms for 99 of 100, with
saving on.

## Not in step 3

Chat, parties, guilds, houses, bank, post and auctions; making dyes ([ADR 0009](0009-dyes.md)); players against players; other
quests and skills beyond what Brynknot needs; creatures of more than one tile; random
dungeons; saving what lies in the world. They belong to step 4. Choosing body, skin and hair comes earlier, by the rows of
[ADR 0011](0011-look-choices.md#what-goes-in-which-order). Scripts belong to step 4, too; their rows
in [ADR 0008](0008-starlark-scripts.md#order-of-the-work) come right after C5 and S9.

## Smaller open points

Each has a default, so none stops the work.

| Point | Default until decided |
| --- | --- |
| Do creatures block the way? | No. Judged in W1 by walking through the sewers |
| Do creatures in the dark stay unseen? (from 0006) | No. The server does not count light, so whatever is in line of sight is told, and the browser draws it dark |
| Are creatures too slow, so that everyone shoots them from afar? | Yes. Twice Classic's speed since S8 |
| May one account play two characters at once, as in Classic? | No, one |
| How weak is weakened? | A fifth less health and damage. Kept in S8 |
| Do rings and other things without a picture show their magic? | It is told, and the browser may show it at the hand. Judged in G4 |
| What does the priest cost? | Nothing up to level 5, then what the world says: 525 copper and 65 more for each level |
| How long a new player saves up for the first spell | About an hour. So it costs 4 to 6 silver in the new world since S8, and not 40 to 60 |
| Who gets a walk-in shop without a merchant? | The list in C4, shown to the owner |
| What the island says about Incuna while the boat goes to Brynknot | One changed sentence, shown to the owner in C5 |
