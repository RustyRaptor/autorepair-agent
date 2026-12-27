# autorepair-agent — architecture

Status: **gate 2 approved 2026-12-26** (A1 decided: adapters compiled in). Implements `requirements.md` rev 2.
Repository: `github.com/RustyRaptor/autorepair-agent`.

## 1. Repository layout

```
cmd/autorepaird/       the long-running daemon (owns the schedule)
cmd/autorepairctl/     status · pause · resume · force-phase · reset-incident
internal/core/         pure phase machine, budgets, incident model, scheduler maths
internal/ports/        adapter interface and value types
internal/upstream/     issue/PR fetch, error normalisation, fuzzy matcher
internal/llm/          phase 3 and phase 4 prompts, tool contracts, answer parsing
internal/sandbox/      rootless podman runner, brokered tool sockets, workspaces
internal/store/        state, audit log, attempt retention, crash recovery
internal/notify/       the single notification channel port
adapters/dogebot/      the music adapter (the only code that knows dogebot)
docs/                  requirements · architecture · implementation
```

Import rule, enforced by a test and `depguard`: `internal/**` never imports
`adapters/**`; only `cmd/` wires them together. That is what makes N-1 real.

## 2. Domain model

| Value | Meaning |
|---|---|
| `Incident` | one failure episode: id, opened/closed timestamps, failure class, signature matched, normalised error text, metadata (adapter-defined, e.g. video id) |
| `Phase` | `Detect` (0), `Recover` (1), `SearchDeterministic` (2), `SearchLLM` (3), `PatchLLM` (4) |
| `Attempt` | one execution inside a phase: phase, index, started, outcome, action taken, model cost |
| `Budget` | per phase: max attempts + interval. Config, never code |
| `Session` | `{Phase, AttemptsInPhase, NextDue, IncidentID, ConsecutiveFailures}` — persisted, versioned |

Default budgets from the requirements: detect every 2 h; phase 1: 3 × 5 h;
phase 2: 3 × 5 h; phase 3: 2 × 10 min; phase 4: 5 production patches.

## 3. Phase machine (functional core)

Pure function, no clock, no I/O:

```go
func Step(s Session, ev Event, now time.Time, b Budgets) (Session, Action, error)
```

| Event | Effect |
|---|---|
| `ProbePassed` | close incident, `Healthy(now)`, phase → Detect, next due +2 h |
| `ProbeFailed{class, text}` | open or extend incident, phase 0 → 1 |
| `AttemptFailed` | phase attempt count +1; next due + interval; exhausted → next phase, count 0 |
| `AttemptSucceeded` | reset to Detect, close incident, next due +2 h |
| `RolledBack{prodError}` | stay in phase 4, feed the production error into the next attempt, count +1 |

Invariants the tests must hold: budgets are never exceeded; phase 4 always
returns to phase 0; a spent budget never resets on restart; the scheduler never
schedules two attempts at once.

`Action` is a small sealed value: `{Kind: probe|remedy|search|askModel|sandboxPatch|notify, Payload}`.
The shell maps an `Action` to port calls — the core never performs one.

## 4. Adapter port contract

```go
type Adapter interface {
    Name() string
    Probe(ctx) (Health, error)                    // real playback check
    Errors(ctx, since) ([]Failure, error)         // normalised failure text + class
    Remedies() []Remedy                           // ordered; Kind: update|restart|cache|...
    Apply(ctx, Remedy) error
    Upstreams() []Upstream                        // repos to search (EJS for music)
    Workspace(ctx, Incident) (Workspace, error)   // checkout + test command + limits
    ChangeSurface() []string                      // paths a patch may touch
    Notify(ctx, Event) error                      // the one channel
}
```

`Failure` carries `Class` (`client-failure` | `ejs-challenge` | `unknown`), the
raw `Text` and a normalised `Signature`. The dogebot adapter reads Lavalink's
exception block next to the bot's failure event (see requirements §6.1) — that
is the Q3 finding: today's failure is an `AllClientsFailedException`, which must
route to phase 1, not to an EJS search.

