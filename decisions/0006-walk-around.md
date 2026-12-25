# ADR 0006: walk around

Status: design for step 2 of the
[server roadmap](https://github.com/atrinik/classic/issues/684), 2026-12-23.
Built so far: the messages in `atrinik/protocol`, and in this repository login and connection,
the pieces of the world, walking with doors, barriers and exits, other players in sight,
what a [private server](../docs/private-server.md) needs, the server's part of WebTransport, and
the measurement with 500 simulated players.

At the end of step 2, two people walk through Brynknot together in their browsers,
on a private server. This document says how the browser talks to the server, how the
world reaches it, how walking works, and in which order it is built.

It lives in this repository because the server decides everything described here and
gets most of the work. The messages themselves go to `atrinik/protocol`.

## Decisions by the owner, 2026-12-23

| Question | Decision |
| --- | --- |
| Connection | WebTransport, with WebSocket where WebTransport does not get through. Both carry the same messages |
| Positions | Fractions of a tile from day one, not whole tiles. Characters have round bodies, stand close together, slide along walls and fit through narrow gaps |
| Walking | Your character moves at once. The browser is told what is blocked, including doors locked for you, so an unchanged client is rarely corrected. The server still decides |
| Rooms not entered yet | Sent ahead and kept dark on the screen, except hidden rooms: those are not sent until found |
| Players who meet | They walk through each other. Two who stop on the same spot are moved apart |
| Login | Name and password |

Decided since, on 2026-12-24: players keep their Classic characters. See
[ADR 0007](0007-play-one-area.md#classic-characters).
"Login" says how that stays possible.

Two older records change with this. [ADR 0003](0003-fresh-world.md) says that no old
account or character is ever brought over; that no longer holds.
[ADR 0005](0005-game-publisher.md) ended when the server's first PR below removed the
publisher.

## Decisions that follow

| Question | Decision |
| --- | --- |
| Message format | Protobuf, from `atrinik/protocol`, in a new package beside the old Game Protocol 1 |
| Versions | Client and server need not match. Each says which features it knows; both use what they share |
| The world | Cut from the Tilewright pack into pieces of 32 × 32 tiles that contain only what players may know. Fetched over HTTP, kept by the browser |
| Creatures, items, doors, players | Sent only while in sight, as the server decides |
| Clock | 20 ticks a second |
| Classic beside it | The web client keeps its Classic part as it is, until step 5 removes it |

## Measurements

From throwaway prototypes on 2026-12-23 with a pack converted from `atrinik/content`
134b481c8 (Ryzen 9 9950X3D, other programs running, one run each). They show sizes
and proportions; the real code has to be measured again.

**Pieces**

| | |
| --- | --- |
| World pack | 6.3 MB, 59 planes, 2454 chunks |
| All chunks as pieces, compressed | 1.9 MB; one piece p50 0.5 kB, p95 2.4 kB, max 5.4 kB |
| Cutting all pieces when the server starts | 1.5 s |
| Everything within two chunks, all levels | p50 21 kB, p95 96 kB, max 109 kB; at most 111 pieces |
| Ground level around Brynknot, two chunks each way, with all levels | about 100 kB |
| New pieces when walking into the next chunk | p50 2.5 kB, p95 21 kB, max 30 kB |

**Delay of 200-byte messages, 20 a second, 30 ms each way**

| | 1 % of packets lost | 2 % lost |
| --- | --- | --- |
| WebSocket: more than 0.1 s late | 1.1 % | 2.2 % |
| WebTransport, a stream for each message: the same | 1.0 % | 2.1 % |
| WebTransport datagrams: the same | none | none |
| Datagrams that never arrived | 1.1 % | 2.1 % |

A lost position does no harm, because the next one comes 50 ms later. So the gain
comes from datagrams, not from streams.

Chrome 159 and Firefox 161 connected to a Go server (`webtransport-go` 0.14.0) with
a certificate that it had made itself, and received datagrams and streams. Safari has
WebTransport [since 26.4](https://caniuse.com/webtransport) and was not tested.

**Many players**, all walking freely in and around Brynknot, with collisions, sight
checks and encoding, on one processor core:

| Players | Time for a tick, p50 / p99 | Others in sight | To each player |
| --- | --- | --- | --- |
| 200 | 0.4 / 0.9 ms | 6 | 2.0 kB/s |
| 500 | 2.3 / 4.6 ms | 14 | 4.8 kB/s |
| 1000 | 9.4 / 20 ms | 29 | 9.6 kB/s |

A tick may take 50 ms; the longest at 1000 players took 42 ms. Sending itself is not
included.

**The finished server**, measured 2026-12-24 with `cmd/play-load`: the converted world, 500 players
over WebSocket for 20 seconds a run, on a desktop computer that also ran the players. Each number is the lowest and
the highest of all runs:

| 500 players | Before row 10: p50 | p99 | Longest | Now: p50 | p99 | Longest |
| --- | --- | --- | --- | --- | --- | --- |
| Walking freely | 7.2 to 7.5 ms | 10.8 to 12.1 ms | 12.1 to 14.1 ms | 3.7 to 4.0 ms | 5.8 to 8.6 ms | 6.0 to 12.6 ms |
| Walking on one spot | 30.5 to 31.0 ms | 39.7 to 43.2 ms | 42.1 to 50.8 ms | 5.8 to 6.1 ms | 7.4 to 15.3 ms | 8.0 to 20.2 ms |

Before: 6 runs each. Now: 10 and 12 runs, one of each for a whole minute. So 99 of 100 ticks take
at most 10 ms with 500 people walking in the world. In these runs no tick in a crowd took longer
than 20.2 ms.

- One more run on one spot is left out: p99 44.8 ms, longest 52.6 ms. The PC was compiling and
  testing meanwhile. Compiling beside another run on purpose gave p99 32.5 ms and
  longest 49.1 ms. The server needs a processor core that nothing else takes from it.
- 500 people who come back in the same tick make that tick take about 22 ms (before: 43 ms).
- **1000 players are too many for one spot.** Walking freely, 99 of 100 ticks took up to 15 ms. On one
  spot p50 was 42 ms and the longest 80 ms, with 60 of 198 ticks over 50 ms. Everybody is told about
  everybody, so the work grows with the square of the crowd. Making that safe needs another
  design, such as telling each player only of the nearest 200.
- In a crowd of 500 each player is sent 186 kB/s; walking freely, 5 to 6 kB/s.
- In the minute-long runs, memory went up and down between 135 and 215 MB walking freely, and
  between 147 and 254 MB on one spot.
- The run of 30 minutes under "What is measured" is
  `go run ./cmd/play-load -pack world.twpack -time 30m`. Its result is in
  [atrinik/server#130](https://github.com/atrinik/server/pull/130).

**Other numbers the design rests on**

- One line-of-sight check takes 0.13 µs.
- The Protobuf library and a small set of messages add 19 kB (compressed) to the page.
- The same movement rule in Go and in JavaScript gave the same result to the last bit
  over 2,000,000 steps, with addition, multiplication, division and square roots only.
  That was on an AMD processor. "Bodies" says what other processors need.
- Classic's maps let a creature squeeze diagonally between two blocked tiles. A round
  body cannot. If every blocked tile is a full square, 527 places are cut off. If
  trees, furniture and other things are round and only walls and ground are square,
  72 are left, 56 of them no larger than 4 tiles; 15 have an exit and 2 are in Brynknot.
- 30 rooms, 1738 tiles together, can only be reached through 106 tiles of wall that
  lets people pass.

## Connection

The browser connects straight to the Go server. The gateway stays for Classic only.

| Way | Used for |
| --- | --- |
| WebTransport (HTTP/3, UDP) | The game, whenever the browser can reach it |
| WebSocket (TCP) | The game, otherwise. Same login, same messages |
| HTTP | Pieces of the world, `/v1/info`, and the page itself if the operator wants that |

The game is one connection, `/v1/play`. It has two kinds of messages, and this is the
only difference the rest of the server knows about:

- **Ordered**: login, who comes into sight and who leaves, doors, answers. Each arrives
  once and in order. On WebTransport they use one stream in each direction, each message
  with its length in front, as `atrinik/protocol` already frames them.
- **Latest**: positions and walking. Each message makes sense without the ones before
  it, so a lost one is simply replaced. On WebTransport they are datagrams, each at
  most 1,100 bytes; what does not fit goes into another one.

On WebSocket every binary message is one of either kind. When the connection is slow,
the server drops waiting positions and keeps the newest, and the browser sends no steps
while earlier ones are still waiting.

Datagrams can overtake each other and the ordered messages. So every message about a live
thing carries the server's tick. The browser drops a position that is older than the
newest it has for that thing, ordered ones included, and one for a thing it does not know.

The browser tries WebTransport first and changes to WebSocket if there is no answer
within 3 seconds. It remembers that for the rest of the visit.

Settled when it was built:

- The browser opens the one stream, in both directions, and sends its hello on it at once. The server cuts a
  connection that has none 5 seconds after the handshake.
- A message of one kind in the place of the other ends the connection. One that is not known is ignored, as on a WebSocket.
- After a goodbye the server ends its side of the stream, and the page closes the connection.
- `/v1/info` has `"webtransport": {"certificate_sha256": [...]}`: the certificate in use and the next one, in hexadecimal digits.
  The list is missing with an ordinary certificate, and all of it if there is no WebTransport. A page asks again before
  each connection, because the server may have been started anew.
- For `localhost`, Chrome uses only `::1` for WebTransport and Firefox only `127.0.0.1`. So a server for its own
  computer has the UDP port at both.

Compared on one computer, with 25 ms ± 3 ms of delay in each direction. Two players walked for 55 seconds in each
case. "Late" is an answer to a step that came more than 100 ms after the fastest one:

| Packets lost each way | Late over WebSocket | Late over WebTransport | Slowest: WebSocket, WebTransport |
| --- | --- | --- | --- |
| none | 0 of 1,986 | 0 of 1,980 | 0.11 s, 0.11 s |
| 1 % | 2.0 % | 0.3 % | 0.24 s, 0.20 s |
| 2 % | 22 % | 0.7 % | 0.44 s, 0.20 s |
| 5 % | 39 % | 2.3 % | 0.56 s, 0.28 s |

The two players on a WebSocket differed much: with 2 %, 5 % of the one's answers were late and 41 % of the other's. After a long
pause the steps that waited arrive together, and answers stay late until the player stands still.

### What hosting needs

| Case | Needs |
| --- | --- |
| Alone on one computer | The web client, built with its pictures, in a folder. No name, certificate or open port. The server serves the page at `http://localhost` and makes a certificate for WebTransport itself, valid for 13 days and replaced in time. The page gets its fingerprint from `/v1/info` |
| A private server for friends | A name, a normal certificate for it, and port 443 open for TCP and UDP. The server reads the certificate files and picks up a renewed one |
| Behind a web proxy | The proxy provides the certificate and passes on HTTP and WebSocket. Without a UDP port of its own such a server has WebSocket only. Whether Cloudflare's proxy or tunnel can carry WebTransport is not documented where I looked and was not tested |

Without a certificate the server listens on its own computer only, so that passwords
never cross a network unprotected. The one exception is a setting that names the proxy:
then only that proxy may connect to the port without encryption, and the server warns
about it. Page and server may have different addresses; the server has a list of
pages that may connect, which also applies to `/v1/info` and the pieces, and the page's
security policy must name the server. Opening ports for the official server belongs to step 5.

## Login and coming back

- **Accounts** are kept in SQLite. In step 2 an operator creates them with a command
  that asks for the password. Anyone can register from step 3 or later.
- **Passwords** are stored with Argon2id, at least with the
  [minimum that OWASP names](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)
  (19 MiB, 2 passes). At most two are checked at once; others wait in a short queue. An unknown name and a wrong
  password give the same answer after the same work.
- **Characters** have an ID of their own, apart from the account and the name. In step 2
  an account gets one simple character. Where it stands is not saved over a restart;
  that is step 3.
- **Classic characters:** every stored password names its method, and accounts and
  characters can be added from outside. So old ones could be brought in later, and
  nothing here depends on it.

**Coming back.** After login the browser gets a random token of 32 bytes. It keeps it in
memory only, so reloading the page asks for the password again, as with Classic. If the
connection breaks, the character stands still in the world for 30 seconds, and others
see it. The browser connects again with the token, over either way, gets a new token
and a complete picture of what is in sight; pieces of the world it still has. The old
token works until the browser has confirmed the new one, so a second break does no harm.
A valid token also takes over a connection that still looks alive, for example when a
phone changes from Wi-Fi to mobile, and closes the old one. After 30
seconds, or when the server has restarted, the player logs in again. The server stores
only a hash of the token. Logging in elsewhere with the same character takes it over,
and the old page is told why. Every login with the password ends all earlier tokens of
that character, so the old page cannot take it back.

## Messages and versions

`atrinik/protocol` carries the messages. Its Protobuf rules, its framing and its
generated Go code stay useful. New are:

- the package `atrinik.play.v1alpha1`. It becomes `v1` before the first public test
  server; until then it may change freely. The name is not sent, so that costs nothing;
- a baseline for `v1`. The check for breaking changes compares with a fixed old state that
  does not contain the new package, so without this it would protect nothing;
- generated TypeScript (`protobuf-es`), attached to each release as a package, as
  Tilewright does it. No Rust is generated for the new package, as nothing would use it.

`atrinik.game.v1`, made for the native client, is not extended. It goes when nothing
uses it any more; today that is `atrinik/client`.

**No exact match.** Classic refuses a client of another version, so every change there
needs both sides at once. Here:

1. The first message of the browser lists the features it knows, by number. The server
   answers with those that both know and with its limits. Neither compares versions.
2. A new field or message is only an addition. Whoever does not know it ignores it.
3. A message that a client must understand is only sent if it named that feature.
4. The server can require a feature. A page without it says "Please reload" instead of
   failing later.
5. Numbers of removed fields are never used again.

The movement rule is a feature too. A page that does not know the server's rule does
not predict; it shows what the server says, a little later.

## The world in the browser

### Pieces

A chunk of the pack holds everything: keys, traps, hidden exits, spawn points. It is
never sent. When the server starts, it cuts a **piece** from each chunk that holds
only what this table allows. A kind of object that is not listed, or is added later,
stays out.

| In a piece | Never in a piece |
| --- | --- |
| Ground, its height and kind | Creatures, players, items, anything that can be picked up |
| Walls, roofs, trees, furniture, signs, altars, beds | Chests, levers and switches |
| Doors and gates as their author drew them | Whether a door is locked, and its key |
| Stairs, ladders and portals one can see | Where they lead |
| Lamps, and the light of rooms without a visible lamp | Any other invisible or secret object |
| Body: how much of the tile a thing blocks | That a wall lets people pass (it is sent as solid), and barriers that stop only some people |
| Which light and sky apply | Names, texts, music, scripts, connections, spawn points |

This follows what the owner chose for Classic's
[map pieces](https://github.com/atrinik/classic/blob/main/server/doc/MAP_GEOMETRY.md).
The name and music of a place are sent when the player is there.

A piece is named after its content, by the first 16 bytes of its SHA-256. It never
changes while the server runs, and the same content has the same name after an update.
So the browser fetches `/v1/pieces/<name>` once and keeps it in its ordinary cache; no
storage code is needed. Pictures are named, not numbered as in Classic, so a kept
piece stays right.

The server lists the pieces within 64 tiles of the player, on all levels up to 6 above
and below. When the player walks on, it sends only what is new and what is gone. The
browser asks for near ones first. A tile whose piece has not arrived is dark and
solid.

This makes the world steady: ground, walls and roofs come from pieces that arrive well
before they reach the screen, so they do not appear or vanish with sight, and neither
do their shadows. As with Classic's pieces, the browser keeps unexplored rooms dark,
hides levels above a covered player and dims what is out of sight.

### Pictures

A piece names its pictures; the server does not hand them out. They come with the page, as
today: `atrinik/web-client` packs the art of a content release, and a private server uses
the release its pack was made from. `/v1/info` says which one that is, from a setting beside the path of the pack, and the page warns if
its own differs. A missing picture is drawn as a plain block and counted. Neither the
server nor its releases contain the page or the art, because some of the art still has
no settled licence record.

### Hidden rooms

At the start the server walks through the whole world from where players begin, through
doors and barriers, locked or not, over visible exits and between levels, but not through walls that let people
pass and not through hidden exits. To this it adds what can be seen from there: water,
trees or furniture nobody can stand on, up to and including the first wall or closed door.
Indoors and underground, everything else is left out. What lies under the open sky is always
sent, because it can be seen from afar.

- What is left out and can be walked on is a **hidden room**. It has pieces of its own,
  with its own walls. A wall that it shares with an ordinary room is sent with both, and
  the ordinary piece does not say that there is anything behind it.
- Solid rock that touches no room is left out too, so it looks the same as a hidden room.
- The pieces of a hidden room are listed for a player only once the server has let them see or enter the
  room. In step 2 the server remembers that until the player leaves; from step 3 on it is
  saved with the character.
- A room that is hidden by mistake is only sent late, never shown too early. A command
  lists all hidden rooms, so that mistakes can be found. The list never goes to the log.

About 8 % of all walkable tiles were not reached in my test although secret walls and
hidden exits counted as open. Scripts lead to some of them. They count as hidden until
someone has looked at the list.

### Live things

Creatures, items, players, chests, levers, doors and everything that differs from a
piece are sent while in sight:

- **Exits that take players along by themselves** are said to be such (`Tile.takes_along`), so that a
  clicked way does not lead over them by accident. The player has to have had the exit's own tile in
  sight, not only one beside it, with nothing on it that stops sight, such as a closed door. Then it
  stays told until its chunk or the plane is left behind. The server says nothing of hidden exits, of
  those in walls that let people pass or in rooms not found yet, and never where one leads. The pieces
  do not say it, because they tell of a whole chunk at once.
- **In sight** means within 18 tiles and not behind a wall or closed door, checked from
  one centre to the other. If you see someone, they see you. Another level counts only
  where nothing lies between. A door or barrier also counts as seen when an open tile beside
  it is, because one sees a door in a side wall before its middle. That tile must not be in a
  hidden room that the player has not found.
- Someone who goes out of sight stays for a quarter of a second more, so that nobody
  flickers at a corner. The browser fades them in and out. Meanwhile the server does not say where
  they are.
- Someone inside a secret passage sees nobody and is seen by nobody, because that would show where
  the passage is.
- Login names are not told to others (decided by the owner, 2026-12-24). Characters have names of
  their own since [0007](0007-play-one-area.md), and others see those.
- A door that changes out of sight looks as last seen, or as its author drew it.
- For doors in sight the server says whether they are open and whether they **open
  for you**.
- Some places stop only certain people, for example whoever lacks a key or a rank. Classic
  has 115 of these barriers, and nothing shows them. In sight, the server says
  "**this tile is blocked for you**", without the reason. Where a barrier shares its tile
  with a door, "opens for you" already includes it. For a wall that lets people pass
  nothing is said, because that would give the passage away.

### What a player can learn

Someone with a changed client can see everything the server has sent. So:

| They could learn | They cannot learn |
| --- | --- |
| The layout of ordinary rooms within 64 tiles, before entering | That there are hidden rooms, except for a dark gap in a building or cave, which could as well be solid rock |
| Everything about what is in sight | Creatures, players or items out of sight, or how many there are |
| Whether a door or tile in sight lets them pass | Which key or rank it needs |
| Whether a visible exit works by itself, once they have seen it | Where it leads, or that there is a hidden exit |
| | Whether someone who is out of sight walked away or logged out |

To keep it that way: numbers for live things are given out for each player anew and
never used twice; a message is sent only if something the player may see has changed, or
in answer to them; and refusing a request never says that something exists.

`atrinik/content` is public, so a determined player can look up the maps anyway. The game
itself does not tell.

## Movement

### Positions

A position is a plane, a level and x, y and z as numbers with fractions. Tile (10, 5)
reaches from 10 to 11 and from 5 to 6; what the world places on it stands at 10.5, 5.5.
Positions are rounded to 1/1024 of a tile after every tick, on both sides, and sent as
whole numbers of that size. z is the height within the level. On the ground it follows from the
ground, by the same rule in both, and is sent only for what is above it.

The world stays made of tiles: ground, zones and authored objects. Only what moves, and
items that are dropped, can be anywhere.

### Bodies

- A character is a circle with a radius of 0.3 tiles. It passes an opening of 0.6 tiles.
- Walls and blocked ground fill their tile. Trees, furniture and other things are a
  circle with a radius of 0.35.
- A definition can give a thing another body later, for example a thin wall. Tilewright's
  format needs a field for this before 1.0 is frozen. Step 2 does without.
- Ground that is much higher than the tile before it blocks like a wall. In Classic
  that is more than 12 height units; Brynknot will show whether it still fits.
- A character touching something slides along it.
- **The same on every processor.** On some, such as ARM, Go may join a multiplication and
  an addition into one step that rounds differently from JavaScript. So the rule rounds
  every product by itself (`float64(a*b)` in Go, which its specification guarantees), and
  the shared test cases also run on ARM.
- The 72 places that are still cut off are listed by a check. They are repaired in the
  world, in the editor, or by giving a thing a smaller body.

### Walking

1. While the player walks, the browser sends 20 times a second: a running number and the
   direction, as two whole numbers from -127 to 127. Any direction is possible, so keys,
   mouse and touch all work the same way. Each message repeats the last five, so that a lost one
   does no harm. A stop is repeated until the server has confirmed it.
2. The browser moves the character at once, by the same rule as the server and with the
   bodies from the pieces.
3. The server moves the character one tick for each of these. It answers with the last
   number it has used and the position.
4. The browser takes that position, applies what the server has not used yet, and
   compares. Normally it is the same to the last bit. If not, it lets the character glide
   to the right place within 0.15 seconds, or fades if that is more than 2 tiles away.

**The server's clock decides the speed.** A player gets one step of movement per tick.
Steps that came late may be caught up, at most five (a quarter of a second) and two in
a tick. A client that sends more does not get faster. The speed is Classic's, 6.8
tiles a second, and it is the same in every direction.

**When corrections remain:** a wall that lets people pass, a door that someone locks at
that moment, being pushed, a break in the connection of more than a quarter of a second,
and changed clients. Walking into a secret passage is one of
them: the browser stops at the wall, the server walks on, and the character glides in.

**Doors.** One that opens for you opens when you touch it, in the browser at once and
in the server in the same step. One that does not is a wall, with a message. Only the
server closes a door: after the time its author set, never while a body is in the way, and
with an ordered message.

**Exits.** Stepping on a stair or portal with the centre of the body uses it, if it works by itself;
the others need a key or a click. The browser does not foresee where one leads. The server
says where the player now is. If the pieces are there, as with stairs in a house, the
picture goes on; otherwise it fades until they are.

**Clicking on a place** lets the browser find the way over the pieces it has and walk
there with ordinary steps. The server needs no path finding for players. The way leads round the exits that the
server has marked, unless the player clicked on one. If an exit on the way is marked only while walking,
the browser looks for another way.

**Players who meet** pass through each other. Two who stand still closer than 0.6 tiles
are moved apart slowly, never into a wall or a secret passage or down a ledge, and for at most five
seconds after they last walked, so that nobody can be pushed far. The server does this, and the browser shows
it like any other position.

### Others on the screen

The server sends the positions of everyone in sight who moves, in every tick. The
browser shows others 0.1 seconds late and glides from one position to the next, so that
one lost message is not seen. Where someone stops is also sent as an ordered message, so
that nobody is left standing in the wrong place.

What this changes for step 3: ranges for fighting, spells and picking up are distances,
not tiles, and "stepped on" means that the centre of the body has entered the tile.

## Limits and abuse

First values, in the settings unless the table says otherwise. Beyond a limit, the server refuses the request or ends the
connection; it never waits or lets a queue grow. Steps beyond the limit are ignored and
do not end a connection at once, because after a short break many arrive together. A
flood does end it: 2,000 messages on top of 200 a second.

| What | Limit |
| --- | --- |
| Connections: in all / for one address / not yet logged in for one address | 1000 / 20 / 5 |
| Time to log in after connecting | 30 s |
| Failed logins for one name from one address / for one address | 5 / 20 a minute |
| Size of a message from the browser | 4 KiB |
| Messages from the browser, without steps | 20 a second, 40 at once |
| Steps from the browser | 40 a second, 80 at once; the rest is ignored |
| Reports of corrections that count | 1 in 30 s for a connection, of at most 1200; the rest is ignored. Not in the settings |
| Requests for pieces and files of the page, one address | 500 at once, then 50 a second |
| Files of the page being sent: in all / for one address | 512 / 128 |
| Waiting for a slow browser | 256 KiB of ordered messages, or 10 s without progress |
| Nothing heard | 15 s. The server asks every 5 s and the browser answers, because browsers slow down the clocks of pages in the background |

- An address is a single IPv4 address or an IPv6 /64. Behind a proxy it is read from a
  header only if the settings name that proxy.
- The page's origin must be on the list, on both ways. There are no cookies, so another
  page cannot use a player's login.
- Every message is checked completely before the game sees it. The game gets small
  commands of its own, never Protobuf messages.
- There is no list of players. A limit for one name counts per address, so that nobody
  can lock someone else out.

## What is measured

The present metrics stay, with "quic-handshake" replaced. New ones:

| Metric | Answers |
| --- | --- |
| Tick time by part: walking, and telling players what changed. Writing to connections is outside the tick | Does it keep pace? |
| Connections by way (WebTransport, WebSocket) and why they ended | Is the fallback needed, and is something breaking? |
| Logins and returns, by result | Can people get in and come back? |
| Bytes and messages by kind; positions dropped | What does a player cost? |
| Pieces listed and fetched | Does the browser keep them? |
| Corrections, by size, which the browser counts and reports once a minute | Does walking feel right? |
| Limits reached, by limit | Is someone attacking, or a limit too low? |

No names, addresses, tokens or positions are in metrics or logs.

**Step 2 has kept its pace** when 500 simulated players walk in and around Brynknot for 30
minutes on the build machine, with a tick below 10 ms for 99 of 100, steady memory and no
connection lost.

## The web client with both protocols

Everything that is specific to Classic goes behind one interface, and the new server gets
a second implementation of it:

| | Classic | New server |
| --- | --- | --- |
| Connection and login | `session.ts` over the gateway | new |
| World | MAP packets and map pieces, put together by `compose.ts` | Tilewright pieces and live things |
| Moving | Classic's commands | steps with prediction |
| Drawing, sky, light, controls, windows | shared | shared |

- Both hand the drawing code the same description of tiles and things. What is new
  there is a place between tiles.
- The entry in the server list, or an address given by hand, says which protocol a
  server speaks. A page loads only the part it needs.
- Windows for what the new server cannot do yet, such as the inventory, stay hidden.
- Step 5 removes Classic's part by deleting its folder and the gateway.

The live site offers the new protocol to nobody until there is a public server.

## What goes where

| Repository | Gets |
| --- | --- |
| `tilewright-world` | Cutting pieces from a pack by rules that the game supplies, finding hidden rooms, line of sight, the movement rule in Go and TypeScript with shared test cases, and the reader of pieces for the browser |
| `atrinik/protocol` | The messages |
| `atrinik/server` | Atrinik's rules for pieces, accounts, connections, the game loop, who is told what |
| `atrinik/web-client` | The second connection and world, prediction, showing others |

The pack comes from the converter in `atrinik/content` as it is. Step 2 does not wait for
the switch in step 1. All code is written without reading Classic's code; its documents
and `web-client/docs/wire` are the only sources about it.

## Order of the work

Each line is one small PR, or one in each repository it names, and ends in something to
try. Lines with the same number can be made at the same time.

| # | Repository | What | Try it |
| --- | --- | --- | --- |
| 1 | `protocol` | Hello with features, login, return, sign of life; Go and TypeScript from one source | A command writes messages in Go and reads them in Node, and the reverse |
| 1 | `tilewright-world` | Line of sight, then pieces and hidden rooms, with a reader for the browser | A command cuts Brynknot and lists sizes and hidden rooms; a test page draws one piece |
| 1 | `tilewright-world` | Bodies and the movement rule in Go and TypeScript | A test page: a circle walks between walls and trees |
| 1 | `web-client` | Classic's part behind the interface; nothing changes for players | The game as before |
| 2 | `server` | WebSocket, accounts, login, return, limits. The old publisher goes | Log in with a small command-line client, cut the line, come back |
| 3 | `protocol` | List of pieces, live things, steps, positions | As 1 |
| 4 | `server` | Loads the pack, hands out pieces, says where the player is | The command-line client fetches Brynknot |
| 5 | `server` | The game loop: one player walks, with doors, barriers and exits | The command-line client walks from the street into the tavern |
| 5 | `web-client` | Log in to the new server and see Brynknot, with the art of the pack's release | Look around in the browser |
| 6 | `web-client` | Walk, with prediction, doors, stairs and clicks | **One person walks through Brynknot** |
| 7 | `server`, then `web-client` | Other players, by sight; fading; standing apart | **Two people walk there together**, in two browsers on one computer |
| 8 | `server` | Certificate files, the setting for a proxy (which must pass on `Host` unchanged), serving the page from a folder, instructions for a private server | A friend joins from elsewhere |
| 9 | `server`, then `web-client` | WebTransport with its own certificate where needed, and the WebSocket fallback | The same on a bad connection, compared |
| 10 | `server` | 500 simulated players and the remaining metrics | The measurement of "kept its pace" |

The first PR is **`feat(proto): add the browser play protocol`** in `atrinik/protocol`.

## Smaller open points

Each has a default, so none stops the work.

| Point | Default until decided |
| --- | --- |
| What a disconnected character looks like to others | It stands still, without a mark |
| Body sizes, 0.3 for characters and 0.35 for things | As above; judged by walking in Brynknot |
| Is a diagonal gap between two trees meant to be a way through? | Yes, as in Classic |
| Which places without a normal way in are hidden on purpose | All count as hidden |
| Places where the ground is missing | Blocked. Falling to the level below comes later if the world needs it |
| Can someone at a wall's end look around it with less than half the body? | No, sight goes from centre to centre |
| Does a page in the background stay connected? | It should, as it only answers. Tested in PR 5 |
| Night: do creatures in the dark stay unseen? | Step 3, with creatures |
| WebTransport in Safari | Tested in PR 9. Until it works there, Safari uses WebSocket |
| Does the page offer both protocols in one server list, or is there a second page? | One list |

## Not in step 2

Items, creatures, fighting, chat, saving positions, registering in the browser, the public
server list, and any change to the live site or server.
