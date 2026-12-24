# ADR 0007: play one area

Status: design for step 3 of the [server
roadmap](https://github.com/atrinik/classic/issues/684), 2026-12-24. Nothing of it is built
yet.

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
| Creatures for beginners | 47 rats, 18 frogs and 14 snakes, all level 1, on the first level of the sewers. A sewer plate is 7 tiles from the start |
| The next step up | Slimes and oozes, level 1, on the second level down |
| The quest's creatures | Three evil treants and three quickwoods, level 5, around 82,1643. The treant at 82,1646 has the stick. They attack only when attacked |
| Melanye, who gives the quest | In the tavern, 30,1627 |
| Goods | Conbran Strongfist, the smith, 22,1667 |
| Food and drink | Kestrei, in the tavern |
| Spells | Feldain Goodwin, 36,1659: magic bullet, minor healing, cause light wounds |
| Priest and safe place | Conuld Burch at the altar of Elathiel, 49,1638 |

A path search over this world, with doors that need no key open, found the whole way for a
round body: 27 tiles from the start to Melanye, 64 to the treants and 64 back. The town also
has the other end of everything: guards of level 60, a level 72 monster, and three oty of
level 50 in the sewers, only one level below the start. A new player can meet those by
accident, so the tuning row moves them or closes their way.

**Why Melanye's stick.** One quest, one part, and yet every piece of a quest: talking with
choices, a creature to beat, an item that only those on the quest find, bringing it back, a
reward. No script is involved. The other quests that start in Brynknot lead far away or need
creatures of a much higher level.

**Then the Deserted Island.** New characters of Classic start there, and its quest teaches
how to play in five parts. It has no fighting and no trade, and three Python scripts that
must become data: finding the lake, the mushroom cave, and filling, sawing and picking.
Those are the first general **triggers**, so the island comes last. In Classic the boat then
goes on to Incuna. Until step 4 has Incuna, it goes to the harbour of Brynknot, where Sam
Goodberry already stands.

## Characters

- **An account** is made with an invite code, a name and a password. `atrinik-server invite
  add` makes a code, for a number of accounts and days; the server stores only its hash. A
  wrong code is refused before the name is looked at, so only those with a code can find out
  which login names exist.
- **An account has up to 16 characters**, as in Classic. After login the browser shows them
  with name, look, level and place, and the player picks one or makes a new one.
- **A character** has a name and a look. Looks are Classic's: human, half-elf, dwarf and
  thelra, each male or female. They come from the world, with their attributes and starting
  clothes.
- **A character's name** is unique without regard to case, and is separate from the login
  name. It has 4 to 20 letters, digits, spaces, hyphens and apostrophes, which is Classic's
  rule, so old names fit. A list of words in the settings can be refused. Characters from
  step 2 have their login name; they get a new one at the next login.
- **What others see:** look, name, and how healthy someone is. Worn items do not change the
  look.
- A new character starts on the island once that is built, before that at the altar in
  Brynknot.

## Items

An item is a **definition** from the world, a count, and only **what differs** from the
definition: quality, condition, whether it is identified, curse, artifact, fuel, a name
given by a player. Equal items form one stack.

**Groups.** Every item belongs to one, by what it is used as. A magical sword is a weapon.

| Group | Kinds in the world |
| --- | --- |
| Weapons | Weapons, bows, ammunition, things to throw |
| Clothing | Armour, shields, helmets, gloves, boots, cloaks, bracers, girdles, trousers |
| Jewellery | Rings, amulets, talismans |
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
  and pouches fit one and help more. A second bag lightens what is left. The numbers come
  from the world, where bags of holding already count their contents as 85 to 30 %.
- Worn items keep their full weight, and so do the bags themselves.
- Over the limit a character gets slower, down to half its speed at twice the limit. Beyond
  that nothing can be picked up. Taking off a bag is always allowed.

**What one can do:** pick up, drop, wear, take off, put a bag into a slot, use (eat, drink,
read, light), and look at the details. Reach is 1.5 tiles, with nothing in between.

- Dropped items lie where the player stands, and anybody can take them. They vanish after 10
  minutes.
- Chests stay as in Classic: they open in a window and can be locked or trapped. What is
  inside is made from the world's treasure lists.
- The value of an item that is not identified is not told, nor its magic or curse. Its name
  says only what everyone sees.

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
5. Give up when the target is out of sight for 5 seconds or they are 20 tiles from their
   place. They walk back and heal.

**How they walk.** By the same movement rule as players. If the straight way is clear, they
take it. Otherwise `go/nav` finds one. It is for short ways on one level, so in step 3 no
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
up still leads nearer, and the next one goes on from there.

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
the last action is over. The player walks freely meanwhile. Whoever is attacked without a
target gets the attacker as target, as in Classic. Bows, thrown weapons and spells need a
press for each shot. All actions share one timer.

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
Classic server: seconds to beat a rat, a slime and the treant at levels 1, 3 and 5; health
lost; and experience for each. The new rules are adjusted until they are within a fifth. No
Classic code is read for that.

**Experience** goes to the skill that was used and to the character, as in Classic. The
table of levels is Classic's, up to 115, because old characters must keep their level. Where
several fought, each gets the share of the damage they did.

**Death of a creature.** It leaves a corpse with what it carried. Those who had a share may
open it, and after a minute anybody. It vanishes after 5 minutes.

**Death of a player.** The character wakes up at once at its safe place with full health. It
is weakened for 5 minutes: a fifth less health and damage. The time only counts while
playing, and dying again starts it anew. A priest takes it away for money. Talking to a
priest or using a bed sets the safe place.

**Spells** cost mana. Magic bullet and cause light wounds fly at up to 12 tiles in a line
and hit the first enemy; walls stop them. Minor healing heals the caster or a selected
player. Health and mana come back by themselves.

## Talking, trade and quests

### Talking

What people say is data. The interface files of `atrinik/content` become **dialogue**
definitions: what is said, the answers, when each is offered, and what it does. The server
works through them and sends the finished text with the answers that this player may give
now. The browser sends the number of the answer.

- The 83 files use few different things: answers, conditions on quests, items, factions and
  gender, and effects such as giving, taking, starting and completing a quest, or sending
  somewhere. Each becomes a named condition or effect in Go. There is no expression
  language, and none is needed.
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

Every list has a number. Accepting an offer names this number, the offer, and how many. If
the price or the stock has changed since, nothing is bought and the new list is sent. A
purchase happens completely or not at all. A bank or an auction adds its own parts to this
window in step 4, without a second way to pay.

**The walk-in shops go.** The world has 149 goods for sale on floors, in 11 chunks of the
map. In Brynknot 41 lie in a sealed room beside the smith that one enters and leaves only
over its two mats. The converter puts such goods into the offers of the merchant and leaves
out mats and goods. A list by hand says which merchant gets which shop. It also shows shops
without one, which the owner gives to someone. The empty rooms are changed later in the
editor.

### Quests

A **quest** has parts; each has a text, what is needed (items, creatures beaten, a place
reached), and what follows. The state of each part is saved with the character under the
names that the quest has in Classic. The journal in the browser lists running and finished
quests.

- A quest item is found only by those who need it and don't have it yet. Everyone with a
  share in the fight finds their own, so nobody waits for the next treant.
- Reward and end of a part happen in the same tick and are saved together, so a reward
  cannot be had twice.

## Saving

**What is saved with a character:** look, name, place and safe place, health, mana,
experience by skill, money, items worn and carried, bags, spells, quests, hidden rooms
found, weakness and other effects with the time left. **Not saved in step 3:** creatures,
corpses, dropped items, opened chests and doors. After a restart the area is as new.

**How.** Everything goes into the SQLite database that already holds accounts and
characters.

1. Every 10 seconds the game copies all characters that changed, **all as of the same
   tick**. It also does this after a purchase, a quest part, a new level and a goodbye.
2. A writer of its own puts that copy into one transaction. The game does not wait for it.
3. An orderly stop writes everything before the program ends.

After a crash everybody is back at the same earlier moment, at most 10 seconds ago. That is
why the copy has one tick for all: if one player drops a sword and another takes it, either
both know or neither. Nothing can be doubled; at worst, something just dropped is gone.

If writing fails, the server tries again and reports itself as unhealthy. After 60 seconds
without success it lets nobody new in, says so to those who play, and goes on trying.

- The database gets a new version. The server copies the old file before it changes it, and
  an older server refuses the new one, as today.
- `atrinik-server backup FILE` makes a complete copy while the server runs.
- If the world no longer has the definition of a saved item, the item is kept, shown as
  unusable, and reported to the operator. Nothing is deleted.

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

All are additions to `atrinik.play.v1alpha1`. Each group is a feature, so that a page which
does not know one still walks around.

| Feature | From the browser | From the server |
| --- | --- | --- |
| Characters | Register, make a character, enter with one | The list of characters, looks to choose from, refusals |
| Items | Pick up, drop, wear, take off, bag into a slot, use, ask for details, open and close | What the character carries and wears, then only changes; details; contents of an open chest or corpse |
| Fighting | Target, attack on or off, shoot, cast | The own state (health, mana, experience, levels, money, weight, effects); health of others; what happened in a fight |
| Talking | Talk to, answer, close | Text and answers; the journal |
| Trade | Accept an offer, sell, close | Offers and what the merchant takes |

- Every request has a number. A refusal names it and gives a reason from a list, never a
  finished sentence.
- Items and creatures are named by the numbers of this connection, as before.
- The speed of a character can change while it plays. The message says from which step on,
  so that the browser foresees with the right one.
- Limits: 1,000 stacks, 64 offers in a list, 16 answers, 4 KiB for a text. Requests share
  the 20 messages a second that 0006 allows.

## What a player can learn

Someone with a changed client can see everything the server has sent.

| They could learn | They cannot learn |
| --- | --- |
| Of a creature in sight: look, name, health in percent, whether it is easy or deadly for them | Its exact health, level, protections, what it carries, whom it is after |
| Of a player in sight: look, name, health in percent | Login name, level, money, items, quests |
| How much they hit for, and what hits them | How much others hit for |
| That there is a corpse, and whether it opens for them | What is in it before it is open, and who else may open it |
| The answers they can give now | Answers that are hidden from them, and why |
| Quests they have started | That there are others |
| That an item is not identified | Its magic, curse or value |
| That a chest is there | That it is locked or trapped before they try it |
| | Where creatures appear, how often, and with what chance |

As before, a refusal never says that something exists that the player cannot see. The random
source is never told, and its seed is new at each start.

## What goes where

| Repository | Gets |
| --- | --- |
| `tilewright-world` | Nothing new. `go/nav` and its JavaScript twin are used from v0.42.0. Ways over stairs and for large crowds wait until something needs them |
| `atrinik/protocol` | The messages |
| `atrinik/content` | The converter writes dialogue, quests, services, bags, groups and levels as definitions. It adds the values of spells, which Classic keeps in its program and not in its content |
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
| **S1** | `server` | Definitions are read; creatures appear, wander, notice, follow and give up | | Rats run after you in the sewers, in today's browser client |
| **P1** | `protocol` | Characters: register, list, make, enter, refusals | | The command of step 2 writes and reads them |
| **C1** | `content` | Dialogue and quests become definitions | | A command prints Melanye's talk and quest; the report lists what is left |
| **C2** | `content` | The list of all that a Classic character holds. A document only | | Read it |
| S2 | `server` | Invite codes, several characters, names, looks; saving place and hidden rooms; backup | P1, C2 | Make a character with the command-line client, restart the server, stand where you were |
| P2 | `protocol` | Items | P1 | As P1 |
| P3 | `protocol` | Fighting and spells, the own state, change of speed | P1 | As P1 |
| C3 | `content` | Groups, bags, levels, values of spells | | The report shows every item in a group |
| C4 | `content` | Services and offers; walk-in shops are taken apart | C1 | A command prints what the smith offers |
| W1 | `web-client` | Register, choose and make a character; names above heads | S2 | **A friend joins with a code** |
| S3 | `server` | Items: on the ground, carried, worn, bags, weight, chests; saved | S2, P2, C3 | The command-line client carries something over a restart |
| W2 | `web-client` | Inventory with groups, bags and weight | S3 | Pick up, wear, drop |
| S4 | `server` | Fighting, experience, loot, death and weakness | S1, S3, P3 | The command-line client beats a rat, and a rat beats it |
| W3 | `web-client` | Target, health, fights, corpses | W2, S4 | **Two people fight in the sewers together** |
| P4 | `protocol` | Talking, journal, trade | P1 | As P1 |
| S5 | `server` | Dialogue and quests | S4, P4, C1 | Melanye's quest from beginning to end, by command line |
| W4 | `web-client` | Talking and journal | W3, S5 | **The quest in the browser** |
| S6 | `server` | Trade and services | S5, C4 | Buy a sword, sell a rat's loot |
| W5 | `web-client` | The trade window | W4, S6 | The same in the browser, and the priest |
| S7 | `server` | Bows, thrown weapons and the three spells | S6 | Learn magic bullet and shoot a rat |
| W6 | `web-client` | Spells, shots, quick slots | W5, S7 | The same in the browser |
| S8 | `server` | Tuning against Classic, the level 50 creatures in the sewers, and 500 players among creatures | S7 | A table of fights in both games. **A new character plays Brynknot from beginning to end** |
| C5 | `content` | The island's scripts become triggers in the data | C1 | The report lists none of them any more |
| S9 | `server` | Triggers: reach a place, use an item on something, pick up. New characters start on the island | S8, C5 | **From waking up on the boat to Melanye's thanks** |
| T1 | `playtester` | The new protocol; its own design first | S8 | The playtester does the same alone |

**The first PRs are S1, P1, C1 and C2.** They do not wait for each other and touch four
different places. S1 needs no new message: creatures already have a kind in `Sight`.

The longest chain is P1, S2, S3, S4, S5, S6, S7, S8, S9. The `server` rows follow each other
because they change the same game loop. Rules that need no world (items and weight, a fight,
quests, offers) get packages of their own, so they can be written and tested ahead of their
row.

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

Chat, parties, guilds, houses, bank, post and auctions; players against players; other
quests and skills beyond what Brynknot needs; creatures of more than one tile; random
dungeons; saving what lies in the world. They belong to step 4.

## Smaller open points

Each has a default, so none stops the work.

| Point | Default until decided |
| --- | --- |
| Do creatures block the way? | No. Judged in S1 by walking through the sewers |
| How weak is weakened? | A fifth less health and damage. Judged in S8 |
| What does the priest cost? | Free up to level 5, then more with each level. Judged in S8 |
| How long a new player saves up for the first spell, which costs 40 to 60 silver | About an hour. Judged in S8 |
| Who gets a walk-in shop without a merchant? | The list in C4, shown to the owner |
| What the island says about Incuna while the boat goes to Brynknot | One changed sentence, shown to the owner in C5 |
