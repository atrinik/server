# ADR 0008: Starlark scripts

Status: design, 2026-12-24. Nothing of it is built. It continues [Play one
area](0007-play-one-area.md) and changes one sentence of [ADR
0002](0002-provenance-and-expressions.md), which did not approve Starlark.

Data stays the normal way to make dialogue, quests and things that happen in the world. A
few things need more: a loop, a calculation, or a series of steps over time. For those the
server can run small scripts in [Starlark](https://github.com/bazelbuild/starlark), a small
language that looks like Python. Scripts belong to the content and are released with it, so
a new special thing needs no release of the server.

## Decisions by the owner, 2026-12-24

| Question | Decision |
| --- | --- |
| When is it built? | Right after the island, rows C5 and S9 of 0007, as the start of step 4 |
| Who may add scripts? | Anyone, by pull request to `atrinik/content`. The owner merges |
| Licence of new scripts | MIT |

## What the old scripts do

All 138 Python files below `maps` in `atrinik/content` 2884685d0, sorted by what they do. For step
4 this is a proposal: each still gets its owner there.

| Becomes | Files | Which |
| --- | --- | --- |
| Data | 43 | Plain talk, guards with a random line, magic mouths, places that count for a quest, things found once, passphrases, levers, exits with conditions, a portal that fades away, what happens when a boss dies |
| Go | 52 | Shops, bank, post, auctions, temples, guilds, houses, jail, commands for operators, and the libraries for them |
| **Starlark** | **5** | See below |
| Dropped | 38 | 17 tests, 21 tools, jokes and trials, such as the Python console |

The three pieces of Python inside the interface files, all in "Lost Memories", are data too.

**So Classic's content alone does not need a script language.** Five special effects in Go
would do. The reason for Starlark is what comes after: with it, an author can make
something new and special without a change to the server, and the list of conditions and
effects in the data stays short.

The five, as facts for whoever writes them anew:

| Where | What happens |
| --- | --- |
| Underground City: four torches | All four burn. When the last of them is put out, a gate opens with a sound. For 3.5 seconds the torches flicker and cannot be used, then all burn again. Meanwhile a creature walks off to close the gate |
| Dark Cave: geysers | Now and then, at one to three random places. If the ground there is fire, flames spread outwards from it |
| Temple of Loki: a ladder | Whoever tries to climb it sees it jump one tile away, in about the direction they face. Only when a wall is in its way does it go back to where it began, and that time it can be climbed |
| Everlink: a magic wall's destroyer | Destroys each loose thing it passes over with a chance of one in ten, and those nearby are told |
| Greyton: the gardener of a house | Now and then picks up what lies around and puts it all in one place |

**Step 3 needs none of them.** What it needs:

| Python | Becomes | Row |
| --- | --- | --- |
| `lake_trigger`, `mushroom_cave`, `mushroom_cave_trigger`, `sam_goodberry_empty_barrel`, `sam_goodberry_saw` | Triggers in the data | C5, S9 |
| `Interface`, `QuestManager` | Dialogue and quests | C1, S5 |
| `Merchant`, `Smith`, `Tavern`, `Temple`, and `merchant`, `smith`, `bartender`, `spell_seller`, which use them | Services and offers | C4, S6 |

## Data, script or Go

A **trigger** in the data says: when this happens, look at these cases in order, and for the
first one whose conditions hold, do these things. S9 builds that.

| Use | When | Example |
| --- | --- | --- |
| Data | It can be said as "when, if, then" | Dipping the crystal into the pool changes it, if the quest is at that point |
| Starlark | It needs a loop, a calculation, a series over time, or to remember more than "already done" | The four torches |
| Go | It is a rule of the whole game; it moves money or items between players; it saves things of its own; or it happens all the time | Trade, guilds, how creatures walk |

When three scripts do the same thing, it becomes an effect in Go that data can use. A script
never decides whether somebody may do something. It can only make things happen afterwards. "You
may only take mushrooms for the quest" is a condition, so it is data. The ladder has two cases in
the data: if a tile beside it is free, climbing is refused and the script moves it to a free one;
otherwise the script puts it back and climbing is allowed.

## How a script runs

**A script is one more effect.** A trigger can say `script: bell, rung`, a file and a
function in it. So there is one list of events, not one for data and one for scripts. The trigger
also names the things in the world that the script may use, by the lasting IDs that
Tilewright gives to objects. A script contains no coordinates.

This one is invented. The trigger names a `bell` and a `gate`, and says that the script
runs when the bell is used:

```python
def rung(event):
    if recall("ringing"):
        return
    remember("ringing", True)
    strike(event, left = 3)

def strike(event, left):
    play(thing("bell"), "bell")
    if left > 1:
        after(1000, strike, left = left - 1)
        return
    use(thing("gate"))
    tell_near(thing("gate"), "gate_opens")
    remember("ringing", False)
```

**In the tick.** Scripts run one after the other on the game loop, after walking and
creatures and before players are told what changed. Nothing else changes the world
meanwhile. If a tick is full, a script waits for the next one, and the server looks at the
trigger's conditions again before it starts. For later runs, below, it does not.

**What it is given.** The event, with the player who caused it, if any, and functions to look
at the world. It sees the world as it was when the run began, also after it has asked for a
change.

**All or nothing.** Functions that change something only write it on a list. When the script has
ended without an error, the server checks the whole list and then carries it out.

- Taking, moving and making something can be impossible. These are checked first, all takings
  from one place together. If one is impossible, or the script fails, nothing of the list happens.
- Every other change simply has no effect if its thing is gone, locked or out of reach. That is no
  error.
- What a change sets off, such as another trigger, comes in the next tick and is a run of its
  own.

The changes go through the same Go code as those of data, so they are also saved
the same way.

**Over time.** A script never waits. It asks for a later run with `after`: a function of the
same file, and values for it (numbers, yes or no, short texts, things). The server
keeps this as plain data. At most 32 later runs wait for each trigger, for up to an hour.

- Each run is all or nothing for itself. A run that takes something cannot ask for a later one,
  so nobody pays now for something that never comes.
- If the series ends early, the later runs are dropped, what the trigger remembers is forgotten,
  and the things it names go back to how the world has them. It does not matter why it ends: any
  run of this trigger fails, the operator switches the script off, or a limit is reached.
- `event.player` is empty once that player has left the world, and a `tell` then reaches nobody.

**What is remembered.**

| What | Where | Until |
| --- | --- | --- |
| How far a quest is | In the quest, by its effects. The normal way | For good |
| `remember` and `recall` | With the trigger, at most 32 numbers, yes or no, or short texts | The server restarts |
| Later runs | With the trigger | The server restarts |

That fits 0007, which starts the area anew after a restart. What a player must not lose therefore
belongs in the quest, the guide says so, and the review looks for it. If a script needs to
remember something about a player that is no quest, it gets `event.player.remember`, saved with
the character under the script's name. None of the five needs it, so it is not built until one
does.

**Between scripts** there are no calls. Files can share functions with `load`, but not in a
circle. Outside its functions a file has only fixed values, so nothing runs when it is read. What
a script does can set off another trigger, in the next tick. The ninth in a row counts as failed
and is logged, so two scripts cannot keep each other going without `after`.

## Keeping the game safe

The library is [`go.starlark.net`](https://github.com/google/starlark-go). By itself it gives
a script no files, network, clock or chance. Its own README says what it cannot do: there is
no way to bound memory, and only a separate process is a reliable defence against somebody
who means harm. I tried 20 small programs against its step limit of 10,000 (version
43101ead1d42, 2026-12-21, Ryzen 9 9950X3D, one run each):

| Program | Library alone | Checked language |
| --- | --- | --- |
| Endless loop | Stopped, 0.04 ms | Refused |
| List of 60 million by `[0] * n` | 0.7 s, 915 MB | Refused |
| A pair of itself, 28 times, as a key | 2.1 s | Refused |
| The same pair, 26 times, as text | 2.9 s, 2.8 GB | Refused |
| `max(range(1000000000))` | 9.5 s | Refused |
| Slowest and largest of all 20 | 9.5 s, 2.8 GB | 0.09 ms, less than 1 MB |

`Thread.Cancel` does not help, because it only works between two steps, and one step can
take seconds. So the server accepts a smaller language, in which the cost of a step has a bound:

- Only whole numbers up to 2^53, texts of at most 256 bytes, yes or no, lists, pairs,
  dictionaries and things. No fractions: times are in milliseconds, distances in hundredths of a
  tile.
- `+`, `-`, `*`, `//` and `%` work with numbers only. Texts are never put together. What players
  read is written in the data, with places for names and numbers, and the script names it.
- Only numbers, texts, yes or no and things can be compared, printed, remembered, be keys, or be
  given to functions of the game. The one exception is `after`, which also takes a function of the
  same file.
- Dictionaries are our own, on those of Go. The library's become slow with keys chosen for that.
- `range` goes to 10,000. Of the built-in functions and methods only a short list exists. What
  goes through a list counts as many steps as the list is long.
- Not allowed: `while`, functions that call themselves, slices, and passing on arguments with
  `*`.

The server checks this when it reads the file. It replaces each operator, each access with `[ ]`
and each method by a function of its own in the parsed script before the library compiles it, so
errors still have the right line. The trial of this has about 470 lines. In 45 seconds it ran
276,000 random programs, of which 15,900 reached the step limit. The slowest took 0.7 ms, the
largest used 1.7 MB.

My first trial had five gaps: printing, `get`, numbers as keys, values outside functions, and
chosen short texts as keys. The review of this document and a second look found them. The trial
closes the first four. The last one made a run of 10,000 steps take 1.0 ms instead of 0.09 ms
with 480 such texts; our own dictionaries, which the trial does not have yet, close it, and L1
has it as program 21. So L1 starts from the list of everything the language has and allows single
parts of it, never the other way round.

| Measured with the trial | |
| --- | --- |
| A script like the four torches | 1 µs, 230 steps |
| 10,000 steps of sums, calls or lists | 0.02 to 0.08 ms |
| Reading and compiling a file | 0.06 ms |
| The library in the program | about 1 MB |
| One question to another process and back, as a comparison | 0.04 ms |

**Limits**

| Limit | Value |
| --- | --- |
| One run | 10,000 steps, 100 changes |
| All runs of a tick | 50,000 steps and 500 changes. The rest wait for the next tick, in order |
| Functions of the game | Each costs steps for the work it causes, measured when it is added. `walk` shares the limit for finding ways with the creatures of 0007 |
| Time for all scripts of a tick, changes included | Below 1 ms in 99 of 100 ticks. If L5 measures more, the limits go down |
| Waiting runs | 1,000. Then what would start a new script is refused, as if it were busy. Later runs are never refused |
| A file | 16 KiB |

**When a script fails**, the run is dropped as described. The log gets the script, line and
reason, at most once a minute for each script. The player sees nothing special. A mistake in a Go
function is caught as well while the script writes its list. While the list is carried out, it
stops the server, as [ADR 0001](0001-architecture.md) says of any mistake that could leave
something half done. An operator can switch off one script with a setting until a fix is
released.

**What remains.** These rules stop mistakes. I found no way around them, but that is no proof.
Against harm on purpose there is the review of each script. If scripts should ever run without
one, from builders inside the game or worlds from strangers, they need a process of their own.
The way a run works allows that: it gets facts and gives back a list.

## What players can learn

- **Scripts do not send anything.** They ask for changes, and players hear of these by the same
  rules of sight as of all others. What a script makes, moves or removes out of sight is not
  told.
- A text goes to the player of the event (`tell`) or to those who see a place (`tell_near`).
  There is no way to address others. A player's name in a text is shown only to those who see
  that player; others read "someone".
- What a script finds with `near` something is limited to what the event's player could see, and
  to things that are not secret. Without a player, it is limited to things in sight of that
  place. Players are never in the result.
- No function gives login names, a list of who is online, or facts about another player.
- To send a player into a hidden room counts as finding it, as 0006 says for entering one.
- Things that the trigger names may be hidden, or a secret door could not be opened. `scripts
  check` lists these triggers, so that the review looks at their texts.
- The server never sends a script, its name or its errors. But `atrinik/content` is public, so
  anyone can read the solution of a puzzle there, as today.

## Events and functions

Events are those of the triggers. S9 has three: reaching a place, using an item on
something, picking up. The first script adds a fourth: something is used or switched.

The first functions are those that the four torches need:

| Look | Change |
| --- | --- |
| `thing(name)`, `things(name)`: what the trigger names | `use(thing)`: as if somebody used it |
| `is_on(thing)` | `switch(thing, on)`, `lock(thing, locked)` |
| `recall(name)` | `remember(name, value)` |
| | `play(thing, sound)`, `tell(text)`, `tell_near(thing, text)` |
| | `walk(creature, thing)`: walk there and use it |
| | `after(milliseconds, function, values)` |

Those that S9 has as effects come with them: give, take, start or complete a part of a quest,
send to a place. Later scripts bring `random`, `near`, `move`, `make` and `remove`. Chance comes
from the server's own source, so that a test can repeat a run exactly.

**How it grows.** A function is added in the same pull request series as the first script
that needs it, never in advance. Each condition and each effect exists once in Go,
for data and scripts.

**Versions.** There are no version numbers to compare, as in 0006:

- The pack says which functions, conditions and effects it uses. This list is made by `scripts
  check`. A server that does not know one of them does not start with this pack and names it. So
  the server is updated first.
- A function never changes its meaning. A different one gets a new name.
- An old one is removed only when no script uses it, after a release that warns of it.
- `atrinik/content` pins the release of the server that it checks with, as it pins Tilewright.
- `go.starlark.net` has no version numbers either. It is pinned to a commit, and an update runs
  the 21 programs and the random ones again.

## Writing a script

- **Where.** `starlark/<area>/<name>.star` in `atrinik/content`, with an MIT licence file and a
  short guide. The build puts each file as text into the world, as a definition of the type
  `script`, and with it into the Tilewright pack. That needs no change to Tilewright. Script and
  world always fit each other that way. The compiled form is not stored, because it belongs to
  one version of the library.
- **Names are written out**, never calculated: `thing("bell")`, not `thing(x)`. So the check
  finds each thing, text, sound, item and quest that does not exist.
- **Three commands** of the server program:

| Command | What it does |
| --- | --- |
| `atrinik-server scripts check FOLDER WORLD` | Language, functions and limits, and with the world also names. Errors as `file:line:column` |
| `atrinik-server scripts test FOLDER` | Runs `<name>_test.star` beside each script in a tiny world: this happens, that much time passes, these changes are expected. The clock and chance are the test's |
| `atrinik-server -scripts FOLDER` | A private server that takes the scripts from the folder and reads them again after a change. Only on the own computer |

- `print` shows one number, text or thing in a test and in the log of such a server. Otherwise it
  does nothing. It is our own; the library's would first turn a whole list into text.
- **Help in the editor.** The server program writes a page with all functions. Files ending in
  `.star` are coloured by common editors. Whether a language server such as
  [starpls](https://github.com/withered-magic/starpls) can complete our functions is tried in L3.
- **Pull requests** in `atrinik/content` run `check` and `test`. A script without a test is
  refused.
- **Provenance.** Old Python is GPL. Whoever has read one of the five does not write its new
  script; the table above has the facts. This follows 0002 and the rule for Classic's files in
  0007.

## Other ways

| Way | Why not |
| --- | --- |
| Data only | Enough for 43 files. Loops and series over time would turn the data into a language of its own, without tests or an editor |
| Go only | Enough for the five. But each new special thing would need two releases, and its author must know the server |
| [CEL](https://github.com/google/cel-go) | Only calculates a value. It has no steps, and the conditions are short enough without it. Still allowed by 0002, not used |
| Lua ([gopher-lua](https://github.com/yuin/gopher-lua)) | Can do more than needed: endless loops, changing its own basics. Closing it down is more work than for Starlark |
| WebAssembly ([wazero](https://github.com/wazero/wazero)) | The best walls, with a real limit on memory. But authors would need a compiler, and reviewers would need to trust its output |
| A separate Go service | Its own process, release and connection, for something that takes 1 µs |
| Starlark in its own process | Safe against harm on purpose, but slower and more to operate. Kept for the case that scripts come without review |

**What would make us drop Starlark again:**

- At the end of step 4 there are fewer than ten scripts, and none was made for something new.
  Then the five become effects in Go.
- Somebody finds a program that gets past the limits, and closing the gap makes the checked
  language much larger.
- The library is no longer looked after.

This stays cheap because a script is only one kind of effect: triggers, data and saved
characters do not change if it goes.

## What changes elsewhere

| Record | Change |
| --- | --- |
| [0002](0002-provenance-and-expressions.md) | "Not approved" becomes: approved as described here |
| [0007](0007-play-one-area.md) | S9 builds conditions and effects so that scripts can use them. C5 and S9 themselves need no script |
| `AGENTS.md`, `migration/classic-behavior.json` | What they say about Starlark points here |
| [Roadmap](https://github.com/atrinik/classic/issues/684) | "Special cases are Go code" gets the scripts beside it. The owner changes that issue |

## Order of the work

Small PRs as in 0007, after its rows C5 and S9. W8 and T1 do not wait for them.

| | Repository | What | After | Try it |
| --- | --- | --- | --- | --- |
| **L1** | `server` | The checked language, its limits, `scripts check` for the language | S9 | The 21 programs and the random ones stay within the limits. A forbidden operator is reported with its line |
| L2 | `server` | Scripts as an effect of triggers, the first functions, later runs, memory, switching one off, `scripts check` for functions and names, `scripts test`, `-scripts` | L1 | The bell on a private server. A script that fails halfway changes nothing. A wrong name is reported with its line |
| L3 | `content` | The folder with licence and guide, scripts in the pack, both checks for pull requests | L2 | A pull request with a broken script turns red and names the line |
| L4 | `content` | The four torches, with tests | L3 | **Put out the last torch, and the gate opens** |
| L5 | `server` | 500 players, with a script at work in every tick | L4 | 99 of 100 ticks stay below 10 ms |

The other four follow with their areas in step 4, each with the functions it needs.

**Metrics:** runs, failures, refused runs, steps in a tick, runs that waited, time for all
scripts of a tick. Names of scripts are only in the log.

## Smaller open points

| Point | Default until decided |
| --- | --- |
| Do geysers erupt while nobody is there? | No. As with creatures, only with a player within 32 tiles |
| May dialogue start a script? | Yes, as an effect of an answer, from the first talk that needs it |
| What does a player see when a script fails? | Nothing |
| Do the numbers above suit a small computer? | Measured in L5 on one |
