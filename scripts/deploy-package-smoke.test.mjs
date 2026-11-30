import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  chmodSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const shellDeploy = readFileSync(join(root, "scripts/deploy.sh"), "utf8");
const powerShellDeploy = readFileSync(join(root, "scripts/deploy.ps1"), "utf8");
const packageSmoke = readFileSync(join(root, "scripts/ci-package-smoke.sh"), "utf8");

function executable(path, content) {
  writeFileSync(path, content);
  chmodSync(path, 0o755);
}

function runShellDeploy({ tls, failPath = "", startFailure = false }) {
  const fixture = mkdtempSync(join(tmpdir(), "sovereign-deploy-test-"));
  const scripts = join(fixture, "scripts");
  const bin = join(fixture, "bin");
  const log = join(fixture, "probes.log");
  const pids = join(fixture, "pids.log");
  mkdirSync(scripts);
  mkdirSync(bin);
  for (const tool of ["go", "node", "npm"]) {
    executable(join(bin, tool), "#!/usr/bin/env bash\nexit 0\n");
  }
  writeFileSync(join(scripts, "deploy.sh"), shellDeploy);
  writeFileSync(join(fixture, "config.yaml"), `server:\n  host: 127.0.0.1\n  port: 18111\n${tls === undefined ? "" : `  tls_enabled: ${tls}\n`}database:\n  port: 5432\n`);

  const previous = `#!/usr/bin/env bash\necho previous\necho $$ >> "$SERVER_PID_LOG"\ntrap 'exit 0' TERM INT\nwhile :; do sleep 1; done\n`;
  const candidate = startFailure
    ? `#!/usr/bin/env bash\necho candidate-start-failure\necho $$ >> "$SERVER_PID_LOG"\nexit 1\n`
    : `#!/usr/bin/env bash\necho candidate\necho $$ >> "$SERVER_PID_LOG"\ntrap 'exit 0' TERM INT\nwhile :; do sleep 1; done\n`;
  executable(join(fixture, "sovereign-server"), previous);
  executable(join(bin, "pwsh"), `#!/usr/bin/env bash\ncat > sovereign-server <<'BINARY'\n${candidate}BINARY\nchmod +x sovereign-server\n`);
  executable(join(bin, "pgrep"), "#!/usr/bin/env bash\nexit 1\n");
  executable(join(bin, "pkill"), "#!/usr/bin/env bash\nexit 0\n");
  executable(join(bin, "curl"), `#!/usr/bin/env bash
set -euo pipefail
url="\${@: -1}"
path="\${url##*/}"
build=previous
if grep -q '^echo candidate' "$TEST_ROOT/sovereign-server"; then build=candidate; fi
printf '%s %s\\n' "$build" "$url" >> "$PROBE_LOG"
scheme="\${url%%://*}"
expected="${tls === false ? "http" : "https"}"
if [ "$scheme" != "$expected" ]; then
  echo "unexpected probe scheme: $url" >&2
  exit 22
fi
if [ "$build" = candidate ] && [ "/$path" = "$FAIL_PATH" ]; then
  printf '{"status":"not ready"}'
  exit 22
fi
case "$path" in
  health) printf '{"status":"ok"}' ;;
  ready) printf '{"status":"ok","checks":{"database":"connected"}}' ;;
  login) printf '<!doctype html><html><body>%080d</body></html>' 0 ;;
  *) exit 22 ;;
esac
`);

  try {
    const result = spawnSync("bash", [
      "-c",
      'if command -v cygpath >/dev/null 2>&1; then fixture_bin=$(cygpath -u "$TEST_BIN"); else fixture_bin=$TEST_BIN; fi; export PATH="$fixture_bin:/usr/bin:/bin"; exec bash "$@"',
      "sovereign-deploy-test",
      join(scripts, "deploy.sh"),
      "--skip-checks",
      "--skip-frontend",
      "--timeout",
      "2",
    ], {
      cwd: fixture,
      encoding: "utf8",
      timeout: 15_000,
      env: {
        ...process.env,
        TEST_BIN: bin,
        TEST_ROOT: fixture,
        PROBE_LOG: log,
        SERVER_PID_LOG: pids,
        FAIL_PATH: failPath,
      },
    });
    if (result.error) throw result.error;
    const probes = existsSync(log) ? readFileSync(log, "utf8").trim().split("\n") : [];
    return { result, probes, binary: readFileSync(join(fixture, "sovereign-server"), "utf8") };
  } finally {
    if (existsSync(pids)) {
      for (const value of readFileSync(pids, "utf8").trim().split("\n").filter(Boolean)) {
        try {
          process.kill(Number(value), "SIGKILL");
        } catch {
          // The deployment already terminated this process.
        }
      }
    }
    rmSync(fixture, { recursive: true, force: true });
  }
}

