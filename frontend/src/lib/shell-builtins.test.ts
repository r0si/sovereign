import { describe, expect, it } from "vitest";
import {
  builtinCompletionWords,
  builtinHelpLines,
  normalizeBuiltinVerb,
  parseBuiltin,
  SHELL_BUILTINS,
  splitCommandLine,
} from "./shell-builtins";

describe("splitCommandLine", () => {
  it("splits on whitespace", () => {
    expect(splitCommandLine("steal_token 1234")).toEqual(["steal_token", "1234"]);
  });

  it("keeps a double-quoted argument whole", () => {
    // A password with a space must reach the agent as one argv element.
    expect(splitCommandLine('make_token CORP\\bob "pa ss word"')).toEqual([
      "make_token",
      "CORP\\bob",
      "pa ss word",
    ]);
  });

  it("preserves empty arguments inside quotes", () => {
    expect(splitCommandLine('cmd "" x')).toEqual(["cmd", "", "x"]);
  });

  it("collapses runs of whitespace", () => {
    expect(splitCommandLine("  elevate   \t ")).toEqual(["elevate"]);
  });
});

describe("parseBuiltin", () => {
  it("returns null for a plain shell command", () => {
    // Forwarded to the remote shell untouched - the pty path must keep working.
    expect(parseBuiltin("dir C:\\Windows")).toBeNull();
    expect(parseBuiltin("")).toBeNull();
  });

  it("maps the Cobalt-Strike spelling to the agent's task", () => {
    // CS calls it steal_token; the agent dispatches token_steal.
    expect(parseBuiltin("steal_token 4242")).toEqual({
      task: { type: "token_steal", command: "4242", label: "steal_token" },
    });
  });

  it("accepts the leading slash CS operators type", () => {
    expect(parseBuiltin("/whoami")).toEqual({
      task: { type: "token_whoami", command: "", label: "whoami" },
    });
  });

  it("resolves aliases to the canonical verb", () => {
    expect(parseBuiltin("getuid")).toEqual({
      task: { type: "token_whoami", command: "", label: "getuid" },
    });
    expect(parseBuiltin("token_revert")).toEqual({
      task: { type: "rev2self", command: "", label: "rev2self" },
    });
  });

  it("requires a numeric pid for steal_token", () => {
    const missing = parseBuiltin("steal_token");
    expect(missing && "error" in missing).toBe(true);
    const nonNumeric = parseBuiltin("steal_token winlogon.exe");
    if (!nonNumeric || !("error" in nonNumeric)) throw new Error("expected a usage error");
    expect(nonNumeric.error).toContain("steal_token <pid>");
  });

  it("requires both arguments for make_token", () => {
    const noArgs = parseBuiltin("make_token");
    expect(noArgs && "error" in noArgs).toBe(true);
    const oneArg = parseBuiltin("make_token CORP\\bob");
    expect(oneArg && "error" in oneArg).toBe(true);
    expect(parseBuiltin('make_token CORP\\bob s3cret')).toEqual({
      task: { type: "token_make", command: "CORP\\bob s3cret", label: "make_token" },
    });
  });

  it("rejects extra arguments for a no-argument built-in", () => {
    // `whoami /priv` would silently drop /priv otherwise.
    const extra = parseBuiltin("whoami /priv");
    expect(extra && "error" in extra).toBe(true);
  });

  it("allows one optional method for uac_bypass", () => {
    expect(parseBuiltin("uac_bypass")).toBeTruthy();
    expect(parseBuiltin("uac_bypass fodhelper")).toEqual({
      task: { type: "uac_bypass", command: "fodhelper", label: "uac_bypass" },
    });
    const tooMany = parseBuiltin("uac_bypass a b");
    expect(tooMany && "error" in tooMany).toBe(true);
  });

  it("reports a task the build does not ship instead of queueing it", () => {
    // A module-subset build has no "tokens" module: the terminal must say so
    // rather than dispatch a task that answers "Unknown task type".
    const result = parseBuiltin("whoami", () => undefined);
    if (!result || !("error" in result)) throw new Error("expected a build error");
    expect(result.error).toContain("not available in this build");
  });

  it("accepts a task the resolver knows", () => {
    const result = parseBuiltin("elevate", (type) => (type === "elevate" ? { type } : undefined));
    expect(result).toEqual({ task: { type: "elevate", command: "", label: "elevate" } });
  });
});

describe("normalizeBuiltinVerb", () => {
  it("strips leading slashes and lowercases", () => {
    expect(normalizeBuiltinVerb("//ELEVATE")).toBe("elevate");
    expect(normalizeBuiltinVerb("WhoAmI")).toBe("whoami");
  });
});

describe("built-in table", () => {
  it("names only verbs the agent actually dispatches", () => {
    // A typo here would look like a terminal bug, not a missing task.
    const known = new Set([
      "token_whoami",
      "token_steal",
      "token_make",
      "token_list_procs",
      "token_revert",
      "rev2self",
      "privesc_check",
      "elevate",
      "elevate_printnightmare",
      "uac_bypass",
      "fodhelper",
      "slui",
      "eventvwr",
      "computerdefaults",
      "juicy_potato",
      "set_spawnto",
      "set_argue",
    ]);
    for (const meta of SHELL_BUILTINS) {
      expect(meta.type, `${meta.verb} has no task type`).toBeTruthy();
      expect(known.has(meta.type!), `${meta.verb} → unknown task ${meta.type}`).toBe(true);
    }
  });

  it("has no duplicate verbs", () => {
    const verbs = SHELL_BUILTINS.map((m) => m.verb);
    expect(new Set(verbs).size).toBe(verbs.length);
  });

  it("marks every state-changing command as mutating", () => {
    const mutating = SHELL_BUILTINS.filter((m) => m.mutates).map((m) => m.verb);
    for (const verb of ["steal_token", "make_token", "rev2self", "elevate", "uac_bypass"]) {
      expect(mutating).toContain(verb);
    }
  });

  it("renders aligned help lines covering every verb", () => {
    const lines = builtinHelpLines();
    expect(lines).toHaveLength(SHELL_BUILTINS.length);
    const littered = lines.filter((line) => !line.startsWith("  "));
    expect(littered).toEqual([]);
    expect(lines.join("\n")).toContain("steal_token <pid>");
  });

  it("offers aliases to completion", () => {
    const words = builtinCompletionWords();
    expect(words).toContain("elevate");
    expect(words).toContain("getuid");
    expect(words).toContain("rev2self");
  });

  it("resolves spawnto and argue with a free-form argument", () => {
    const spawn = parseBuiltin("spawnto rundll32.exe");
    expect(spawn && "task" in spawn && spawn.task.type).toBe("set_spawnto");
    expect(spawn && "task" in spawn && spawn.task.command).toBe("rundll32.exe");

    // Empty means "show current", so it must not be rejected as a usage error.
    const showSpawn = parseBuiltin("spawnto");
    expect(showSpawn && "task" in showSpawn && showSpawn.task.command).toBe("");

    const argue = parseBuiltin("argue");
    expect(argue && "task" in argue && argue.task.type).toBe("set_argue");
    expect(argue && "task" in argue && argue.task.command).toBe("");

    // A whole command line survives as the task command, quotes included in the
    // split but stripped from the value.
    const full = parseBuiltin('argue "cmd.exe /c echo hi"');
    expect(full && "task" in full && full.task.command).toBe("cmd.exe /c echo hi");

    expect(builtinCompletionWords()).toEqual(expect.arrayContaining(["spawnto", "argue"]));
  });
});
