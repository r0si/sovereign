import test from "node:test";
import assert from "node:assert/strict";
import { missingGates } from "./check-gate-parity.mjs";

const sourceOnly = {
  scripts: {
    "check:css": "node check-css.mjs",
    "check:aria": "node check-aria.mjs",
    "check:bundle": "node check-bundle.mjs",
    "check:webdist": "node check-webdist.mjs",
    "check:coverage": "node check-coverage.mjs",
    "check:audit": "node check-audit.mjs",
    check: 'concurrently "npm:check:css" "npm:check:aria"',
    "check:pre": 'concurrently "npm:check:css" "npm:check:aria"',
  },
};

test("source-only checks must run in both aggregate lists", () => {
  assert.deepEqual(missingGates(sourceOnly), []);
});

test("a gate omitted from check:pre is reported", () => {
  const pkg = structuredClone(sourceOnly);
  pkg.scripts["check:pre"] = 'concurrently "npm:check:css"';
  assert.deepEqual(missingGates(pkg), ["check:pre:check:aria"]);
});

test("a new source-only gate is reported until both lists include it", () => {
  const pkg = structuredClone(sourceOnly);
  pkg.scripts["check:contrast"] = "node check-contrast.mjs";
  assert.deepEqual(missingGates(pkg), [
    "check:check:contrast",
    "check:pre:check:contrast",
  ]);
});


test("npm run spelling is accepted in aggregate commands", () => {
  const pkg = structuredClone(sourceOnly);
  pkg.scripts.check = "npm run check:css && npm run check:aria";
  pkg.scripts["check:pre"] = "npm run check:css && npm run check:aria";
  assert.deepEqual(missingGates(pkg), []);
});
