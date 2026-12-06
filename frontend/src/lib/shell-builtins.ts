/**
 * CS-style built-in commands for the interactive shell.
 *
 * The terminal is a pty: whatever the operator types goes to the agent's shell.
 * That makes the useful Cobalt-Strike behaviours (whoami, elevate, steal a
 * token, show sleep settings) impossible to reach — they are C2 *tasks*, not
 * shell programs. This module parses a leading `sovereign`-owned verb and turns
 * it into the task type + command the agent's task registry already implements
 * (see internal/payload/agent/task_registry_privesc.go and _tokens.go).
 *
 * Pure functions only: no React, no api client. The terminator decides how to
 * dispatch, so parsing stays unit-testable.
 */

/** Minimal shape the resolver needs: a task type string. */
export interface TaskSpecLike {
  type: string;
}

/** A built-in resolved to a task the agent dispatches. */
export interface ShellBuiltinTask {
  /** Task type sent to /api/v1/tasks, e.g. "token_steal". */
  type: string;
  /** The `command` parameter that task spec requires ("" for none). */
  command: string;
  /** Short operator-facing label for the output line. */
  label: string;
}

export interface ShellBuiltinMeta {
  /** Verb the operator types (without a leading slash). */
  verb: string;
  /** Task type when the verb maps straight to one task. */
  type?: string;
  /** Aliases that resolve to the same handler. */
  aliases?: string[];
  /** One-line description shown by `help`/`?`. */
  help: string;
  /** Usage line shown when the arguments are wrong. */
  usage?: string;
  /** True when the command changes operator/agent state (audit-worthy). */
  mutates?: boolean;
}

/**
 * The built-in table. Every entry names a task the agent already ships:
 * a built-in that invents a task type would answer "Unknown task type" and look
 * like a shell bug, which is exactly the failure the task-docs gate exists for.
 */
export const SHELL_BUILTINS: ShellBuiltinMeta[] = [
  { verb: "whoami", type: "token_whoami", help: "Current token identity (user/domain/integrity)" },
  { verb: "getuid", type: "token_whoami", help: "Alias for whoami (Cobalt Strike name)" },
  {
    verb: "steal_token",
    type: "token_steal",
    help: "Impersonate a process token by PID",
    usage: "steal_token <pid>",
    mutates: true,
  },
  {
    verb: "make_token",
    type: "token_make",
    help: "Create a logon token for user:pass or a domain user",
    usage: "make_token <domain\\user> <password>",
    mutates: true,
  },
  {
    verb: "rev2self",
    type: "rev2self",
    help: "Drop the impersonated token and return to the agent identity",
    aliases: ["token_revert"],
    mutates: true,
  },
  { verb: "privesc_check", type: "privesc_check", help: "Enumerate escalation vectors (recon only)" },
  { verb: "elevate", type: "elevate", help: "Attempt UAC/privilege elevation with the default technique", mutates: true },
  { verb: "uac_bypass", type: "uac_bypass", help: "UAC bypass via the named technique (fodhelper, slui, …)", usage: "uac_bypass [method]", mutates: true },
  { verb: "fodhelper", type: "fodhelper", help: "Fodhelper UAC bypass", mutates: true },
  { verb: "slui", type: "slui", help: "Slui UAC bypass", mutates: true },
  { verb: "eventvwr", type: "eventvwr", help: "Event Viewer UAC bypass", mutates: true },
  { verb: "computerdefaults", type: "computerdefaults", help: "ComputerDefaults UAC bypass", mutates: true },
  { verb: "juicy_potato", type: "juicy_potato", help: "Juicy Potato local privilege escalation", mutates: true },
  { verb: "printnightmare", type: "elevate_printnightmare", help: "PrintNightmare elevation", mutates: true },
  {
    verb: "list_tokens",
    type: "token_list_procs",
    help: "List processes whose tokens can be stolen",
  },
  {
    verb: "spawnto",
    type: "set_spawnto",
    help: "Set the default spawn target image (get when empty, 'clear' to reset)",
    usage: "spawnto <image|clear>",
    mutates: true,
  },
  {
    verb: "argue",
    type: "set_argue",
    help: "Set the disguised command line for spawned children ('clear' to reset)",
    usage: "argue <command line|clear>",
    mutates: true,
  },
];

/**
 * Verb → built-in. Both the canonical verb and every alias resolve through one
 * static literal table (a Map here would be insertion machinery for keys known
 * at build time).
 */
