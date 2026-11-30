import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  changelogSection,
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
    changelogPath: "CHANGELOG.md",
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

test("changelog lookup requires the exact non-empty release section", () => {
  const markdown = "# Changelog\n\n## [Unreleased]\nwork\n\n## [2.8.0] - 2026-11-29\n\n- shipped\n\n## [2.7.2]\nold\n";
  assert.match(changelogSection(markdown, "2.8.0"), /shipped/);
  assert.equal(changelogSection(markdown, "2.8"), "");
  assert.equal(changelogSection("# Changelog\n## [2.8.0]\n\n## [2.7.2]\nold", "2.8.0"), "");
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

test("tag preflight fails closed without a signing key or changelog section", () => {
  assert.throws(() => preflight(fixture({ signingKey: "" })), /RELEASE_SIGNING_KEY/);
  assert.throws(() => preflight(fixture({ changelogPath: "/definitely/missing/CHANGELOG.md" })), /ENOENT/);
});

test("non-tag workflow dispatch remains an artifact-only build", () => {
  const result = preflight(fixture({ refType: "branch", refName: "main", signingKey: "" }), {});
  assert.deepEqual(result, { publishRelease: false, version: "main", isPrerelease: false });
});

test("release publication depends on preflight, all bundles, amd64 bundle smoke, and container verification", () => {
  const release = readFileSync(new URL("../.github/workflows/release.yml", import.meta.url), "utf8");
  const block = release.slice(release.indexOf("  create-release:"));
  assert.match(release, /name: Build and smoke container image\n\s+needs: preflight/);
  assert.match(release, /promote: false/);
  assert.match(block, /needs:\s*\[preflight, goreleaser, bundle, bundle-smoke, container\]/);
  assert.match(block, /body_path: release-notes\.md/);
  assert.match(block, /prerelease: \$\{\{ needs\.preflight\.outputs\.prerelease == 'true' \}\}/);
  assert.match(release, /scripts\/verify-release-binary\.sh/);
  assert.match(release, /scripts\/verify-release-bundle\.sh/);
  assert.match(release, /scripts\/verify-release-signature\.sh/);
  assert.doesNotMatch(release, /no\s+external database/);
  assert.match(release, /PostgreSQL is required/);
  assert.match(release, /\$\{\{ needs\.container\.outputs\.digest \}\}/);
  assert.ok(block.indexOf("verify-release-signature.sh") < block.indexOf("verify-release-bundle.sh"));
  assert.ok(block.indexOf("verify-release-bundle.sh") < block.indexOf("scripts/promote-container.sh"));
});

test("container final tags are created only in the post-smoke promotion job", () => {
  const container = readFileSync(new URL("../.github/workflows/container.yml", import.meta.url), "utf8");
  const promotion = readFileSync(new URL("./promote-container.sh", import.meta.url), "utf8");
  const build = container.slice(container.indexOf("  build:"), container.indexOf("  smoke:"));
  const promote = container.slice(container.indexOf("\n  promote:"));
  assert.match(container, /container-publish-\$\{\{ github\.ref \}\}/);
  assert.match(container, /group: container-latest-promotion/);
  assert.match(container, /\/health/);
  assert.match(container, /\/ready/);
  assert.match(container, /\/login/);
  assert.match(build, /immutable="sha-\$GITHUB_SHA-\$GITHUB_RUN_ID-\$GITHUB_RUN_ATTEMPT"/);
  assert.match(build, /tags: \$\{\{ env\.IMAGE \}\}:\$\{\{ env\.IMMUTABLE_TAG \}\}/);
  assert.doesNotMatch(build, /echo "\$IMAGE:latest"/);
  assert.doesNotMatch(build, /echo "\$IMAGE:\$IMAGE_TAG"/);
  assert.match(container, /digest:\s*\n\s*description:[^\n]+\n\s*value: \$\{\{ jobs\.build\.outputs\.digest \}\}/);
  assert.match(promote, /needs: \[build, smoke\]/);
  assert.match(promote, /if: inputs\.promote/);
  assert.match(promote, /run: bash scripts\/promote-container\.sh/);
  assert.match(promotion, /source="\$IMAGE@\$DIGEST"/);
  assert.match(promotion, /imagetools create --tag "\$IMAGE:\$IMAGE_TAG"/);
  assert.match(promotion, /compareVersions/);
  assert.match(promotion, /PUBLISH_LATEST/);
});
