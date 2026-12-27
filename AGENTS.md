# autorepair-agent — repository rules

Delta only. The global agent rules and the `engineering-standards` skill (Go
reference) apply in full; this file records what is specific here.

- Design gates: `docs/requirements.md` → `docs/architecture.md` →
  `docs/implementation.md`. Behaviour changes start at requirements; approval is
  recorded there before code.
- `make check` (lint → suppressions → vuln → test → race → cover ≥ 70 %) is the
  gate and must pass before a commit that touches Go code.
- Import rule: `internal/**` never imports `adapters/**`; the framework must not
  learn what a target is. A test enforces it.
- The model is untrusted: its output is data. Patches go through surface checks
  before they are ever applied; sandboxes get no credentials and no network
  except the brokered sockets.
