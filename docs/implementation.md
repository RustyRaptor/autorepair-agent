# autorepair-agent — implementation plan

Status: **gate 3 draft, awaiting owner approval** (2026-12-27). Implements `architecture.md`.

## A. Build versus off-the-shelf

| Component | Decision | Product | Why not the alternative |
|---|---|---|---|
| Scheduler | **In-house** (pure `Step` + daemon loop) | Go stdlib | a cron/timer unit cannot own per-phase budgets that survive restarts (Q7) |
| Sandbox | **Off-the-shelf** | rootless Podman, `--network=none`, read-only root | hand-rolled namespaces are a security liability |
| Agent runtime | **Off-the-shelf** | `@earendil-works/pi-coding-agent` in its own image | writing an agent loop is out of scope |
| Inference | **Off-the-shelf** | FreePi OpenAI-compatible API | a local model does not fit the GPU any more |
| Fuzzy matching | **In-house** (~80 lines, normalised token + trigram) | Go stdlib | pulling a search engine for one similarity score is heavier than the code |
| GitHub client | **Off-the-shelf** | plain `net/http` against the REST API | a full SDK for two endpoints |
| Notification | **In-house** | adapter port; the dogebot adapter posts to Discord | one channel only (Q6) |

## B. Language

Go for the daemon, core and adapters. Bun + TypeScript only inside the sandbox
image (pi SDK and the target's own test harness). No TypeScript domain logic.

## C. Gates

`make check` = suppressions → `golangci-lint` (strict) → `govulncheck` →
`go test -shuffle=on` → `go test -race` → coverage ≥ 70 %. Gate 1 and gate 2 are
approved; this document is gate 3.

## D. Work order (status 2026-12-27)

| # | Step | Status |
|---|---|---|
| 1 | Scaffold from `go-template` | done |
| 2 | `internal/core`: `Step(Session, Event, now, Budgets)`, budgets, invariants | done |
| 3 | `internal/upstream`: normalisation, matcher, calibration (`docs/calibration.md`) | done |
| 4 | `internal/broker` + `internal/llm`: brokered tools, phase-3 tools, phase-4 iterate loop | done |
| 5 | `internal/sandbox` + `internal/search`: isolation contract, brokered web search | done |
| 6 | `internal/promote`: journal, canary, rollback, production-error feedback | done |
| 7 | `adapters/dogebot`: classification and every `ports.Adapter` method | done (unit tests with fakes) |
| 8 | `internal/store`: versioned session, audit log, retention, crash recovery | **not built** |
| 9 | Wire `cmd/autorepaird`: load config, build the adapter, run the local scheduler loop | **not built** |
| 10 | Integration test on Yveltal: real podman sandbox + brokered model + web search | **not built** |
| 11 | Cut over from `dogebot-music-repair.timer` (see §F) | awaits gate 3 |

## F. Cutover plan (gate 3)

1. Build and install `autorepaird` on Yveltal beside the existing unit; it does
   not touch the timer yet.
2. Write `~/.config/autorepair/agent.toml`: adapter `dogebot-music`, containers,
   `HealthDir`, `WorkspaceDir`, `TestCommand`, `WebhookURL`, the model and
   search command settings. No secret in the file: the FreePi key stays in
   `~/.config/dogebot/freepi.env`, read by the daemon's unit.
3. Run one full cycle in dry-run (probe only) and compare its verdict with the
   current unit's `agent-check`.
4. Stop `dogebot-music-repair.timer`, enable `autorepaird.service`
   (`Type=simple`, `Restart=always`), confirm the first detect cycle at 2 h.
5. Keep the old unit file for one week as a rollback; its state file is left
   untouched so re-enabling it is a single `systemctl --user enable --now`.

## E. Test strategy

| Layer | Test |
|---|---|
| core | table tests with a fake clock; properties: budget never exceeded, phase 4 always returns to detect, spent budget never resets |
| matcher | golden corpus, threshold regression |
| ports/adapter | in-memory fake adapter |
| sandbox | `//go:build integration`, skipped without podman |
| boundary | a test asserting no secret name reaches a container spec |
