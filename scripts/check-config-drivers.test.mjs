import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { analyzeSource, SOURCES } from "./check-config-drivers.mjs";

test("an unquoted unknown driver is reported", () => {
  assert.match(analyzeSource("t.yaml", "database:\n  driver: mysql\n")[0], /t\.yaml:2: driver "mysql"/);
});

test("a quoted unknown driver in a heredoc is reported", () => {
  assert.equal(analyzeSource("setup.sh", '  driver: "mysql"\n').length, 1);
});

test("legacy postgres is rejected", () => {
  assert.match(analyzeSource("t.yaml", "database:\n  driver: postgres\n")[0], /driver "postgres"/);
});

test("sqlite passes", () => {
  assert.deepEqual(analyzeSource("t.yaml", "database:\n  driver: sqlite\n  path: data/db/sovereign.db\n"), []);
});

test("a commented-out legacy example is not an active declaration", () => {
  assert.deepEqual(analyzeSource("t.yaml", "  # driver: postgres\n  driver: sqlite\n"), []);
});

test("a source with no active declaration is reported", () => {
  assert.match(analyzeSource("t.yaml", "# driver: sqlite\n")[0], /no active database.driver/);
});

test("every tracked template and generator declares a supported driver", () => {
  const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
  for (const name of SOURCES) {
    assert.deepEqual(analyzeSource(name, readFileSync(join(root, name), "utf8")), [], name);
  }
});
