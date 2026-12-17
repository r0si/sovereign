#!/usr/bin/env node
// check-backend-gates.mjs — standalone runner for all Go backend, OpenAPI,
// README, and CI static gates (zero npm dependencies).
//
// Usage: node scripts/check-backend-gates.mjs

import { spawn } from "node:child_process";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const scriptsDir = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(scriptsDir, "..");

const GATES = [
  { name: "check:route-auth", steps: [["scripts/check-route-auth.mjs"]] },
  { name: "check:context-keys", steps: [["scripts/check-context-keys.mjs"]] },
  { name: "check:error-sanitization", steps: [["scripts/check-error-sanitization.mjs"]] },
  { name: "check:tx-queries", steps: [["scripts/check-tx-queries.mjs"]] },
  { name: "check:command-separators", steps: [["scripts/check-command-separators.mjs"]] },
  { name: "check:tenant-scope", steps: [["scripts/check-tenant-scope.mjs"]] },
  {
    name: "check:owner-scope",
    steps: [
      ["--test", "scripts/check-owner-scope.test.mjs"],
      ["scripts/check-owner-scope.mjs"],
    ],
  },
  { name: "check:mitre-coverage", steps: [["scripts/check-mitre-coverage.mjs"]] },
  { name: "check:runtime-paths", steps: [["scripts/check-runtime-paths.mjs"]] },
  { name: "check:discarded-results", steps: [["scripts/check-discarded-results.mjs"]] },
  { name: "check:http-status", steps: [["scripts/check-http-status.mjs"]] },
  { name: "check:guarded-clients", steps: [["scripts/check-guarded-clients.mjs"]] },
  { name: "check:goroutine-recovery", steps: [["scripts/check-goroutine-recovery.mjs"]] },
  { name: "check:test-stdio", steps: [["scripts/check-test-stdio.mjs"]] },
  { name: "check:etag-impl", steps: [["scripts/check-etag-impl.mjs"]] },
  {
    name: "check:config-drivers",
    steps: [
      ["--test", "scripts/check-config-drivers.test.mjs"],
      ["scripts/check-config-drivers.mjs"],
    ],
  },
  { name: "check:win7shim", steps: [["scripts/sync-win7shim.mjs", "--check"]] },
  { name: "check:persistence-methods", steps: [["scripts/check-persistence-methods.mjs"]] },
  { name: "check:audit-writes", steps: [["scripts/check-audit-writes.mjs"]] },
  { name: "check:binary-size", steps: [["--test", "scripts/binary-size.test.mjs"]] },
  { name: "check:openapi-envelope", steps: [["scripts/apply-openapi-envelope.mjs", "--check"]] },
  {
    name: "check:readme",
    steps: [
      ["scripts/gen-readme-facts.mjs", "--check"],
      ["scripts/check-readme-parity.mjs"],
    ],
  },
  { name: "check:ci-diagnostics", steps: [["--test", "scripts/ci-workflow-quality.test.mjs"]] },
];

function runNode(args) {
  return new Promise((resolvePromise) => {
    const child = spawn(process.execPath, args, {
      cwd: repoRoot,
      stdio: ["ignore", "pipe", "pipe"],
    });
    let out = "";
    let err = "";
    child.stdout.on("data", (chunk) => {
      out += chunk;
    });
    child.stderr.on("data", (chunk) => {
      err += chunk;
    });
    child.on("close", (code) => {
      resolvePromise({ code: code ?? 1, out, err });
    });
    child.on("error", (spawnErr) => {
      resolvePromise({ code: 1, out, err: `${err}\n${spawnErr.message}`.trim() });
    });
  });
}

async function runGate(gate) {
  const logs = [];
  for (const args of gate.steps) {
    const res = await runNode(args);
    if (res.out.trim()) logs.push(res.out.trim());
    if (res.err.trim()) logs.push(res.err.trim());
    if (res.code !== 0) {
      return { name: gate.name, ok: false, code: res.code, output: logs.join("\n") };
    }
  }
  return { name: gate.name, ok: true, code: 0, output: logs.join("\n") };
}

const MAX_PARALLEL = 8;
const results = new Array(GATES.length);
let cursor = 0;

async function worker() {
  while (true) {
    const idx = cursor++;
    if (idx >= GATES.length) return;
    results[idx] = await runGate(GATES[idx]);
  }
}

await Promise.all(Array.from({ length: Math.min(MAX_PARALLEL, GATES.length) }, () => worker()));

const failed = results.filter((r) => !r.ok);
for (const r of results) {
  const tag = r.ok ? "PASS" : "FAIL";
  console.log(`[${tag}] ${r.name}`);
  if (!r.ok && r.output) {
    for (const line of r.output.split(/\r?\n/)) {
      console.log(`       ${line}`);
    }
  }
}

console.log(`\nBackend gates: ${results.length - failed.length}/${results.length} passed`);
if (failed.length > 0) {
  console.error(`Failed gates: ${failed.map((f) => f.name).join(", ")}`);
  process.exit(1);
}
