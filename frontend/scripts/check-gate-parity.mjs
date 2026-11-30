import { readFileSync } from "node:fs";

// These checks depend on a prior build/test/network audit and therefore run in
// dedicated CI steps rather than the source-only concurrent gate lists.
const STANDALONE_CHECKS = new Set([
  "check:audit",
  "check:bundle",
  "check:coverage",
  "check:webdist",
]);

function runsGate(command, name) {
  return command.includes(`npm:${name}`) || command.includes(`npm run ${name}`);
}

export function missingGates(pkg) {
  const scripts = pkg.scripts ?? {};
  const names = Object.keys(scripts)
    .filter((name) => /^check:/.test(name) && name !== "check" && name !== "check:pre")
    .filter((name) => !STANDALONE_CHECKS.has(name));
  const missing = [];
  for (const aggregate of ["check", "check:pre"]) {
    const command = scripts[aggregate] ?? "";
    for (const name of names) {
      if (!runsGate(command, name)) missing.push(`${aggregate}:${name}`);
    }
  }
  return missing;
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const pkg = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));
  const missing = missingGates(pkg);
  if (missing.length > 0) {
    console.error(`check gate parity failed: ${missing.join(", ")}`);
    process.exitCode = 1;
  } else {
    console.log("check gate parity OK — every source-only check runs in check and check:pre");
  }
}
