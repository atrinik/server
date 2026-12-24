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
loads the world, hands out its pieces, and tells players where they are. Nobody can walk
yet, so it reports that it is not ready, and the web client does not use it yet. The
[walk-around design](decisions/0006-walk-around.md) says what comes next.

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
types cannot enter `internal/domain` or `internal/kernel`; an architecture test
enforces that rule. Mutable world state has one owner. Bounded queues carry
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

It says where you are, and fetches the pieces of the world around you. Then type `cut` to lose the connection, `back` to return without the password, and
`quit`. After more than 30 seconds, `back` is refused and the player has to log in again.
The client is for trying things only and is not part of a release.

## Connections

The messages are those of
[`spec/play.md`](https://github.com/atrinik/protocol/blob/v2.34.0/spec/play.md) in
`atrinik/protocol`, over a WebSocket at `/v1/play`.

- **Only this computer can connect.** The server has no encryption yet, so it refuses to
  listen on any other address. Certificates and web proxies come later.
- **Only known pages can connect.** Without a setting these are pages at `localhost`,
  `127.0.0.1` and `[::1]` with the server's own port. `-allow-origin=http://localhost:5173`
  names another page and replaces these; repeat it for more.
- **Accounts** are in `accounts/accounts.db` inside the state directory. Only the user
  that runs the server may open that directory; the server refuses it otherwise.
  `account add` also works while the server runs. For a backup, stop the server or use SQLite's
  `VACUUM INTO`: copying only the file while it is in use can miss the newest changes. Keep
  copies as private as the directory: they contain the password hashes.
- **Limits** are settings; `atrinik-server serve -help` lists them. `atrinik-server config` shows
  what is in force.

## The world

When the server starts, it checks the pack and cuts it into pieces of 32 × 32 tiles, which
hold only what players may know. The rules for that are in
[`internal/world/rules.json`](internal/world/rules.json): what they do not list stays on the
server. It does not start if a rule names a field that nothing in the pack has, because a
misspelled name could give a secret away.

- **Players are told** of the pieces within two chunks of them, up to six levels above and below.
  Pieces of a hidden room are named only to players inside it.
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
- [Fresh replacement world](decisions/0003-fresh-world.md)
- [Operational observability](decisions/0004-observability.md)
- [Certificate-bound Game Protocol 1 publication](decisions/0005-game-publisher.md) (ended)
- [Walk around: browser protocol, world pieces and movement](decisions/0006-walk-around.md)
- [Independent implementation policy](CONTRIBUTING.md)
- [Module provenance](PROVENANCE.md)
- [Security and privacy](SECURITY.md)