test("shell deploy defaults to HTTPS and requires health, ready and login", () => {
  const { result, probes, binary } = runShellDeploy({});
  assert.equal(result.status, 0, result.stderr);
  assert.deepEqual(probes, [
    "candidate https://127.0.0.1:18111/health",
    "candidate https://127.0.0.1:18111/ready",
    "candidate https://127.0.0.1:18111/login",
  ]);
  assert.match(binary, /^echo candidate/m);
});

test("shell deploy honors explicit plaintext TLS configuration", () => {
  const { result, probes } = runShellDeploy({ tls: false });
  assert.equal(result.status, 0, result.stderr);
  assert.equal(probes.length, 3);
  assert.ok(probes.every((probe) => probe.startsWith("candidate http://")));
});

for (const failPath of ["/ready", "/login"]) {
  test(`shell deploy rolls back when ${failPath} fails and verifies the previous build`, () => {
    const { result, probes, binary } = runShellDeploy({ failPath });
    assert.equal(result.status, 1, result.stdout + result.stderr);
    assert.match(result.stdout, /Rollback/);
    assert.match(result.stdout, /health, readiness and login are ok/);
    assert.match(binary, /^echo previous/m);
    assert.deepEqual(probes.slice(-3), [
      "previous https://127.0.0.1:18111/health",
      "previous https://127.0.0.1:18111/ready",
      "previous https://127.0.0.1:18111/login",
    ]);
  });
}

test("shell startup failure rolls back without a session-detaching command", () => {
  const { result, probes, binary } = runShellDeploy({ startFailure: true });
  assert.equal(result.status, 1, result.stdout + result.stderr);
  assert.match(result.stdout, /exited during startup/);
  assert.match(result.stdout, /Rollback/);
  assert.match(binary, /^echo previous/m);
  assert.equal(probes.length, 3);
  assert.ok(probes.every((probe) => probe.startsWith("previous https://")));
  assert.doesNotMatch(shellDeploy, /^\s*setsid\b/m);
});

test("PowerShell deploy applies one HTTPS-by-default readiness gate to candidate and rollback", () => {
  assert.match(powerShellDeploy, /Get-ServerSetting -Key "tls_enabled" -Default "true"/);
  assert.match(powerShellDeploy, /Wait-ForDeployment -Process \$proc/);
  assert.match(powerShellDeploy, /Wait-ForDeployment -Process \$rollback/);
  assert.match(powerShellDeploy, /-Path "\/ready"/);
  assert.match(powerShellDeploy, /-Path "\/login"/);
  assert.doesNotMatch(powerShellDeploy, /Warn "the readiness probe failed/);
  assert.doesNotMatch(powerShellDeploy, /http:\/\/127\.0\.0\.1:\$Port\/ready/);
});

test("package smoke pins PostgreSQL 18 tools and proves config, checkpoint, login and API", () => {
  assert.match(packageSmoke, /postgres:18-bookworm@sha256:e742a2668255221388004f3a42b6150a2103f5054ab3a4a93ae9e4f01e551c35/);
  assert.match(packageSmoke, /auth:\n  default_password:/);
  assert.doesNotMatch(packageSmoke, /security:\n  default_password:/);
  assert.doesNotMatch(packageSmoke, /"\$SERVER_BIN" -config "\$CONFIG" -version/);
  assert.match(packageSmoke, /backup\.get\("checkpoint_ready"\) is True/);
  assert.match(packageSmoke, /sovereign_session/);
  assert.match(packageSmoke, /\/api\/v1\/dashboard/);
  assert.match(packageSmoke, /cat "\$READY_BODY"/);
});