const BUILTIN_BY_VERB: Record<string, ShellBuiltinMeta> = (() => {
  const table: Record<string, ShellBuiltinMeta> = {};
  for (const meta of SHELL_BUILTINS) {
    table[meta.verb] = meta;
    for (const alias of meta.aliases ?? []) table[alias] = meta;
  }
  return table;
})();

/** A leading `/` is Cobalt-Strike muscle memory; both spellings work. */
export function normalizeBuiltinVerb(raw: string): string {
  return raw.replace(/^\/+/, "").toLowerCase();
}

/**
 * Split a command line into argv, honouring double quotes so a password with a
 * space survives. Single quotes are literal: cmd.exe does not treat them as
 * quoting, so neither do we.
 */
export function splitCommandLine(line: string): string[] {
  const out: string[] = [];
  let current = "";
  let quoted = false;
  let has = false;
  for (const ch of line) {
    if (ch === '"') {
      quoted = !quoted;
      has = true;
      continue;
    }
    if (!quoted && /\s/.test(ch)) {
      if (has || current) out.push(current);
      current = "";
      has = false;
      continue;
    }
    current += ch;
    has = true;
  }
  if (has || current) out.push(current);
  return out;
}

const USAGE_PREFIX = "usage: ";

/**
 * Resolve one command line to a built-in task, or null when it is not a
 * built-in (the caller then forwards it to the interactive shell unchanged).
 *
 * `resolveTask` is injected so the parser can reject a verb whose task is not
 * compiled into this build (module subsets) or not known to this server, rather
 * than sending a task that will fail on the agent with "Unknown task type".
 */
export function parseBuiltin(
  line: string,
  resolveTask?: (type: string) => TaskSpecLike | undefined,
): { task: ShellBuiltinTask } | { error: string } | null {
  const argv = splitCommandLine(line);
  if (argv.length === 0) return null;
  const verb = normalizeBuiltinVerb(argv[0]);
  const meta = BUILTIN_BY_VERB[verb];
  if (!meta || !meta.type) return null;

  const args = argv.slice(1);
  const argText = args.join(" ");
  switch (meta.verb) {
    case "steal_token": {
      if (args.length !== 1 || !/^\d+$/.test(args[0])) {
        return { error: `${USAGE_PREFIX}${meta.usage}` };
      }
      break;
    }
    case "make_token": {
      if (args.length < 2) return { error: `${USAGE_PREFIX}${meta.usage}` };
      break;
    }
    case "uac_bypass": {
      // The agent accepts an optional method and defaults to its own choice.
      if (args.length > 1) return { error: `${USAGE_PREFIX}${meta.usage}` };
      break;
    }
    case "spawnto":
    case "argue": {
      // Free-form remainder (an image name, or a whole command line) or nothing:
      // the agent treats empty as "show current" and 'clear' as reset.
      break;
    }
    default: {
      if (args.length > 0) return { error: `${USAGE_PREFIX}${meta.usage ?? meta.verb}` };
    }
  }

  if (resolveTask && !resolveTask(meta.type)) {
    // A task the server knows but this build does not is a real, honest answer:
    // the agent would say "not compiled into this build", but saying it here
    // saves a round trip and keeps the terminal snappy.
    return { error: `✕ ${meta.verb}: task "${meta.type}" is not available in this build or server` };
  }

  return { task: { type: meta.type, command: argText, label: meta.verb } };
}

/** One line per built-in: `verb  usage  help`, aligned for the terminal. */
export function builtinHelpLines(): string[] {
  const rows = SHELL_BUILTINS.map((meta) => {
    const usage = meta.usage ?? meta.verb;
    return { usage, help: meta.help, aliases: meta.aliases ?? [] };
  });
  const width = Math.max(...rows.map((r) => r.usage.length));
  return rows.map((r) => {
    const alias = r.aliases.length > 0 ? ` (alias: ${r.aliases.join(", ")})` : "";
    return `  ${r.usage.padEnd(width)}  ${r.help}${alias}`;
  });
}

/** Verbs offered by tab completion, in table order. */
export function builtinCompletionWords(): string[] {
  const words: string[] = [];
  for (const meta of SHELL_BUILTINS) {
    if (!words.includes(meta.verb)) words.push(meta.verb);
    for (const alias of meta.aliases ?? []) if (!words.includes(alias)) words.push(alias);
  }
  return words;
}
