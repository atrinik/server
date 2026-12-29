# Atrinik server

This repository contains the authoritative Go server for Atrinik's agentic
next-generation reimplementation.

## Development model

The current replacement server foundation is fresh, independently authored
MIT-licensed Go code developed
primarily through Codex workflows under maintainer direction, review,
provenance controls, tests, and repository validation. It reimplements and
improves Classic behavior and project direction; it is not a mechanical C or
Python translation or a source port.

Direct human-written code contributions are welcome. “Agentic” describes the
project's primary current software-development workflow, not a requirement that
every line, commit, or contributor use an agent. See the
[replacement roadmap](https://github.com/atrinik/atrinik/issues/168) and the
[canonical project authorship statement](https://github.com/atrinik/.github/blob/main/profile/README.md#the-project).

Atrinik's art, maps, quests, lore, audio, and other game content are external
inputs. They retain their exact authors, upstream credit, licenses, and notices
in their source repositories and are not covered by this server's MIT license.

New source code in this repository is licensed under the MIT License. The
classic GPL server is maintained in the
[`server/` module of `atrinik/classic`](https://github.com/atrinik/classic/tree/main/server).
Its checked-in distribution remains GPL-2.0-or-later. Exact historical source
reuse is possible only under the temporal, sole-authorship, separability, and
destination-record requirements in the [provenance policy](PROVENANCE.md).
That source-reuse route does not permit GPL dependencies or bundles; MIT
permission applies only to the exact selected destination material recorded by
the review.

## Foundation status

The server lets players register with an invite code, make characters, walk around in the
world with them, through doors, stairs and portals, see each other and creatures, pick up, wear
and drop items, fight, talk with people, do quests, and buy and sell. Where a character stands, how it is, what it carries, what it has learnt, its quests and which hidden rooms it has
found is saved. The web client cannot show fights, talks and trade yet.
[Play one area](decisions/0007-play-one-area.md) says what comes next, on top of the
[walk-around design](decisions/0006-walk-around.md).

```text
transport/storage/content/telemetry adapters
                    |
                    v
        application/domain contracts
                    |
                    v
     deterministic single-owner kernel
```

Dependencies point inward. Network, database, generated protocol, and telemetry
types cannot enter `internal/character`, `internal/domain`, `internal/fight`, `internal/game`, `internal/items`, `internal/kernel`,
`internal/saving`, `internal/session` or `internal/story`; an architecture test enforces that rule. Mutable world state has one owner. Bounded queues carry
commands inward and immutable snapshots and committed events travel outward.

## Build and inspect

Go 1.26.12 is required.

```sh
go build ./cmd/atrinik-server
go test ./...
go run ./cmd/atrinik-server version
go run ./cmd/atrinik-server config
```

`config` prints only redacted settings. The privileged diagnostics token is
accepted exclusively through `ATRINIK_ADMIN_TOKEN`, never a command-line flag.
M1 exposes an authenticated, bounded immutable diagnostics snapshot API for the
future local console/sidecar. It does not expose a remote HTTP or profiling
endpoint.

## Try it

The world is a [Tilewright](https://github.com/seraphinastudios/tilewright-world) pack.
`tools/world_conversion` in [`atrinik/content`](https://github.com/atrinik/content) makes one
from the maps. For a first try, `internal/world/testdata/town.twpack` is a tiny made-up one.

Make an invite code, start the server, and register from a second terminal. The client asks
for the code and for a password; a script can give them as the first lines of its input.

```sh
go run ./cmd/atrinik-server invite add
go run ./cmd/atrinik-server serve -pack world.twpack
```

```sh
go run ./cmd/play-client -register -name someone
```

New characters wake up on a ship at the Deserted Island and get to Brynknot with a quest. To begin in Brynknot at once, as the examples here do, start the
server with `-start=overworld,0,36,1651`. The tiny world has no island, so there they begin in its town.

Later, leave out `-register`. The client shows your characters and the looks for a new one. Type

- `make 1 Mira` to make a character with look 1 and the name Mira;
- `name 1 Mira` to name character 1, if it has no name yet;
- `enter 1` to go into the world with character 1, and `leave` to come back to the list.

In the world it says where you are, and fetches the pieces of the world around you. Then type

- `go X Y` to walk to a tile. The client finds the way with what it was told, like a browser,
  and says how often the server corrected it. In Brynknot, `go 36 1626` leads from the street
  into the tavern, and `go 40 1624` from there up its stairs;
- `use` for the ladder or portal that you stand on, if it does not work by itself;
- `look` to see where you are and who is in sight;
- `things` and `items` to see what lies about and what you carry, each with its number, and `help` for
  what to do with them, such as `take 8`, `wear 4`, `open 3`, `put 4` and `drop 4`;
- `foes` to see whom you could fight, `fight` to go for the nearest until one of you is dead, or `attack 12` and
  `target 0` to do it by hand. `self` says how you are, and `rest` sits down and waits until you are well.
  `sit` and `stand` do only that;
- `weather` to see date and hour, and for each area around how warm it is, what falls, and how much snow and water lie there. `self` says how cold you are;
- `seen` to see what the people in sight wear, who is weak or poisoned, and who sits;
- `people` to see who can be talked to, `talk 12` to begin, `answer 1` to give an answer, `bye` to end it, and `journal` for
  your quests;
- `offers` to see what a trader has once a talk has opened the window, `buy 3 2` for two of offer 3, `sell 14 5` for five of your item 14, and
  `leaveshop`. `buy 7 1 14` pays for a service for item 14;
- `cut` to lose the connection, `back` to return without the password, and `quit`.
  After more than 30 seconds, `back` is refused and the player has to log in again.

Meanwhile the client says which other players and creatures come into sight, walk past, stop and
go, and how far away they are. Start it twice, with two accounts, to see that.

To see rats run after you in Brynknot, type `go 29 1653` and `use`, which leads down into the
sewers. A new character has nothing but bare hands and is no match for them. Go to `10 1653` instead, where a ladder leads down to big rats
of level 1 that stand alone. Wait there for half a minute, because creatures appear only after a while when the server has just started. Then `go 14 1652` and `fight`.

For a quest in Brynknot, ask Melanye in the tavern about her walking stick: `go 30 1626`, `people` and `talk`. Take friends along,
because the treant that has it is far stronger than a new character. Everybody who strikes it finds a stick of their own.

Like a browser it takes WebTransport if that works. `-way websocket` or `-way webtransport` choose one,
and after each walk it says how long the server's answers took.

The client is for trying things only and is not part of a release.

## Connections

The messages are those of
[`spec/play.md`](https://github.com/atrinik/protocol/blob/v2.42.0/spec/play.md) in
`atrinik/protocol`, over WebTransport or a WebSocket at `/v1/play`.

- **WebTransport** is HTTP/3 over UDP, on the port with the same number. Positions and steps go as datagrams, so a
  lost packet holds nothing up. Everything else goes over the one stream that the browser opens right after it has
  connected, with each message's length in front.
  `/v1/info` has `webtransport` if it is offered; if the server made the certificate itself, with the
  SHA-256 `certificate_sha256` of the one in use and of the next one. The server makes such a certificate only
  without `-certificate`, for this computer alone, and replaces it every 5 days. Browsers accept 14 days at most.
- **A WebSocket** carries the same messages for browsers that UDP does not reach. Behind a proxy it is the only way.
  `-webtransport=false` turns the other one off.

- **Only this computer can connect** unless the server has a certificate, or the address of a
  web proxy that has one. Passwords never cross a network unprotected.
  [A private server for friends](docs/private-server.md) goes through all that is needed.
- **`-certificate` and `-certificate-key`** name the files. The server looks at them once a
  minute and uses a renewed certificate for new connections. If the new files are missing,
  damaged or expired, the old certificate stays and the log says why. The server does not start with
  such files.
- **`-proxy`** names the proxy's IP address. Then nobody else may connect, everything between the
  two is unencrypted, and the log warns of that. The proxy must pass on `Host` unchanged and
  put the player's address last in `X-Forwarded-For`, because the limits count by it.
- **`-page`** serves the built web client from a folder, only at the addresses of pages that may connect.
  One address can load 128 of its files at once.
- **Only known pages can connect.** Without a setting these are pages at `localhost`,
  `127.0.0.1` and `[::1]` with the server's own port. `-allow-origin=http://localhost:5173`
  names another page and replaces these; repeat it for more. With a certificate or a proxy, it is
  required. The list also covers `/v1/info` and the pieces of the world.
- **Accounts and characters** are in `accounts/accounts.db` inside the state directory. Only the user
  that runs the server may open that directory; the server refuses it otherwise. Only one server
  can use a state directory at a time. "Accounts and characters" below has the rest.
- **Limits** are settings; `atrinik-server serve -help` lists them. `atrinik-server config` shows
  what is in force.

## Accounts and characters

- **`invite add`** makes a code that is good for one account and 7 days, or as `-accounts` and `-days` say. It is
  shown once; the server keeps only a hash of it. A wrong code is refused before the server looks at the
  name, so nobody without a code can find out which login names exist. `account add NAME` makes an account without
  a code. Both also work while the server runs.
- **An account has up to 16 characters**, and one of them can be in the world. Everybody who sees the player sees the
  character's name and look, and nobody the login name. `-refused-names FILE` names a file with words, one in each line, that no
  new name may contain.
- **The looks** are the definitions of the kind `player` in the world.
- **A page that does not know the list** cannot play here, and is told to reload.
- **Saving.** Every 10 seconds, and whenever somebody comes or goes, the game copies all who have changed, as they are at
  the end of the same tick. A goroutine of its own writes the copy in one transaction, at most once a second. After a
  crash everybody is back at one earlier moment. An orderly stop saves everything.
- **When saving fails**, for example because the disk is full, the log says `save.failed`, the server counts as not
  ready, and it tries again every second. After a minute it lets nobody new in and tells the
  players. Do not stop it before the log says `save.works`: what is not saved is only in its memory.
- **`backup FILE`** copies all accounts and characters into one new file, also while the server runs. To go back to it, stop
  the server, move `accounts.db`, `accounts.db-wal` and `accounts.db-shm` out of the folder `accounts`, and put the file there as
  `accounts.db`; [the guide](docs/private-server.md#6-backups-and-updates) has the commands. Copying `accounts.db` itself while it is in use can miss the newest changes. Keep copies as
  private as the state directory: they contain login names and the hashes of the passwords.
- **A new version** of the database is made at the first start that needs it. The server first makes a copy beside it, `accounts-version-1-…db`,
  and says so in the log. Older servers refuse the new one. Remove the copy when you do not need it any more.
- **`atrinik_saves_total`**, **`atrinik_saved_characters_total`**, **`atrinik_unsaved_seconds`** and `save` in
  **`atrinik_operation_seconds`** say how saving goes, and **`atrinik_requests_refused_total`** what the server refused at
  the list, about items, in fights, in talks and in trade.

## Walking

[`internal/game`](internal/game) moves everybody, 20 times a second, in one goroutine. It never
waits for a connection or a file: the whole world is in memory, and what a player is told waits
in a box of its own until the connection takes it. Only for finding who sees whom does it
take up to three more goroutines, which change nothing, and waits for them.

- **The server's clock decides the speed.** Each tick allows one step. Steps that came late are
  caught up, at most five, and two in a tick; older ones are left out. Sending more does not help.
- **Doors** open for whoever touches them and close after the time that their author set, unless
  somebody is in the way. Locked doors and most barriers stop everybody for now: keys open only
  chests yet. Gates stay as the map has them, because nobody can pull a lever yet.
- **Exits that belong to one player's own map** lead to the shared map for now.
- **Other players** are told of while in sight: within 18 tiles, and nothing in between. Whoever
  goes out of sight stays for a quarter of a second, but where they are is not said any more.
  The server sends nothing about anyone else, not even how many there are. Somebody whose
  connection broke stands still until they come back or leave the world.
- **Players pass through each other.** Those who stand closer than 0.6 tiles are moved apart slowly,
  for at most five seconds, and never into a wall, a secret passage or
  down a ledge, and no exit takes them along.
- **A hidden room** is found by walking into it, and the character remembers it.
- **Creatures** appear where and as often as the world says. "Creatures" below has the rest.
- **`atrinik_tick_seconds`** says how long the ticks took. "Does it keep pace?" below measures them.

### Creatures

- **They sleep** where no player is within 32 tiles, and then cost nothing. One that falls asleep is
  back at its place.
- **They stand or wander**, and notice whom the world lets them notice, in line of sight. A rat does so
  at 3 tiles. They walk after that player and stop one tile away. Creatures that only defend themselves
  go for whoever attacks them.
- **They give up** after 5 seconds without seeing the player, 20 tiles from their place, or when somebody hurts them
  and they find no way for 5 seconds. They walk
  back, nobody can hurt them meanwhile, and they are well again. They do not use stairs, and open doors only if the world lets them. One that finds no way back
  is put there once nobody sees it.
- **People can sit** at their place, with `monster.sits` in the world, and look where `direction` says, or south. They do not wander or turn to whoever talks to them.
  If they have a reason to fight they stand up, and sit down again once they are back. Browsers are told of it in the same way as of players who [sit](#fights).
- **Children and teens** have `age_group` in the world, `child` or `teen`. Nobody can harm them, neither players nor creatures, whatever
  their faction and values say, and they notice nobody. They walk at 0.66 and 0.88 of the speed that the world gives, as browsers draw
  their steps. A world does not load if a player could be one, if something made from one of them is `adult`, or if somebody who can
  appear has an unknown age group.
  Whatever does harm goes by `Fighter`, which they never have.
- **They show no secret.** For them a secret passage is a wall, and so is the way into a hidden room.
  They do not notice anybody in there from outside. Chance comes from a number that the server makes up
  when it starts and tells nobody.
- **Finding a way** is limited to 8,000 places a tick for all together. The rest wait for the next tick.
- **Left out for now**: creatures of more than one tile, and those whose place nobody can stand on, such
  as those in water.
- **`atrinik_creatures_awake`**, **`atrinik_path_searches_total`**, **`atrinik_path_places_total`** and
  **`atrinik_path_searches_waited_total`** say how much they have to do.

### Items

[`internal/items`](internal/items) has the rules, and the world has the values. [The
design](decisions/0007-play-one-area.md#items) says why they are so.

- **One request at a time.** Each player gets one answer a tick, in the order of asking, after
  everything that the request has changed. Who comes first in a tick changes with each tick, and only one
  can get a thing.
- **Reach** is 1.5 tiles, with nothing in between.
- **Dropped items** vanish after 10 minutes. At most 20,000 stacks lie in the world, and 500 on a tile;
  beyond the first number the oldest go early. Items that belong to the world come back an hour after somebody took them.
- **Chests** are filled when somebody first opens them, and again an hour after the last change, once
  nobody looks into them. So nobody should keep things there. Chests that need an event stay locked for now.
- **Nothing on the ground is saved.** After a restart the world is as new, and what somebody had
  dropped is gone. What characters carry is saved in one moment for all, so nothing is ever there twice.
- **Unknown items.** If the world no longer has what a character carries, it is kept, but
  cannot be used. The log says `items.unknown`.
- **What is not identified** shows only its plain kind. A chest does not say that it is locked or trapped before somebody tries.
- **Too much weight** makes slower, down to half the speed.
- **Food** heals at once. Nobody gets hungry. Potions and scrolls work if they hold a spell that works here.
- **`atrinik_dropped_items`** and **`atrinik_unknown_items_total`** count them, and
  **`atrinik_limits_reached_total`** has `item-requests` and `dropped-items`.

### What others see

If the world says what items look like, pages with `FEATURE_FIGURES` are told what everybody in sight wears and what is the matter with
them. [The design](decisions/0007-play-one-area.md#what-others-see) says why, and
[`internal/items/figure.go`](internal/items/figure.go) decides what shows.

- **Underclothes and socks** (`kind` in the world) have places of their own under all other clothes. They can keep warm, but do nothing in a fight. A world whose
  definitions say otherwise is not loaded, whatever else a single one has is ignored, and loot adds no bonus, curse or magic.
- **Jewellery that only looks good** has nine places: hair, hat ornament, ears, brow, nose, lip, belly, wrists and ankles. A pair is one item. The same rules hold as
  for underclothes, and it keeps nobody warm either. The kinds in the world are `hair_ornament`, `hat_ornament`, `earrings`, `brow_piercing`, `nose_piercing`, `lip_piercing`,
  `belly_piercing`, `wrist_jewellery` and `ankle_jewellery`. Others do not see what is at brow, nose, lip and belly. [`items.go`](internal/items/items.go) has a table of all places.
- **Ears, brow, nose, lip and belly have to be [pierced](#trade-and-services)** before anything can be worn there.
- **A figure** has at most 20 parts, because older pages end the connection if there are more. It has the slot, the picture, the colours and the kind of magic of each worn item that others can see. Its name, quality, condition, curse and the strength
  of its magic never show. The magic shows on items that are not identified, too.
- **Conditions** are weakness after death and poison so far, also those of creatures.
- **The world** has all of it in one definition of the type `item_looks`. In a world without it the feature is not offered.
- **Figures of others** change at most once a second, and a player gets at most 8 of these a tick. Newcomers, items on the ground,
  figures and who sits down or stands up share 32 KiB in an update. For a connection that has fallen behind by 64 KiB only creatures, conditions and who sits still come at once.
- **Dyes** are the fields `dye.1` to `dye.4` of an item, with the names of the world. [Dyeing](#dyes) sets them. A dyed item never pays for a barter.

`ATRINIK_TEST_PACK=world.twpack go test ./internal/world -run FiguresSay -v` checks for every item of a world that its figure gives nothing away.

### Fights

[`internal/fight`](internal/fight) has the rules, and the world has the values. [The
design](decisions/0007-play-one-area.md#fighting) says why they are so.

- **Whoever attacks** strikes whenever the target is within 1.5 tiles, nothing is between them, and the last
  action is over. Only creatures whom the world makes enemies of players can be attacked.
- **Being hit** starts no fight. Only who has attacking on, but no target, gets whoever strikes them as target.
- **Only pages that can show a fight** are in one. For others creatures run after the player and do nothing.
- **Experience** goes to the skill of the weapon and to the character. Where several fought, each gets the part that
  they did.
- **A corpse** has what the creature carried. For a minute only those who had a part in it may open it, then
  everybody, and after 5 minutes it is gone. Before somebody opens it, nothing tells what is in it. Once the last
  thing is taken, it is gone at once. Where it has things for a quest, it waits for those who fought and still need
  them, or are away. It names the creature's animation beside its own picture, so that a page can show the creature
  itself lie there.
- **Whoever dies** wakes up at the safe place and has a fifth less health and damage for 5 minutes of playing. They
  lose neither items nor experience.
- **Leaving** takes 30 seconds for whoever was in a fight in the last 10. If the connection breaks, the character stays as
  long as always, and can be hurt.
- **Health and mana** come back within 2 minutes, and within 40 seconds for whoever sits.
- **Sitting down** takes 1.5 seconds and is possible at any time. A blow at somebody who sits, or is sitting down, does half as much harm again and
  makes them stand up. So do walking, attacking, shooting and casting. [`internal/game/rest.go`](internal/game/rest.go) has the rules.
- **Bows, thrown weapons, wands and rods** need a request for each shot. It hits the first enemy on its way, and walls stop it. Before
  the last action is over it is refused, as spells are. A bow is drawn for 0.4 seconds before each arrow, and the last 0.4 seconds of the pause can be used for that. The next blow comes as soon as the last is over, so whoever attacks has to stop that before they can cast or throw. Whoever shoots or casts stands still while the bow is drawn, for 0.3 seconds from a shot on, and for 0.6 seconds from a spell on. What was shot lies on the ground afterwards, if it is not broken.
- **Spells** cost mana. Those work that fly in a line and hurt the first enemy, and those that heal or cure poison: in the
  world today magic bullet, cause light wounds, minor and greater healing, and cure poison. All others are refused.
- **Quick slots** are kept with the character, also when what was in one is used up.
- **Not there yet:** spell books, potions without a spell, all other spells, and weapons that blind, slow, drain or paralyze.
- **`atrinik_fights_total`** counts the creatures and the players that have died, by level.

### Dyes

Whoever carries a pot of dye can colour what they carry or wear, anywhere, and others see it.
[`internal/items/dye.go`](internal/items/dye.go) has the rules, and [ADR 0009](decisions/0009-dyes.md) the reasons.

- **One pot colours one number of one item.** Both happen or neither does. Of a stack, one leaves it.
- **The world says what takes dye and what takes a metal finish.** Items that are not identified take neither. In a world that does
  not say it nothing can be dyed. One whose definition of a pot has an
  unknown dye does not load. A single item that gets one from an offer, a talk or a chest is an ordinary item instead.
- **Washing** is a service of traders for one item. It takes off all its dyes, also those that the world does not know.
- **An offer can give several** with `gives`. Its stock counts offers, not pieces.
- **`atrinik_dyeing_total`** counts pots that were used and items that were washed.
- In the command line client, `examine ITEM` lists the colours of an item and `dye ITEM COLOUR POT` changes one.

### Looks

A player can choose how a new character looks, such as its body, skin and hair, and change it later at a barber. [ADR 0011](decisions/0011-look-choices.md)
has the reasons, [`internal/looks`](internal/looks) the rules and [`internal/world/choices.go`](internal/world/choices.go) reads the list.

- **All of it is numbers**: an option and a value. The server gives none of them a meaning, so the world can offer something new, such as a beard, without a change here.
- **The world** says in one definition of the type `look_choices` what each people may choose. A world with a wrong list does not load. In one without a list
  `FEATURE_CHOICES` is not offered. It needs `FEATURE_FIGURES`.
- **Only what changes must be offered.** Whoever has something that is not offered any more keeps it, and it is saved, even if the world does not know it.
- **Whoever has not chosen** looks as gender and name say, and nothing is saved.
- **A barber** offers the service `change_look`. The conditions `can_choose_look` and `has_chosen_look` make the first change free, and let a barber talk to those who cannot choose.
  Money and look are saved together.
- **`atrinik_looks_total`** counts characters that were made with choices and looks that were changed.
- In the command line client, `make 2 Mira 3=7` chooses value 7 of option 3 for a new character, `buy OFFER 3=1` changes it at a barber, and `3=#ff0000` is a free colour. `seen` lists what
  others have chosen.

### Talks and quests

[`internal/story`](internal/story) has the rules: each condition and each effect of the
[dialogue](https://github.com/atrinik/content/blob/main/docs/WORLD_DIALOGUE.md) of the world exists there once. It has no
world and no clock of its own, so a test can try any talk alone.

- **An answer works completely or not at all.** The server first works out everything that follows, on copies, and then all of it
  counts at once. The reward, the end of the quest and the item that was handed over are saved together.
- **Whoever is talked to** must be at most 3 tiles away and in sight, and stays there meanwhile. Walking away ends the talk.
- **What a quest needs** is found only by those who need it, in chests and in what a beaten creature leaves. Each finds their own.
- **Not there yet.** Such a talk or answer is refused as "not possible", and nothing of it happens:

| Condition, effect or talk | Comes with |
| --- | --- |
| `guard_who_stops`, `bounty_eraser` | Step 4 |
| `teach` and `cast` with a spell that does not work here yet | Not planned yet |
| `friend_of`, `attack_player`, `use_beacon`, `has_region_map`, `give_region_map` | Not planned yet |
| Topics that the world marks as incomplete | [Scripts](decisions/0008-starlark-scripts.md) |

An answer in the player's own words is always refused as "not understood", whether somebody waits for one or not.

### Trade and services

[`internal/trade`](internal/trade) reads what [traders](https://github.com/atrinik/content/blob/main/docs/WORLD_TRADE.md) offer, buy and do, and
keeps their stock. [`internal/items`](internal/items) says what an item is worth.

- **All or nothing.** Paying and receiving happen in the same tick and are saved together. The server saves early after each trade.
- **The price that the player has seen** is the only one that is ever paid. If it is another by now, nothing happens.
- **Paying is rounded up, receiving down.** A sale for less than a coin is refused.
- **The stock** is the same for everybody, is made anew for everybody at once, and starts anew with the server.
- **What is not identified** is bought for the price of its plain kind, or of the cheapest that looks the same.
- **A jeweller** pierces one place for each offer, with a service like `{"kind": "pierce", "place": "nose"}`. It is done once and for good, and saved with the character as
  `is_pierced.nose`. Whoever has it already is told that it is not needed, and pays nothing.
- **Priests** end weakness, poison and curses for money, and talking to one sets the place where the character wakes up after dying.

| Not there yet | Comes with |
| --- | --- |
| Buying spells that do not work here yet. They are shown, and refused as "not possible" | Not planned yet |
| Curing diseases is refused as not needed, because there are none | Not planned yet |
| Healing and repairing: nobody in the world offers them | The world |

`ATRINIK_TEST_PACK=world.twpack go test ./cmd/play-client -run PlayBrynknot -v` plays Brynknot as somebody new does, at the command line and at
the speed of players: rats, trade, a spell, a death and its cure, and Melanye's quest. It takes about 5 minutes, because the hours of saving up are left out.
With `ATRINIK_SAVE_UP=2h -timeout 4h` the guest earns money that long first.

`-run PlayIsland` does the same with the quest of the Deserted Island, from waking up on the ship to Melanye's thanks: once alone, with a restart of the server
after each step, and once with two players at the same time. It takes about 3 minutes.

`ATRINIK_TEST_PACK=world.twpack go test ./internal/world -run RealTrades -v` opens the window of every trader in a world, lists those that stay closed, and
looks for goods that somebody buys for more than they cost. What is handed over for them counts as well: nothing if it can be found or nobody offers it, and otherwise
as much as its cheapest offer, or as what somebody pays for it if every offer needs one already.

### Calendar and weather

- **A world with a calendar** has days, months and seasons of its own, and weather in the areas that its zones name. A world without one, such as the real
  one for now, has neither, and its creatures ignore their hours. The [design](decisions/0010-weather.md) has the rules and the numbers, and
  [`internal/weather`](internal/weather) works them out.
- **Rain, snow, fog and wind** come and go, snow piles up and melts, and puddles dry. What they do
  beyond looks is up to the climates of the world, each with four switches. In the real world all are off for now:
  - `snow_slows`: whoever walks through deep snow is slower, creatures as well, but not on paths, and hardly on roads.
  - `limits_sight`: in thick fog and storms nobody sees far. The server does not tell what is hidden, and creatures do not notice who is.
  - `chills`: a character gets cold by a number from 0 to 100, less so in warm clothes. From 50 on nothing recovers, and from 80 on it is slow. It never does harm. Houses and fires warm.
  - `changes_harm`: fire does less in the rain and snow, lightning more in the rain and frost more in the snow. Rain puts out torches.

  Nothing of this counts under a roof or in an area that is marked as gentle.
- **Players are told** only of areas in the pieces that they know, and of rain and snow two minutes before. A page works out the rest itself, by the same rule as the server.
- **Nothing about it is saved but a secret** of 32 bytes in `weather/secret` in the state directory. The clock, the world and that secret always give the same weather, so it goes on after a restart as if there had been none.
  Whoever knows the secret knows all weather to come. Without the file the server makes a new one, and the weather is another one from then on; a backup does not have it.
- **Creatures with hours**, such as those that only come at night, appear only then. Later they leave as soon as no player sees them, but not in a fight or a talk.
- **`-date=3-12-28,19:30`** starts the calendar at another moment, and **`-weather=brynknot,0,60,0`** gives an area rain, snow and fog of these strengths, from 0 to 100, for good. It begins during the first minute.
  A fifth number is how deep snow lies at the beginning, as in `-weather=brynknot,0,60,0,90`.
  Repeat it for more areas. Both are only for trying out, and the log says when they are set. An area that follows another one's weather must be named itself.

To see it without the real world, start the server with `internal/world/testdata/weather.twpack` and `-weather=village,0,80,0`, and type `weather` in the client.
For what weather does, take `winter.twpack` with `-start=overworld,0,200,1640` and `-weather=mountains,0,60,80,90`. `self` says how cold you are, and a fire burns at `go 205 1641`.

### Does it keep pace?

```sh
go run ./cmd/play-load -pack world.twpack
go run ./cmd/play-load -pack world.twpack -crowd
go run ./cmd/play-load -pack world.twpack -crowd -items
go run ./cmd/play-load -pack world.twpack -fights
go run ./cmd/play-load -pack world.twpack -talks
go run ./cmd/play-load -pack world.twpack -trades
go run ./cmd/play-load -pack world.twpack -shots
go run ./cmd/play-load -pack world.twpack -crowd -gear
go run ./cmd/play-load -pack world.twpack -crowd -dress
go run ./cmd/play-load -pack world.twpack -crowd -dyes
go run ./cmd/play-load -pack world.twpack -crowd -dress -looks
go run ./cmd/play-load -pack world.twpack -crowd -gear -rests
go run ./cmd/play-load -pack world.twpack -weather
go run ./cmd/play-load -pack world.twpack -snow
```

The first runs a server on this computer with 500 simulated players, who connect like browsers
and walk for a minute. It prints how long the ticks and the saves took, what each player was sent, how much
memory was in use, and how many connections were lost. With `-crowd` all of them walk on a single
spot, where everybody sees everybody. With `-items` everybody also takes or drops something twice a second, and with `-fights` everybody
stands where creatures appear around the start, and attacks the nearest one. With `-talks` one in five stands beside somebody and talks without a pause, while the others walk. `-trades` does the same with traders, where they also buy and sell. With `-shots` everybody stands where creatures appear, and half of them shoot with bows and half cast magic bullet. With `-gear` everybody wears something everywhere and sees
what the others wear, with `-dress` everybody also puts something on or takes it off twice a second, and with `-dyes` everybody dyes something instead. All need a world that says what items look like. With `-looks` everybody has also chosen all that can be chosen for a look. With `-rests` everybody stands still, and sits down or stands up twice a second. With `-weather` everybody is told of the weather, and a thunderstorm with fog is everywhere; that needs a world with a calendar. `-snow` is the same with a snow storm and deep snow. `-start` names another tile where everybody begins, such as `overworld,0,-114,1843` at a lake with triggers around it. `-players`, `-time` and `-cpuprofile` change or explain the
result, and `-state` names a folder on the disk that should be measured. Nothing else heavy should run meanwhile.

A measurement that would show nothing goes on for up to a minute longer, for example until creatures that have been shot are back. If there
is still nothing that got done, no talk, trade, shot or spell, whichever it is about, it fails and says so. How many died with `-fights` can be none.

`ATRINIK_TEST_PACK=world.twpack go test ./internal/game -run '^$' -bench Tick -benchtime 300x`
measures the ticks alone, also for people among creatures, and for those who stand, stop or come back together. The same with
`./internal/playserver` and `-bench Traffic` measures what each player is sent. The
[design](decisions/0006-walk-around.md#measurements) has the results.

## The world

When the server starts, it checks the pack and cuts it into pieces of 32 × 32 tiles, which
hold only what players may know. The rules for that are in
[`internal/world/rules.json`](internal/world/rules.json): what they do not list stays on the
server. It does not start if a rule names a field that nothing in the pack has, because a
misspelled name could give a secret away.

- **Players are told** of the pieces within two chunks of them, up to six levels above and below.
  Pieces of a hidden room are named only to players who have found it.
- **`/v1/pieces/<name>`** gives a piece to the pages that may connect. Its name comes from its
  content, so browsers can keep it for good. Whoever knows a name can fetch the piece without
  logging in.
- **`/v1/info`** says which release of `atrinik/content` the pack was made from, so that a page can
  load the right pictures. Name it with `-art-release=v1.2.3`; the pack does not say.
- **`atrinik-server secrets PACK`** lists the hidden rooms, and what looks like a mistake in the
  world. The server never writes this to its log.
- **A new pack** needs a restart.
- **`-start=PLANE,LEVEL,X,Y`** lets new characters begin on another tile. Without it they begin on the ship at the Deserted Island,
  `deserted_tutorial_island.ship_lower_deck,0,1,2`. Brynknot is `-start=overworld,0,36,1651`. In a world without the island they begin there without it too, and the server says so in
  its log. Characters who have been somewhere stay where they are. `atrinik-server secrets` takes the setting as well, because whatever nobody can get to
  from Brynknot or that tile counts as a hidden room.
- **Triggers** let something happen to whoever reaches a place, uses an item or picks one up. A world with one that the server does not
  understand does not load. In the command line client, `useitem ITEM on X Y` uses an item on something in the world.

Run the complete repository contract with `tools/validate.sh`. Create local
release artifacts without overwriting an existing directory with
`tools/package-release.sh build/release 0.1.0`.

## Design records

- [Architecture and concurrency](decisions/0001-architecture.md)
- [Provenance and expression hosts](decisions/0002-provenance-and-expressions.md)
- [Fresh replacement world](decisions/0003-fresh-world.md) (replaced in part)
- [Operational observability](decisions/0004-observability.md)
- [Certificate-bound Game Protocol 1 publication](decisions/0005-game-publisher.md) (ended)
- [Walk around: browser protocol, world pieces and movement](decisions/0006-walk-around.md)
- [Play one area: characters, items, creatures, fighting, trade, quests and saving](decisions/0007-play-one-area.md)
- [Starlark scripts: what they are for, their limits, and how they are written](decisions/0008-starlark-scripts.md)
- [Dyes: finding, making and using them](decisions/0009-dyes.md)
- [Calendar, day and night, and weather](decisions/0010-weather.md)
- [Choosing how a character looks](decisions/0011-look-choices.md)
- [Independent implementation policy](CONTRIBUTING.md)
- [Module provenance](PROVENANCE.md)
- [Security and privacy](SECURITY.md)