## 5. Upstream search and matching (phase 2, no LLM)

1. Fetch issues updated in the last 30 days, then PRs, from `Upstreams()`.
2. Normalise the error text: lowercase, drop ids/urls/timestamps, keep the
   distinctive phrases (see the signature table).
3. Score with token-set + trigram similarity; the threshold is a config value
   produced by `cmd/autorepair-calibrate`, which replays a saved corpus of real
   issues and reports precision/recall per threshold. The chosen value and its
   metrics are committed with the code (F-2.2).
4. Order: issues → PRs referencing the issue → PRs directly → phase 3.

## 6. LLM boundary (phases 3 and 4)

Two sandboxes, both rootless podman with `--network=none` and no credentials:

| Sandbox | Tools |
|---|---|
| search (phase 3) | read issue/PR text, `select-pr`, `fetch-patch`, `search-issues(terms, filters)` |
| patch (phase 4) | read the repo, write a patch, `apply`, `test`, `web-search(query)`, plus every prior phase result |

Tools are brokered by the controller over Unix sockets, the same pattern as the
model relay already in production: the container talks to a socket, the
controller enforces the endpoint, the budget and the allowed query hosts
(N-5, N-11). Nothing in a sandbox has ambient network or a secret.

Phase 3 and phase 4 output crosses back as data: a PR number, or a patch that
must pass `ValidatePatch`-style surface checks before it is ever applied.

## 7. Promotion and rollback (N-6)

```
plan → journal(previous, next) → apply → canary → commit | rollback
                                    ↓ death
                        recovery on daemon start rolls back
```

A canary failure returns the production error to phase 4 as
`RolledBack{prodError}`, so the next model attempt starts from the real
failure. Five production patches, then notify and reset to phase 0.

## 8. Scheduling and process model (Q7)

One `autorepaird` per host: systemd `Type=simple`, `Restart=always`, plus an
internal scheduler. `NextDue` and every attempt count live in persisted state,
so a restart never resets a budget. Single instance enforced by `flock`.
`autorepairctl` reads the state file (and a control socket for pause/force).

## 9. Observability

`state.json` (versioned), an append-only audit log with one line per action,
per-attempt directories with their inputs and outputs, retention of the last N
attempts, and `autorepairctl status` answering phase, attempt, next due, and
incident.

## 10. Testing strategy

| Layer | Test |
|---|---|
| core phase machine | table tests with a fake clock; property tests: budget never exceeded, always returns to Detect |
| matcher | golden corpus + threshold regression |
| ports | in-memory adapter fake |
| sandbox | `//go:build integration`, skipped when podman is absent |
| secrets and network boundary | review + a test asserting no secret name reaches a container spec |

## 11. Mapping to requirements

F-0.x → detect action · F-1.x → remedy/update actions · F-2.x → upstream ·
F-3.x and F-4.x → llm + sandbox · F-5.x → store + notify · N-1 → import rule ·
N-2 → §4 · N-3 → core has no model port in phases 0–2 · N-4/N-5 → §6 ·
N-6 → §7 · N-7 → §2 budgets · N-8 → §9 · N-9 → §10 · N-10 → gate ·
N-11 → §6 brokered search.

## 12. Decisions taken at gate 2

**A1 — adapters are compiled in.** An adapter is a Go package under
`adapters/<name>` whose constructor is called from `cmd/autorepaird`; one binary,
type-safe ports, no runtime plugin API. Rejected: separate adapter binaries
behind gRPC, which buys independent deploys at the cost of a protocol, its
versioning and a second process per adapter. Music is one adapter on one host;
add the RPC seam only when a second host needs an adapter.

**A2 — the phase machine is a pure function over a persisted `Session`.** No
clock, no I/O; `Step(Session, Event, now, Budgets)` returns the next session and
one `Action`. The shell maps actions to ports. This is what makes the budgets
and the phase transitions testable without a daemon.
