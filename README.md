# autorepair-agent

A domain-agnostic self-repair agent. It watches a target system, tries cheap
deterministic remedies first, then searches upstream for a fix, and only when
both fail asks a language model to write one — always sandboxed, always
reversible, always reported.

The first adapter is Discord music playback (`dogebot` + Lavalink + EJS).

## Design documents

- [docs/requirements.md](docs/requirements.md) — the phase 0-4 model, budgets, non-functional requirements (gate 1, approved)
- [docs/architecture.md](docs/architecture.md) — layout, phase machine, adapter ports, sandboxes, rollback (gate 2, approved)
- [docs/implementation.md](docs/implementation.md) — build plan and the gate each step must pass (gate 3, draft)

## Status

Design stage. The working prototype for the music case lives in the private
dogebot repository and will be restructured behind the adapter contract.
