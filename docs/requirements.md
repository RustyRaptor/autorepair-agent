# Self-repair framework — requirements (rev 2)

Status: **draft — awaiting approval at gate 1** (2026-12-26).
Supersedes rev 1 (single-purpose music repair). Wiki plan record:
`homelab/reference/projects/self-repair-requirements`.

## 1. Goal

A domain-agnostic **self-repair service**: watch a target system, try cheap
deterministic remedies first, then search upstream for a fix, and only when both
fail ask a language model to write one. Every change is sandboxed first,
reversible in production, and reported to a human channel.

Music repair for `dogebot` is the **first adapter**, not the framework. The same
phase machine must serve any target that can answer: "are you healthy?", "what
is your error?", "how do I restart/update you?", "where is my code and test
harness?".

## 2. Two layers

| Layer | Repo | Holds |
|---|---|---|
| Framework | **own repository** (name: open question Q1) | phase machine, port contracts, attempt/interval policy, upstream search (deterministic + LLM), sandbox runners, candidate testing, promotion/rollback, notifications, audit/state |
| Adapter | per target (`dogebot` for music) | health probe, error source, restart/update actions, declared components, change surface, test harness, upstream repositories, notification channel |

The framework is written once; an adapter is ~150 lines of ports plus config.

## 3. Phases

The phase machine is the framework's core. Each phase owns its own attempt count
and interval; exhausting a phase advances to the next; phase 4 always returns to
phase 0.

### Phase 0 — Detection (every 2 h)

| ID | Requirement | Verify |
|---|---|---|
| F-0.1 | The adapter's health probe runs every 2 hours, and on demand. | Test (scheduler) + canary |
| F-0.2 | A failure must carry the relevant error output (normalised text plus a failure class), not just a boolean. | Test (error capture) |
| F-0.3 | On failure: open an incident, persist it, and advance to phase 1. | Test (phase transition) |

### Phase 1 — Deterministic recovery (no LLM)

| ID | Requirement | Verify |
|---|---|---|
| F-1.1 | Query the declared components for available updates. | Test (port fake) |
| F-1.2 | When updates exist: notify the update channel, install, restart, re-probe. | Test + canary |
| F-1.3 | Adapter-declared non-update remedies (restart, clear cache, …) are attempted in a declared order. | Test (remedy order) |
| F-1.4 | Three attempts, 5 hours apart. All three failing advances to phase 2. | Test (schedule) |

### Phase 2 — Deterministic upstream search (no LLM)

| ID | Requirement | Verify |
|---|---|---|
| F-2.1 | Search issues updated in the past month for the incident's error text using fuzzy matching. | Test (matcher) |
| F-2.2 | The match threshold is calibrated offline against a corpus of real issues/PRs (open and closed) and the chosen value is recorded with its precision/recall. | Calibration report |
| F-2.3 | An issue match notifies the channel; open PRs referencing or claiming to fix that issue are then pulled and tested in a sandbox, and applied only if the test passes. | Test + canary |
| F-2.4 | With no issue match, run the same search over PRs directly (a PR can fix something before an issue exists). | Test (matcher) |
| F-2.5 | Three attempts, 5 hours apart, then phase 3. | Test (schedule) |

### Phase 3 — LLM-assisted search

| ID | Requirement | Verify |
|---|---|---|
| F-3.1 | The model may read issues and PRs only through a restricted tool surface. | Test + review |
| F-3.2 | Tools available: select a PR, fetch patch text from a comment, an issue or a PR. | Test (tool contracts) |
| F-3.3 | The model may choose its own search terms and filters. | Test (search port) |
| F-3.4 | Two attempts, 10 minutes apart, then phase 4. | Test (schedule) |

### Phase 4 — LLM-authored patch

| ID | Requirement | Verify |
|---|---|---|
| F-4.1 | The model receives everything known: incident, all prior phase results, issue/PR text and comments, candidate patches, and production error output from any failed attempt. | Test (context assembly) |
| F-4.2 | The model works in a sandbox: it may read repo code, docs, issues and PRs, run a configured web search, write a patch, apply it and run the tests. | Review + test |
| F-4.3 | The sandbox admits many iterate/test cycles per attempt (budgeted, not one shot). | Test (budget) |
| F-4.4 | A patch that fails in production is rolled back, and the model is given a fresh attempt including the production error. Five production attempts, then stop and notify failure. | Test + canary |
| F-4.5 | Success or terminal failure returns to phase 0 with the incident closed. | Test (reset) |

## 4. Cross-phase requirements

