import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, existsSync, readdirSync } from "node:fs";
import {
  compareVersions,
  parseReleaseVersion,
  preflight,
  successfulCIRuns,
} from "./release-preflight.mjs";

const repository = "example/sovereign";
const sha = "a".repeat(40);
const key = "ab".repeat(32);

function fixture(overrides = {}) {
  return {
    refType: "tag",
    refName: "v2.8.0",
    sha,
    repository,
    signingKey: key,
    ...overrides,
  };
}

test("release SemVer accepts stable and prerelease tags but rejects ambiguous versions", () => {
  for (const tag of ["v0.0.0", "v2.8.0", "v2.8.0-rc.1", "v2.8.0-alpha.0"]) {
    assert.equal(parseReleaseVersion(tag).tag, tag);
  }
  for (const tag of ["2.8.0", "v2.8", "v02.8.0", "v2.08.0", "v2.8.0-01", "v2.8.0+build"]) {
    assert.throws(() => parseReleaseVersion(tag));
  }
});

test("SemVer ordering keeps stable ahead of its prereleases and compares numeric identifiers", () => {
  const tags = ["v2.8.0", "v2.8.0-rc.10", "v2.8.0-rc.2", "v2.10.0", "v2.9.9"];
  assert.deepEqual(tags.map(parseReleaseVersion).sort(compareVersions).map(v => v.tag), [
    "v2.8.0-rc.2", "v2.8.0-rc.10", "v2.8.0", "v2.9.9", "v2.10.0",
  ]);
  assert.ok(compareVersions(parseReleaseVersion("v1.0.0-99999999999999999999"), parseReleaseVersion("v1.0.0-100000000000000000000")) < 0);
  assert.ok(compareVersions(parseReleaseVersion("v99999999999999999999.0.0"), parseReleaseVersion("v100000000000000000000.0.0")) < 0);
});

test("CI gate accepts only a completed successful CI run for the exact repository and SHA", () => {
  const base = { name: "CI", head_sha: sha, repository: { full_name: repository }, status: "completed", conclusion: "success" };
  assert.equal(successfulCIRuns([[base]], repository, sha).length, 1);
  for (const change of [
    { name: "Other" },
    { head_sha: "b".repeat(40) },
    { repository: { full_name: "other/repo" } },
    { status: "in_progress" },
    { conclusion: "failure" },
    { conclusion: null },
  ]) {
    assert.equal(successfulCIRuns([[{ ...base, ...change }]], repository, sha).length, 0);
  }
  assert.equal(successfulCIRuns([[]], repository, sha).length, 0);
});

test("tag preflight fails closed without a signing key", () => {
  assert.throws(() => preflight(fixture({ signingKey: "" })), /RELEASE_SIGNING_KEY/);
  // CI verification is the next gate and needs a token: a tag cannot pass on its own.
  assert.throws(() => preflight(fixture(), {}), /GitHub API token is required/);
});

test("non-tag workflow dispatch remains an artifact-only build", () => {
  const result = preflight(fixture({ refType: "branch", refName: "main", signingKey: "" }), {});
  assert.deepEqual(result, { publishRelease: false, version: "main", isPrerelease: false });
});

test("GitHub Release publication is retired without deleting verification tools", () => {
  const workflows = new URL("../.github/workflows/", import.meta.url);
  assert.equal(existsSync(new URL("release.yml", workflows)), false);
  for (const name of readdirSync(workflows).filter(name => /\.ya?ml$/.test(name))) {
    const source = readFileSync(new URL(name, workflows), "utf8");
    assert.doesNotMatch(source, /softprops\/action-gh-release|actions\/create-release|gh\s+release\s+create/, name);
  }
  for (const name of ["verify-release-binary.sh", "verify-release-bundle.sh", "verify-release-signature.sh"]) {
    assert.ok(existsSync(new URL(name, import.meta.url)), name);
  }
});
