import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

// Deliberately checks only job-level declarations in this workflow, not arbitrary
// YAML. A DSN on a later smoke step cannot satisfy a test job's environment.
function assertTestDatabase(source, name) {
  const start = source.indexOf(`  ${name}:\n`);
  assert.notEqual(start, -1, `missing job ${name}`);
  const rest = source.slice(start + `  ${name}:\n`.length);
  const next = rest.search(/^  [\w-]+:\s*$/m);
  const job = next < 0 ? rest : rest.slice(0, next);
  const services = job.match(/^    services:\n((?:      [^\n]*\n|\n)*)/m)?.[1] ?? "";
  assert.match(services, /^      postgres:\s*$/m, `${name}: missing PostgreSQL service`);
  assert.match(services, /image: postgres:[^\s]+@sha256:[a-f0-9]{64}/, `${name}: pin the service image`);
  assert.match(services, /--health-cmd "pg_isready -U sovereign -d sovereign"/, `${name}: missing readiness check`);
  assert.match(services, /5432:5432/, `${name}: missing published database port`);
  const env = job.match(/^    env:\n((?:      [^\n]*\n|\n)*)/m)?.[1] ?? "";
  assert.match(env, /^      TEST_POSTGRES_DSN: postgres:\/\/sovereign:sovereign@127\.0\.0\.1:5432\/sovereign\?sslmode=disable\s*$/m,
    `${name}: test DSN must be job-level, not only on a later smoke step`);
  assert.doesNotMatch(job, /docker run[^\n]*--name sovereign-pg/, `${name}: do not start a second database on the same port`);
}

const valid = `jobs:
  example:
    services:
      postgres:
        image: postgres:18-alpine@sha256:${"a".repeat(64)}
        ports:
          - 5432:5432
        options: --health-cmd "pg_isready -U sovereign -d sovereign"
    env:
      TEST_POSTGRES_DSN: postgres://sovereign:sovereign@127.0.0.1:5432/sovereign?sslmode=disable
    steps:
      - run: go test ./internal/db
`;

test("accepts a pinned, health-checked database available to all test steps", () => {
  assertTestDatabase(valid, "example");
});

test("a DSN provided only on the smoke step does not cover earlier tests", () => {
  const broken = valid.replace("    env:\n      TEST_POSTGRES_DSN:", "    steps:\n      - name: smoke\n        env:\n          TEST_POSTGRES_DSN:");
  assert.throws(() => assertTestDatabase(broken, "example"), /test DSN must be job-level/);
});

test("missing readiness and duplicate startup are rejected", () => {
  assert.throws(() => assertTestDatabase(valid.replace("pg_isready", "echo"), "example"), /missing readiness/);
  assert.throws(() => assertTestDatabase(valid + "      - run: docker run -d --name sovereign-pg\n", "example"), /second database/);
});

test("a missing service or floating image cannot satisfy the database contract", () => {
  const missing = valid.replace(/^    services:\n[\s\S]*?(?=^    env:)/m, "");
  assert.throws(() => assertTestDatabase(missing, "example"), /missing PostgreSQL service/);
  const floating = valid.replace(/@sha256:[a-f0-9]{64}/, "");
  assert.throws(() => assertTestDatabase(floating, "example"), /pin the service image/);
});

test("all PostgreSQL-consuming Go suites have a database before tests start", () => {
  const source = readFileSync(new URL("../.github/workflows/ci.yml", import.meta.url), "utf8").replace(/\r\n/g, "\n");
  for (const name of ["go", "race", "postgres-integration"]) assertTestDatabase(source, name);
});

test("Windows E2E uses its native database instead of a Linux-only container", () => {
  const source = readFileSync(new URL("../.github/workflows/ci.yml", import.meta.url), "utf8").replace(/\r\n/g, "\n");
  const job = source.match(/^  c-implant-e2e:\n([\s\S]*?)(?=^  verify:)/m)?.[1] ?? "";
  assert.match(job, /runs-on: windows-2025/);
  assert.match(job, /Start-Service -Name \$serviceName/);
  assert.match(job, /\$env:PGBIN/);
  assert.match(job, /ON_ERROR_STOP=1/);
  assert.match(job, /--owner=sovereign/);
  assert.doesNotMatch(job, /docker (?:run|exec)/);
  assert.match(job, /run: \.\/scripts\/e2e-c-implant-local\.ps1/);
});
