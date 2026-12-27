// Controller-owned, mounted read-only. Agent cannot replace tests/expected answers.
import { getFromPrepared, preprocessPlayer } from "/app/ejs/src/yt/solver/solvers.ts";
const cases = await Bun.file("/fixtures/cases.json").json();
let checked = 0;
for (const test of cases) {
  const source = await Bun.file(`/fixtures/${test.player}-${test.variant}.js`).text();
  const solvers = getFromPrepared(preprocessPlayer(source));
  for (const mode of ["n", "sig"] as const) {
    for (const step of test[mode] ?? []) {
      if (solvers[mode]?.(step.input) !== step.expected) {
        throw new Error(`Regression: ${test.player}-${test.variant}-${mode}`);
      }
      checked++;
    }
  }
}
console.log(`PASS: ${cases.length} players/variants, ${checked} exact challenge outputs`);
