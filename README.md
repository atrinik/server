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

The server lets players connect, log in, and come back after the connection broke. It
loads the world, hands out its pieces, and lets players walk around in it, through doors,
stairs and portals, and see each other. There are no creatures, and the web client does not
use this server yet. The
[walk-around design](decisions/0006-walk-around.md) says what is left of that, and
[Play one area](decisions/0007-play-one-area.md) what comes after it.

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
types cannot enter `internal/domain`, `internal/game`, `internal/kernel` or `internal/session`;
an architecture test enforces that rule. Mutable world state has one owner. Bounded queues carry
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

Create an account, start the server, and log in from a second terminal. Each command
asks for the password; a script can give it as the first line of its input.

```sh
go run ./cmd/atrinik-server account add someone
go run ./cmd/atrinik-server serve -pack world.twpack
```

```sh
go run ./cmd/play-client -name someone
```

It says where you are, and fetches the pieces of the world around you. Then type

- `go X Y` to walk to a tile. The client finds the way with what it was told, like a browser,
  and says how often the server corrected it. In Brynknot, `go 36 1626` leads from the street
  into the tavern, and `go 40 1624` from there up its stairs;
- `use` for the ladder or portal that you stand on, if it does not work by itself;
- `look` to see where you are and who is in sight;
- `cut` to lose the connection, `back` to return without the password, and `quit`.
  After more than 30 seconds, `back` is refused and the player has to log in again.

Meanwhile the client says which other players and creatures come into sight, walk past, stop and
go, and how far away they are. Start it twice, with two accounts, to see that.

To see rats run after you in Brynknot, type `go 29 1653` and `use`, which leads down into the
sewers. Wait there for half a minute, because creatures appear only after a while when the server
has just started. Then `go 41 1651`, and when the rats have come, `go 34 1652`.

Like a browser it takes WebTransport if that works. `-way websocket` or `-way webtransport` choose one,
and after each walk it says how long the server's answers took.

The client is for trying things only and is not part of a release.

## Connections

The messages are those of
[`spec/play.md`](https://github.com/atrinik/protocol/blob/v2.37.0/spec/play.md) in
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
- **Accounts** are in `accounts/accounts.db` inside the state directory. Only the user
  that runs the server may open that directory; the server refuses it otherwise.
  `account add` also works while the server runs. For a backup, stop the server or use SQLite's
  `VACUUM INTO`: copying only the file while it is in use can miss the newest changes. Keep
  copies as private as the directory: they contain the password hashes.
- **Limits** are settings; `atrinik-server serve -help` lists them. `atrinik-server config` shows
  what is in force.

## Walking

[`internal/game`](internal/game) moves everybody, 20 times a second, in one goroutine. It never
waits for a connection or a file: the whole world is in memory, and what a player is told waits
in a box of its own until the connection takes it. Only for finding who sees whom does it
take up to three more goroutines, which change nothing, and waits for them.

- **The server's clock decides the speed.** Each tick allows one step. Steps that came late are
  caught up, at most five, and two in a tick; older ones are left out. Sending more does not help.
- **Doors** open for whoever touches them and close after the time that their author set, unless
  somebody is in the way. Locked doors and most barriers stop everybody for now, because
  nobody can carry a key yet. Gates stay as the map has them, because nobody can pull a lever yet.
- **Exits that belong to one player's own map** lead to the shared map for now.
- **Other players** are told of while in sight: within 18 tiles, and nothing in between. Whoever
  goes out of sight stays for a quarter of a second, but where they are is not said any more.
  The server sends nothing about anyone else, not even how many there are. Somebody whose
  connection broke stands still until they come back or leave the world.
- **Players pass through each other.** Those who stand closer than 0.6 tiles are moved apart slowly,
  for at most five seconds, and never into a wall, a secret passage or
  down a ledge, and no exit takes them along.
- **A hidden room** is found by walking into it, and remembered until the player leaves the world.
- **Creatures** appear where and as often as the world says. "Creatures" below has the rest.
- **`atrinik_tick_seconds`** says how long the ticks took. "Does it keep pace?" below measures them.

### Creatures

They cannot be fought yet. [The design](decisions/0007-play-one-area.md#creatures) says what comes next.

- **They sleep** where no player is within 32 tiles, and then cost nothing. One that falls asleep is
  back at its place.
- **They stand or wander**, and notice whom the world lets them notice, in line of sight. A rat does so
  at 3 tiles. They walk after that player and stop one tile away. Creatures that only defend themselves
  leave everybody alone for now.
- **They give up** after 5 seconds without seeing the player, or 20 tiles from their place, and walk
  back. They do not use stairs, and open doors only if the world lets them. One that finds no way back
  is put there once nobody sees it.
- **They show no secret.** For them a secret passage is a wall, and so is the way into a hidden room.
  They do not notice anybody in there from outside. Chance comes from a number that the server makes up
  when it starts and tells nobody.
- **Finding a way** is limited to 8,000 places a tick for all together. The rest wait for the next tick.
- **Left out for now**: creatures of more than one tile, and those whose place nobody can stand on, such
  as those in water.
- **`atrinik_creatures_awake`**, **`atrinik_path_searches_total`**, **`atrinik_path_places_total`** and
  **`atrinik_path_searches_waited_total`** say how much they have to do.

### Does it keep pace?

```sh
go run ./cmd/play-load -pack world.twpack
go run ./cmd/play-load -pack world.twpack -crowd
```

The first runs a server on this computer with 500 simulated players, who connect like browsers
and walk for a minute. It prints how long the ticks took, what each player was sent, how much
memory was in use, and how many connections were lost. With `-crowd` all of them walk on a single
spot, where everybody sees everybody. `-players`, `-time` and `-cpuprofile` change or explain the
result. Nothing else heavy should run meanwhile.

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
- [Independent implementation policy](CONTRIBUTING.md)
- [Module provenance](PROVENANCE.md)
- [Security and privacy](SECURITY.md)
