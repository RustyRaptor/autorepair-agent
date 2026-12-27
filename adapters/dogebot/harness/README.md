# Workspace regression harness

Ported from the retired `music-repair` tool. Two scripts, both run by the
controller in the trusted cipher image (`localhost/dogebot-yt-cipher:bun-912033c`):

| Script | Job |
|---|---|
| `fixtures.ts` | fetches the player scripts the expected answers need into `/fixtures` (the only step allowed network) |
| `regression.ts` | runs the solver against `/fixtures` and compares exact outputs |

`test_command` for `~/.config/autorepair/config.json` on Yveltal:

```json
[
  "podman", "run", "--rm", "--network=none",
  "-v", "/home/ziadarafat/src/yt-cipher:/app:ro",
  "-v", "/home/ziadarafat/.local/state/autorepair/fixtures:/fixtures:ro",
  "-v", "/home/ziadarafat/src/autorepair/adapters/dogebot/harness:/harness:ro",
  "localhost/dogebot-yt-cipher:bun-912033c", "bun", "/harness/regression.ts"
]
```

Refresh the fixtures first (network allowed, run by hand or by a timer):

```sh
podman run --rm -v ~/.local/state/autorepair/fixtures:/fixtures \
  -v ~/src/autorepair/adapters/dogebot/harness:/harness:ro \
  localhost/dogebot-yt-cipher:bun-912033c bun /harness/fixtures.ts
```

Path note: both scripts are written for the container layout (`/app`, `/fixtures`,
`/harness`), which is why the command mounts them rather than running them from
the workspace directly.
