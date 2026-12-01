import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

function step(source, name) {
  const marker = `      - name: ${name}\n`;
  const offset = source.indexOf(marker);
  assert.notEqual(offset, -1, `missing step: ${name}`);
  const rest = source.slice(offset + marker.length);
  const next = rest.search(/^      - /m);
  return next < 0 ? rest : rest.slice(0, next);
}

const source = readFileSync(new URL("../.github/workflows/ci.yml", import.meta.url), "utf8").replace(/\r\n/g, "\n");

test("CI concurrency is isolated by workflow, event and ref without cancelling scheduled fuzz", () => {
  const concurrency = source.match(/^concurrency:\n((?:  [^\n]*\n)*)/m)?.[1] ?? "";
  assert.match(concurrency, /group: ci-\$\{\{ github\.workflow \}\}-\$\{\{ github\.event_name \}\}-\$\{\{ github\.ref \}\}/);
  assert.match(concurrency, /cancel-in-progress: \$\{\{ github\.event_name != 'schedule' \}\}/);
});

test("lint failure diagnostics run even when the debt gate fails", () => {
  const diagnostic = step(source, "Lint debt audit trail (full finding list)");
  assert.match(diagnostic, /^        if: \$\{\{ always\(\) \}\}$/m);
  assert.match(diagnostic, /for target in windows linux/);
  assert.match(diagnostic, /if \[ -f "\$report" \]/);
  assert.match(diagnostic, /jq -r/);
});

test("full lint reports are retained without failing when analysis produced no files", () => {
  const archive = step(source, "Preserve lint reports");
  assert.match(archive, /^        if: \$\{\{ always\(\) \}\}$/m);
  assert.match(archive, /uses: actions\/upload-artifact@[a-f0-9]{40}/);
  assert.match(archive, /lint-debt-windows\.json/);
  assert.match(archive, /lint-debt-linux\.json/);
  assert.match(archive, /retention-days: 7/);
  assert.match(archive, /if-no-files-found: warn/);
});

test("diagnostics do not weaken the original lint gate", () => {
  const gate = step(source, "Lint debt ceiling + mechanical linters at zero");
  assert.match(gate, /run: bash scripts\/check-lint-debt\.sh lint-debt-windows\.json lint-debt-linux\.json/);
  assert.doesNotMatch(gate, /continue-on-error|\|\| true|if: /);
});
