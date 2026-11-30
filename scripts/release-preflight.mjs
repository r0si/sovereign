#!/usr/bin/env node
// Fail-closed release preflight: a tag must identify a reviewed commit, have a
// changelog section and signing seed, and already have a successful CI run.
import { spawnSync } from "node:child_process";
import { readFileSync, appendFileSync } from "node:fs";
import { resolve } from "node:path";
import { pathToFileURL } from "node:url";

const semverPattern = /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9]\d*|\d*[A-Za-z-][0-9A-Za-z-]*))*))?$/;

export function parseReleaseVersion(tag) {
  if (typeof tag !== "string" || !tag.startsWith("v")) {
    throw new Error("release tag must start with v");
  }
  const value = tag.slice(1);
  const match = semverPattern.exec(value);
  if (!match) {
    throw new Error("release tag must be Docker-compatible SemVer (vMAJOR.MINOR.PATCH[-PRERELEASE], without build metadata)");
  }
  return {
    tag,
    version: value,
    major: BigInt(match[1]),
    minor: BigInt(match[2]),
    patch: BigInt(match[3]),
    prerelease: match[4] ?? "",
    isPrerelease: match[4] !== undefined,
  };
}

export function compareVersions(a, b) {
  for (const key of ["major", "minor", "patch"]) {
    if (a[key] !== b[key]) return a[key] < b[key] ? -1 : 1;
  }
  if (a.isPrerelease !== b.isPrerelease) return a.isPrerelease ? -1 : 1;
  if (!a.isPrerelease) return 0;
  const left = a.prerelease.split(".");
  const right = b.prerelease.split(".");
  for (let i = 0; i < Math.max(left.length, right.length); i++) {
    if (left[i] === undefined) return -1;
    if (right[i] === undefined) return 1;
    if (left[i] === right[i]) continue;
    const leftNumeric = /^\d+$/.test(left[i]);
    const rightNumeric = /^\d+$/.test(right[i]);
    if (leftNumeric && rightNumeric) {
      if (left[i].length !== right[i].length) return left[i].length < right[i].length ? -1 : 1;
      return left[i] < right[i] ? -1 : 1;
    }
    if (leftNumeric !== rightNumeric) return leftNumeric ? -1 : 1;
    return left[i] < right[i] ? -1 : 1;
  }
  return 0;
}

export function changelogSection(markdown, version) {
  const lines = markdown.split(/\r?\n/);
  const start = lines.findIndex(line => line === `## [${version}]` || line.startsWith(`## [${version}] - `));
  if (start < 0) return "";
  const body = [];
  for (let i = start + 1; i < lines.length; i++) {
    if (/^## \[/.test(lines[i])) break;
    body.push(lines[i]);
  }
  return body.join("\n").trim();
}

export function successfulCIRuns(pages, repository, sha) {
  return pages.flat().filter(run =>
    run?.name === "CI" &&
    run?.head_sha === sha &&
    run?.status === "completed" &&
    run?.conclusion === "success" &&
    (!repository || run?.repository?.full_name === repository)
  );
}

function githubJSON(args, env) {
  const result = spawnSync("gh", args, { encoding: "utf8", env, maxBuffer: 16 * 1024 * 1024 });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error((result.stderr || result.stdout || `gh exited ${result.status}`).trim());
  }
  return JSON.parse(result.stdout);
}

export function verifyCI(repository, sha, env = process.env) {
  if (!repository || !/^[0-9a-f]{40}$/i.test(sha ?? "")) {
    throw new Error("GITHUB_REPOSITORY and a full GITHUB_SHA are required");
  }
  if (!env.GH_TOKEN && !env.GITHUB_TOKEN) {
    throw new Error("GitHub API token is required for the CI gate");
  }
  const token = env.GH_TOKEN || env.GITHUB_TOKEN;
  const apiEnv = { ...env, GH_TOKEN: token, GITHUB_TOKEN: "" };
  const pages = githubJSON([
    "api", "--paginate", "--slurp",
    `repos/${repository}/actions/runs?head_sha=${sha}&per_page=100`,
  ], apiEnv);
  if (successfulCIRuns(pages, repository, sha).length === 0) {
    throw new Error(`no completed successful CI run exists for ${repository}@${sha}`);
  }
}

function writeOutput(name, value) {
  if (!process.env.GITHUB_OUTPUT) return;
  appendFileSync(process.env.GITHUB_OUTPUT, `${name}=${value}\n`, "utf8");
}

export function preflight({ refType, refName, sha, repository, signingKey, changelogPath }, env = process.env) {
  const tagRelease = refType === "tag";
  if (!tagRelease) {
    if (!refName) throw new Error("GITHUB_REF_NAME is required");
    return { publishRelease: false, version: refName, isPrerelease: false };
  }
  const parsed = parseReleaseVersion(refName);
  if (!/^[0-9a-fA-F]{64}$/.test(signingKey ?? "")) {
    throw new Error("RELEASE_SIGNING_KEY must be a 64-hex-character Ed25519 seed for tag releases");
  }
  const section = changelogSection(readFileSync(changelogPath, "utf8"), parsed.version);
  if (!section) throw new Error(`CHANGELOG.md has no non-empty section for ${parsed.version}`);
  verifyCI(repository, sha, env);
  return { publishRelease: true, ...parsed };
}

export function main(env = process.env) {
  const result = preflight({
    refType: env.GITHUB_REF_TYPE,
    refName: env.GITHUB_REF_NAME,
    sha: env.GITHUB_SHA,
    repository: env.GITHUB_REPOSITORY,
    signingKey: env.RELEASE_SIGNING_KEY,
    changelogPath: resolve("CHANGELOG.md"),
  }, env);
  writeOutput("publish_release", String(result.publishRelease));
  writeOutput("version", result.version);
  writeOutput("prerelease", String(result.isPrerelease));
}

if (process.argv[1] && pathToFileURL(resolve(process.argv[1])).href === import.meta.url) {
  try {
    main();
  } catch (error) {
    console.error(`release preflight: ${error.message}`);
    process.exitCode = 1;
  }
}
