# Security policy

Report vulnerabilities privately through GitHub Security Advisories for
`atrinik/server`. Do not include credentials, private player data, packet
payloads, or production state in a public issue.

The server listens for players on its own computer only, unless it has a certificate (TLS 1.3)
or the operator names a web proxy that has one. Besides, it gives out pieces of the world, the release
of their art and, if the operator names its folder, the page, and nothing else:
no metrics, diagnostics or profiling. Diagnostics require a
configured token, constant-time comparison, and a local console or localhost-only
authenticated adapter.

- **Passwords** are stored with Argon2id (19 MiB, 2 passes) and a salt of their own. A wrong
  password and an unknown name get the same answer after the same work.
- **Tokens** for coming back are random, are kept only as a hash and only in memory, and
  change each time. A login with the password ends all earlier ones.
- **The accounts directory** must belong to the server's user alone: owner-only modes on
  POSIX, a protected DACL for the current user on Windows. Otherwise the server does not
  start.
- **Pages** must be on an exact list. The same host name is not enough, because any
  name can be made to point to the player's own computer.
- **A proxy** is named by exact IP address, and nobody else may connect then. Only the last address in
  its `X-Forwarded-For` counts; `Forwarded`, `X-Real-IP` and `X-Forwarded-Host` never do.
  What it exchanges with the server is not encrypted, so the way between them must be private.
- **WebTransport** has the same list of pages, the same limits and the same logins as a WebSocket; each address's connections of
  both kinds count together. Before the server keeps anything for a new connection, its sender proves that
  answers reach it. Whoever has not opened the game's stream 5 seconds after the handshake is cut, and the handshake may take 10. All that arrives counts, also what
  nobody reads. Without `-certificate` it listens on this computer only, with a certificate whose key never leaves the memory.
- **The certificate's key** is only read, and nothing from inside the files gets into a message or the log.
- **The page's folder** is public. Links that lead out of it, hidden files and lists of files are refused.
- **Registering** needs an invite code of 80 random bits, of which only a hash is stored. Every attempt counts like a failed login. Without a
  valid code the answer never depends on the name.
- **A character's name** is the one thing that tells of characters nobody sees, by being taken. An account hears that at most five times a
  minute. The login name is told to nobody.
- **Backups** and the copy that an upgrade makes are readable only for the user who made them. They hold what the
  database holds: login names, hashes of passwords, and characters.
- **The world** has secrets, so the server sends only what a list of rules lets through.
  Hidden rooms are never mentioned to who is not inside, and never written to the log. The file with
  the world is checked before it is used, and must come from the operator.
- **Every limit refuses or ends**; none waits without a bound or lets a queue grow. An address is
  one IPv4 address or an IPv6 /64. What a connection sends is limited in messages and in
  bytes, and the server closes the line itself when a browser does not answer a goodbye
  within 3 seconds.

Logs and traces exclude passwords, tokens, salts, private keys, unrestricted
chat/dialog, account/player names, raw network addresses, arbitrary errors, and
unclassified string fields. Metrics admit only registered enum labels. Security
audit events have restricted operator access and retention and are never
gameplay state. Mutable state directories are supplied by the operator;
adapters must use secure rooted file operations and must not follow untrusted
links outside that root.

The server does not read classic databases, import classic credentials, or mutate
classic state. Players will keep their Classic characters by an import that is not built yet; see
[ADR 0007](decisions/0007-play-one-area.md#classic-characters). Operational rollback keeps the two worlds separate.
