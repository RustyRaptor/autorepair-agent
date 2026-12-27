# autorepair-agent

A domain-agnostic self-repair agent. It watches a target system, tries cheap
deterministic remedies first, then searches upstream for a fix, and only when
both fail asks a language model to write one — always sandboxed, always
reversible, always reported.

The first adapter is Discord music playback (`dogebot` + Lavalink + EJS).

## Design documents

- [requirements.md](requirements.md) — the phase 0-4 model, budgets, non-functional requirements (gate 1, approved)
- [architecture.md](architecture.md) — layout, phase machine, adapter ports, sandboxes, rollback (gate 2, draft)

## Status

Design stage. The working prototype for the music case lives in the private
dogebot repository and will be restructured behind the adapter contract.
