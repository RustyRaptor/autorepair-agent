# Phase-2 matcher calibration

`cmd/autorepair-calibrate` replays a saved corpus of upstream issues and PRs
against labelled error texts. Corpus: `testdata/ejs_corpus.json` (85 yt-dlp/ejs
issues and PRs, fetched 2026-12-26). Cases: `testdata/ejs_cases.json` — one real
error line from each issue body that carries one, plus the real Lavalink
`AllClientsFailedException` text with **no** relevant issue, which the matcher
must not match.

```
85 candidates, 6 labelled cases

threshold  precision  recall   matched  correct
     0.20       0.20    0.83       25        5
     0.30       0.62    0.83        8        5
     0.50       0.83    0.83        6        5
     0.65       1.00    0.83        5        5
     0.70       1.00    0.83        5        5
     0.75       1.00    0.50        3        3
     0.80       1.00    0.17        1        1
```

Chosen: **0.65** (`upstream.DefaultThreshold`) — precision 1.00 with recall 0.83;
the client-failure text matches nothing at that threshold, which is what routes
it to phase 1 instead of an EJS search.

Limits, stated plainly: the corpus is small (6 labelled cases, one repository),
so the numbers are indicative, not proof. Re-run the calibration whenever the
corpus grows; a wrong match costs one sandbox test, which is why precision was
favoured over recall.
