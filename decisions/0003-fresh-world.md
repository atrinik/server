# ADR 0003: launch with a fresh replacement world

Status: replaced in part on 2026-12-24. The owner decided that players keep their
Classic accounts and characters; [ADR 0007](0007-play-one-area.md#classic-characters)
says what that needs. No longer true below: that everybody starts anew, that there is no
importer, that Classic's storage is never opened, and that players are told so. A
program reads copies of it. Still true: Classic's files are never changed, both worlds
stay apart after the switch, and what is said about privacy.

The replacement starts with new accounts, credentials, characters, inventory,
quests, achievements, property/community state, roles, bans, and mutable world
state. M1 creates no classic-state importer and makes no credential-
compatibility promise. Authored maps/content remain versioned external inputs,
not mutable classic state.

Classic storage is never opened or changed by the replacement. Operators retain
the classic service and its backups under their existing access/retention
policy during the cutover window. Users receive advance notice that replacement
accounts are new and classic credentials must not be reused.

Rollback before replacement writes are accepted simply restores the separately
operated classic endpoint. After replacement users create state, rollback may
restore service availability but never merges that state into classic; the two
worlds remain independent. The production go/no-go requires a rehearsal,
verified backups, a named operator, data-retention approval, and thresholds for
error rate, state durability, and authentication readiness.

No credential, account, network identity, or personal record enters logs,
metrics, traces, fixtures, issue artifacts, or migration reports. This decision
lets the SQLite domain model proceed without inherited identifiers or password
formats and closes importer work for M1/M6 unless product policy explicitly
changes.
