# autorepair-agent — implementation plan

Status: **draft — gate 3** (2026-12-26). Implements `architecture.md`.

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

## D. Work order

| # | Step | Gate |
|---|---|---|
| 1 | Scaffold from `go-template`: module, Makefile, lint config, pinned tools, AGENTS.md | done |
| 2 | `internal/core`: `Step(Session, Event, now, Budgets)` + invariants + fake clock | after scaffold |
| 3 | `internal/upstream`: normalisation, matcher, calibration command over a saved corpus | core done |
| 4 | `internal/sandbox`: podman runner, brokered model and search sockets | matcher done |
| 5 | `internal/store`: versioned session, audit log, retention, crash recovery | core done |
| 6 | `adapters/dogebot`: probe, error reading (Lavalink log), remedies, updates, harness | sandbox done |
| 7 | Cut the live Yveltal loop over to `autorepaird`; retire the per-minute timer | all above |

## E. Test strategy

| Layer | Test |
|---|---|
| core | table tests with a fake clock; properties: budget never exceeded, phase 4 always returns to detect, spent budget never resets |
| matcher | golden corpus, threshold regression |
| ports/adapter | in-memory fake adapter |
| sandbox | `//go:build integration`, skipped without podman |
| boundary | a test asserting no secret name reaches a container spec |
