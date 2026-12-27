// This fetch-only script runs in the unchanged baseline image, never candidate code.
import { tests, players } from "/app/ejs/src/yt/solver/test/tests.ts";
const cases = tests.flatMap(test => [...(test.variants ?? players.keys())].map(variant => ({
  ...test, variant, path: players.get(variant)
})));
cases.push({ player: "05a4ffc0", variant: "main", path: players.get("main"), n: [
  {input: "zyfc6LXJJ_Fc8A16e", expected: "E6D9M3x4irRUjQ"},
  {input: "urAtKdZDQ_49CNnoM", expected: "xn3bLr-jLoyXLw"},
  {input: "HgPp0e5U6Rhfmwvzc", expected: "YjxvbUzUN8UHrw"}
] });
await Bun.write("/fixtures/cases.json", JSON.stringify(cases));
for (const test of cases) {
  const path = `/fixtures/${test.player}-${test.variant}.js`;
  if (await Bun.file(path).exists()) continue;
  const response = await fetch(`https://www.youtube.com/s/player/${test.player}/${test.path}`);
  if (!response.ok) throw new Error(`Fixture unavailable: ${test.player}-${test.variant}`);
  await Bun.write(path, response);
}
console.log(`Fetched ${cases.length} trusted player fixtures`);
