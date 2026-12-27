# Server provenance

This is the module-level source-of-design record required by the independent-
implementation policy. All M1 Go code and synthetic tests were authored anew
for the linked public issues. No historical MIT provenance grant is used.

| Destination | Source of design | Original material and fixtures | Owner |
| --- | --- | --- | --- |
| `cmd`, `internal/buildinfo`, `internal/config`, lifecycle shell | `atrinik/server#1` | New Go implementation and synthetic configuration/lifecycle tests | Server maintainers |
| `internal/domain`, `internal/kernel`, architecture test | `atrinik/server#3` | New contracts, queue, deterministic state harness, synthetic commands | Server maintainers |
| `migration/classic-behavior.json` | Canonical independently reviewed inventory at `atrinik/content@60a3a53c4e3e64293cdba21c91caf0c7a618764d` | Aggregate counts and digest only; no runtime script implementation or test content | Server/content maintainers |
| Fresh-state decision | `atrinik/server#5` | Product/operations decision; no classic records or credentials | Server maintainers |
| `internal/observability` | `atrinik/server#21` and Go/OpenTelemetry/OpenMetrics public APIs | New implementation and synthetic bounded-input tests | Server maintainers |
| `internal/playserver`, `internal/session`, `internal/accounts`, `internal/character`, `internal/saving`, `internal/limit`, `internal/privatedir`, `internal/passwordinput`, `cmd/play-client` | `decisions/0006-walk-around.md` and `0007-play-one-area.md`, `atrinik/protocol@v2.43.0` `spec/play.md`, the list of what a Classic character holds in `atrinik/content` (its pull request 313), RFC 6455, RFC 9106, the OWASP password storage guide | New Go implementation and synthetic tests; protocol-owned MIT types | Server maintainers |
| `internal/world`, the pieces and information in `internal/playserver` | `decisions/0006-walk-around.md` and `0007-play-one-area.md`, `atrinik/protocol@v2.43.0` `spec/play.md`, `tilewright-world@v0.42.0` `docs/spec/PIECE.md` | New Go implementation and synthetic tests. `rules.json` was written anew for the field names of `atrinik/content` `docs/WORLD_FIELDS.md`, and the looks of worn items follow its `docs/WORLD_LOOKS.md` | Server maintainers |
| `internal/game`, walking in `cmd/play-client` | `decisions/0006-walk-around.md` and `0007-play-one-area.md`, `atrinik/protocol@v2.43.0` `spec/play.md`, `tilewright-world@v0.42.0` `docs/WALKING.md` and `docs/PATHS.md`, and its packages `walk`, `nav` and `sight` | New Go implementation and synthetic tests | Server maintainers |
| `internal/looks` | `decisions/0011-look-choices.md`, `atrinik/protocol@v2.47.0` `spec/play.md`, `docs/WORLD_LOOKS.md` in `atrinik/content` | New Go implementation and synthetic tests | Server maintainers |
| `internal/world/testdata` | Made up for the tests; no game content | `generate.py` writes the source, `tilewright` 0.41.0 compiles it into the packs beside it. The same source gives the same bytes; the header of `generate.py` has the commands. This is checked by hand, because validation does not have that program | Server maintainers |

The server reads packs with the released MIT module `tilewright-world`. Its dependencies and
their licences are in `policy/dependencies.json`.

No Classic source, credentials or player state was read or copied for the login and
connection code. The server uses the generated bindings of the released MIT protocol
package and does not copy or hand-edit them. The Game Protocol 1 publisher that was here
until v1.24.0 is removed.

The external content inventory is evidence for replacement ownership and
burn-down, never an implementation specification. See `CONTRIBUTING.md` for the
required record when a future module or fixture is added.

The independent M1 history above does not impose a categorical ban on later
reuse of eligible historical Classic source. Independent implementation
remains the default when exact historical reuse cannot be proven. Under the
canonical
[`atrinik/atrinik` registry](https://github.com/atrinik/atrinik/blob/main/docs/PROVENANCE.md),
each selected, independently separable contribution must itself fit one
applicable row's “original past Atrinik contributions solely authored” scope.
Historical rows cannot be combined to cover a jointly authored contribution,
agent-generated output, or inseparable mixed work; later or agent-generated
material needs its own contemporaneous compatible rights. Complete,
rename-aware history, identity, embedded-material, separability,
transformation, reviewer, and destination-record evidence is required. Tests,
fixtures, generated output, assets, and dependency code receive no presumption
of coverage, and this source-reuse route does not permit GPL/AGPL dependencies
or bundles. The checked-in Classic distribution remains GPL-2.0-or-later; MIT
permission applies only to the exact selected destination material recorded by
the review.

`provenance/identity-reference.synthetic.json` demonstrates the canonical
privacy-preserving identity reference workflow for issue #386. It is newly
reviewer-signed synthetic evidence only: it grants no permission for real
material and copies neither the coordinator registry nor identity aliases. Its
immutable evidence reference pins coordinator commit
`6f6040212f0fa0cb6b8e4e695d1488a403d966be`, the squash merge of coordinator
PR #381 already reachable from canonical `origin/main`.
`tools/check-foundations.sh` always validates the local record shape. With an
explicit coordinator checkout it also performs bounded offline verification:

```sh
ATRINIK_COORDINATOR=/path/to/atrinik tools/check-foundations.sh
```

The record's `evidence_reference.url` is the immutable online permalink.
The default validation path loads current revocation state and reviewer
authority from trusted `origin/main`, then reads the pinned registry, schema,
and reviewer blobs without network access. The demonstration remains synthetic
and therefore cannot authorize real material.