| ID | Requirement | Verify |
|---|---|---|
| F-5.1 | Notifications on the configured channel: updates applied, issue matched, phase entered, and terminal success or failure. | Test (notifier port) |
| F-5.2 | Every attempt is journaled: phase, inputs, action, outcome, model cost. | Review + test |
| F-5.3 | Phase, attempt counts and next-due time survive a restart; nothing restarts a spent budget. | Test (state round-trip) |
| F-5.4 | A manual override can force a phase, pause the loop, or reset an incident. | Test |

## 5. Non-functional requirements

| ID | Requirement | Verify |
|---|---|---|
| N-1 | The framework lives in **its own repository** (`RustyRaptor/autorepair-agent`) and has no code that knows about `dogebot`, Lavalink or Discord; those live in the adapter. | review (imports) |
| N-2 | An adapter implements a fixed port set: health probe, error source, remedy actions, update source, test harness, change surface, notifier, upstream repo list. | Test (contract) |
| N-3 | No LLM in phases 0–2; model spend happens only after deterministic search fails. | review |
| N-4 | Credentials stay in the controller; sandboxes never receive a key. | review |
| N-5 | Sandbox has no ambient network and no service control; any tool it needs (model, web search) is brokered by the controller. | review |
| N-6 | Every production change is journaled before it is applied and health-checked after; a failure rolls back. | Test (rollback) |
| N-7 | Every phase budget (attempts + interval) is configuration, and a terminal failure stops rather than loops. | Test |
| N-8 | Observability: persisted state, audit log, and a status command that answers "what phase, what attempt, next when". | Test |
| N-9 | Testability: the fuzzy matcher is calibrated offline; phase transitions are tested with fake ports and a fake clock. | Test |
| N-10 | The ETV Go gate holds: `make check` green (strict lint, govulncheck, `go test -race`, coverage ≥ 70 %). | `make check` |
| N-11 | Phase 4 web search is brokered through the controller (the sandbox has no network), with the allowed hosts and query budget declared in config. | Test + review |

## 6. Decisions taken at gate 1 (2026-12-26)

| # | Question | Decision |
|---|---|---|
| Q1 | Framework repository | Public GitHub repo **`RustyRaptor/autorepair-agent`** |
| Q2 | Components in scope | **EJS first**; bot and system restart are in phase 1's scope too. Other components are analysed later |
| Q3 | Which error output feeds the matcher | Resolved by probing: see §6.1 |
| Q4 | Phase 4 web search | **Brokered tool over the Unix socket** (no ambient network in the sandbox) |
| Q5 | Auto-apply a phase 2/3 PR | **Yes**, with the sandbox test, the canary and a robust automatic rollback |
| Q6 | Notification channels | **One** channel for every phase |
| Q7 | Scheduling | **Long-running scheduled service** (own scheduler), not the per-minute user timer |

### 6.1 Error signatures to catch (Q3 finding)

Probing the running stack on 2026-12-27 showed the current failure is **not** an EJS failure at all:

```
dev.lavalink.youtube.AllClientsFailedException: (yts.version: 1.18.2) All clients failed to load the item.
  Client [TVHTML5] failed: The page needs to be reloaded.
  Client [WEB] failed: No supported audio streams available
```

`yt-cipher` logged nothing but cache lines, so the cipher was never the failing part. That means the
matcher needs signatures in **two families**, and they route to different phases:

| Family | Example text | Where it comes from | Phase it should open |
|---|---|---|---|
| Playback client failure | `AllClientsFailedException`, `The page needs to be reloaded`, `No supported audio streams available`, `Sign in to confirm`, `Requested format is not available` | Lavalink / youtube-source exception block | 1 (update or restart the plugin) before ever searching EJS |
| EJS challenge failure | `Error solving n challenge request`, `n challenge solving failed: Some formats may be missing`, `TypeError: a.addOnDisposeCallback is not a function`, `Signature solving failed` | cipher service / yt-dlp jsc error (upstream examples: yt-dlp/ejs#79) | 2 (search yt-dlp/ejs issues and PRs) |

Capture path today: the bot writes `/data/health/music-failure.json` with `kind` and a video id only — no text.
The text lives in the **Lavalink container log**. The music adapter therefore has to read the exception
block around the failure timestamp, not just the bot's event.

Still to probe (needs the sandbox): force a cipher-side failure (serve a broken player script to
`yt-cipher`) to confirm which signature reaches Lavalink, so a cipher failure is distinguishable from a
client failure by text alone.

## 7. Non-goals

- Repairing anything outside a registered adapter's declared change surface.
- Publishing issues, PRs or comments upstream.
- Bypassing or hard-coding a challenge/cipher answer.
- Model-driven changes in phases 0–2.

## 8. Approval

- [x] Gate 1 — requirements approved by the owner (2026-12-26)
- [ ] Gate 2 — architecture approved
- [ ] Gate 3 — implementation approved
