import { useEffect, useRef, useCallback } from "react";
import { toast } from "sonner";
import type { Terminal } from "@xterm/xterm";
import type { FitAddon } from "@xterm/addon-fit";
import { api, pollTask, ApiError, formatThrownError, type TaskStatus } from "@/lib/api";
import { TASK_HARD_TIMEOUT_MS } from "@/lib/task-poll";
import { loadCommandHistory, saveCommandHistory } from "@/lib/shell";
import { paths } from "@/lib/api-paths";
import { fetchTaskSpecs, formatCompletionList, getCompletions, type TaskSpecInfo } from "@/lib/completions";
import type { AgentStatus } from "@/types/agent";
import { useI18n } from "@/lib/i18n";
import { timeAgo } from "@/lib/utils";
import { useWebSocket, type WSMessage } from "@/lib/useWebSocket";
import { decodeShellOutput, isShellOutputFrame, shellWriteCommand } from "@/lib/shell-session";
import {
  SHELL_TERM_BG,
  buildTerminalTheme,
  decodeShellWhitespace,
  defaultInterpreter,
  operatorErrorText,
  sessionPromptSeq,
} from "@/lib/shell-ui";
import { builtinHelpLines, parseBuiltin, SHELL_BUILTINS } from "@/lib/shell-builtins";

let taskSpecsPromise: Promise<TaskSpecInfo[]> | null = null;
function loadTaskSpecs(): Promise<TaskSpecInfo[]> {
  if (!taskSpecsPromise) taskSpecsPromise = fetchTaskSpecs().catch(() => []);
  return taskSpecsPromise;
}

export default function ShellTerminal({
  agentId,
  osType = "windows",
  hostname,
  username,
  lastSeen,
  status,
  className,
}: {
  agentId: string;
  osType?: string;
  hostname?: string;
  username?: string;
  lastSeen?: string;
  status?: AgentStatus;
  className?: string;
}) {
  const { t } = useI18n();
  const containerRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const specsRef = useRef<TaskSpecInfo[]>([]);
  const historyRef = useRef<string[]>([]);
  const histIdxRef = useRef(-1);
  const loadingRef = useRef(false);
  const osTypeRef = useRef(osType);
  osTypeRef.current = osType;
  const statusRef = useRef(status);
  statusRef.current = status;
  const lastSeenRef = useRef(lastSeen);
  lastSeenRef.current = lastSeen;
  const interpreter = defaultInterpreter(osType);
  const interpreterRef = useRef(interpreter);
  interpreterRef.current = interpreter;
  const a11yLogRef = useRef<HTMLDivElement>(null);
  const announce = useCallback((text: string) => {
    const el = a11yLogRef.current;
    if (!el || !text) return;
    const line = document.createElement("div");
    line.textContent = text;
    el.appendChild(line);
    while (el.childElementCount > 30) el.removeChild(el.firstElementChild!);
  }, []);

  const promptOpts = { osType, hostname, username, interpreter };
  const promptRef = useRef(sessionPromptSeq(promptOpts));
  useEffect(() => {
    promptRef.current = sessionPromptSeq({ osType, hostname, username, interpreter });
  }, [osType, hostname, username, interpreter]);
  const execRef = useRef<(cmd: string) => Promise<void>>(async () => {});
  const writePromptRef = useRef<() => void>(() => {});
  const abortRef = useRef<AbortController | null>(null);
  const inputRef = useRef("");
  const shellIDRef = useRef<string | null>(null);
  const shellInputRef = useRef<(data: string) => Promise<unknown>>(async () => {});
  const shellReadyRef = useRef(false);
  const shellOutputBufferRef = useRef<WSMessage[]>([]);
  const sessionStartRef = useRef<Promise<string> | null>(null);
  const sessionGenerationRef = useRef(0);
  const writeChainRef = useRef<Promise<unknown>>(Promise.resolve());
  const interruptRef = useRef<() => void>(() => {});
  const tRef = useRef(t);
  tRef.current = t;
  const termCleanupRef = useRef<(() => void)>(() => {});

  const writeln = useCallback(
    (text: string, color = "37") => {
      termRef.current?.writeln(`\x1b[${color}m${text}\x1b[0m`);
      announce(text);
    },
    [announce],
  );

  const writePrompt = useCallback(() => termRef.current?.write(promptRef.current), []);

  const appendShellOutput = useCallback((text: string) => {
    if (!text) return;
    const decoded = decodeShellWhitespace(text);
    termRef.current?.write(decoded.replace(/\n/g, "\r\n"));
    const spoken = decoded.trim();
    if (spoken) announce(spoken.slice(0, 500));
  }, [announce]);

  const flushShellOutput = useCallback((shellID: string) => {
    const buffered = shellOutputBufferRef.current;
    shellOutputBufferRef.current = [];
    for (const frame of buffered) {
      if (frame.shell_id !== shellID || typeof frame.data !== "string") continue;
      appendShellOutput(decodeShellOutput(frame.data, frame.encoding));
    }
  }, [appendShellOutput]);

  const queueShellTask = useCallback(async (
    type: "interactive_shell_start" | "interactive_shell_write" | "interactive_shell_stop",
    command: string,
    signal?: AbortSignal,
  ): Promise<TaskStatus> => {
    const queued = await api.postJson<{ id?: number }>(paths.tasks.create, {
      agent_id: agentId,
      type,
      command,
    }, { signal });
    if (!queued.id) throw new Error("Failed to queue interactive shell task");
    return pollTask(agentId, queued.id, {
      timeoutMs: TASK_HARD_TIMEOUT_MS,
      signal,
      onSoftTimeout: () => writeln(tRef.current("shell.still_running"), "90"),
    });
  }, [agentId, writeln]);

  const sendShellInput = useCallback((data: string) => {
    const shellID = shellIDRef.current;
    if (!shellID) return Promise.resolve();
    const delivery = writeChainRef.current.then(async () => {
      const result = await queueShellTask("interactive_shell_write", shellWriteCommand(shellID, data));
      if (result.status === "failed") {
        throw new Error(operatorErrorText(result.error, tRef.current("shell.command_failed")));
      }
    });
    writeChainRef.current = delivery.catch(() => {});
    return delivery;
  }, [queueShellTask]);

  const ensureShellSession = useCallback(async (): Promise<string> => {
    if (shellIDRef.current) return shellIDRef.current;
    if (sessionStartRef.current) return sessionStartRef.current;
    const generation = sessionGenerationRef.current;
    const controller = new AbortController();
    abortRef.current = controller;
    const start = (async () => {
      try {
        const result = await queueShellTask("interactive_shell_start", interpreterRef.current, controller.signal);
        if (result.status !== "completed") {
          throw new Error(operatorErrorText(result.status === "failed" ? result.error : result.status, tRef.current("shell.command_failed")));
        }
        const shellID = result.result.trim();
        if (!shellID || generation !== sessionGenerationRef.current) throw new Error("Interactive shell session closed while starting");
        shellIDRef.current = shellID;
        shellReadyRef.current = true;
        flushShellOutput(shellID);
        return shellID;
      } finally {
        if (abortRef.current === controller) abortRef.current = null;
      }
    })();
    sessionStartRef.current = start;
    try {
      return await start;
    } finally {
      if (sessionStartRef.current === start) sessionStartRef.current = null;
    }
  }, [queueShellTask, flushShellOutput]);

  const interruptShell = useCallback(() => {
    if (shellIDRef.current) {
      termRef.current?.writeln("^C");
      void sendShellInput("\x03").catch((error) => {
        writeln(`✕ ${formatThrownError(error)}`, "31");
      });
      return;
    }
    abortRef.current?.abort();
    abortRef.current = null;
    termRef.current?.writeln("^C");
    inputRef.current = "";
    writePromptRef.current();
  }, [sendShellInput, writeln]);

  useEffect(() => { interruptRef.current = interruptShell; }, [interruptShell]);

  useWebSocket((msg) => {
    if (msg.type !== "shell_output" || msg.agent_id !== agentId || typeof msg.data !== "string" || typeof msg.shell_id !== "string") return;
    if (!shellIDRef.current) {
      shellOutputBufferRef.current.push(msg);
      if (shellOutputBufferRef.current.length > 64) shellOutputBufferRef.current.shift();
      return;
    }
    if (!isShellOutputFrame(msg, agentId, shellIDRef.current)) return;
    const output = decodeShellOutput(msg.data, msg.encoding);
    appendShellOutput(output);
    if (output.includes("[shell exited]")) {
      shellIDRef.current = null;
      shellReadyRef.current = false;
      writePromptRef.current();
    }
  });

  useEffect(() => { shellInputRef.current = sendShellInput; }, [sendShellInput]);

  // CS-style built-ins: a leading verb the C2 owns (`whoami`, `elevate`,
  // `steal_token 1234`, `help`) becomes a TASK instead of keystrokes. The agent's
  // shell cannot run these — they are C2 operations — so without this an
  // operator typing `elevate` just got "command not found" from cmd.exe.
  const runBuiltin = useCallback(
    async (line: string): Promise<boolean> => {
      const trimmed = line.trim();
      const verb = trimmed.replace(/^\/+/, "").split(/\s+/)[0]?.toLowerCase() ?? "";
      if (verb === "help" || verb === "?") {
        writeln(t("shell.builtin_help_title"), "36");
        for (const row of builtinHelpLines()) writeln(row, "37");
        writeln(t("shell.builtin_help_footer"), "90");
        writePrompt();
        return true;
      }
      const parsed = parseBuiltin(
        trimmed,
        (type) => specsRef.current.find((spec) => spec.type === type),
      );
      if (!parsed) return false;
      if ("error" in parsed) {
        writeln(parsed.error.startsWith("✕") ? parsed.error : `✕ ${parsed.error}`, "33");
        writePrompt();
        return true;
      }
      const { task } = parsed;
      const mutates = SHELL_BUILTINS.find((meta) => meta.verb === task.label)?.mutates;
      writeln(
        mutates
          ? t("shell.builtin_running_state", { verb: task.label, type: task.type })
          : t("shell.builtin_running", { verb: task.label }),
        "90",
      );
      loadingRef.current = true;
      try {
        const queued = await api.postJson<{ id?: number }>(paths.tasks.create, {
          agent_id: agentId,
          type: task.type,
          command: task.command,
        });
        if (!queued.id) throw new Error(t("shell.builtin_queue_failed"));
        const result = await pollTask(agentId, queued.id, {
          timeoutMs: TASK_HARD_TIMEOUT_MS,
          onSoftTimeout: () => writeln(t("shell.still_running"), "90"),
        });
        const output = (result.result ?? "").trim();
        const error = (result.error ?? "").trim();
        if (output) writeln(output, "37");
        if (error) writeln(`✕ ${operatorErrorText(error, t("shell.command_failed"))}`, "31");
        if (!output && !error) writeln(t("shell.builtin_no_output", { verb: task.label }), "90");
      } catch (error) {
        writeln(`✕ ${operatorErrorText(formatThrownError(error), t("shell.command_failed"))}`, "31");
      } finally {
        loadingRef.current = false;
        writePrompt();
      }
      return true;
    },
    [agentId, t, writeln, writePrompt],
  );

  const executeCommand = useCallback(
    async (cmd: string) => {
      if (!cmd.trim() || loadingRef.current || !agentId) return;
      if (await runBuiltin(cmd)) return;
      const stNow = statusRef.current;
      if (stNow && stNow !== "online") {
        writeln(`✕ ${tRef.current("shell.not_online_hint", {
          status: tRef.current(`agents.${stNow}_label`),
          when: timeAgo(lastSeenRef.current, tRef.current),
        })}`, "33");
        writePrompt();
        return;
      }
      loadingRef.current = true;
      try {
        await ensureShellSession();
        await sendShellInput(`${cmd}\r\n`);
        termRef.current?.focus();
      } catch (error) {
        const raw = error instanceof ApiError && error.status === 409 ? error.message : formatThrownError(error);
        writeln(`✕ ${operatorErrorText(raw, tRef.current("shell.command_failed"))}`, error instanceof ApiError && error.status === 409 ? "33" : "31");
        shellIDRef.current = null;
        shellReadyRef.current = false;
        writePrompt();
      } finally {
        loadingRef.current = false;
      }
    },
    [agentId, ensureShellSession, runBuiltin, sendShellInput, writeln, writePrompt],
  );

  useEffect(() => { execRef.current = executeCommand; }, [executeCommand]);
  useEffect(() => { writePromptRef.current = writePrompt; }, [writePrompt]);

  useEffect(() => {
    void loadTaskSpecs().then((specs) => { specsRef.current = specs; });
    return () => { abortRef.current?.abort(); };
  }, []);

  useEffect(() => {
    if (!containerRef.current) return;

    let term: Terminal | null = null;
    let fit: FitAddon | null = null;
    let disposed = false;

    const initTerminal = async () => {
      const [{ Terminal }, { FitAddon }] = await Promise.all([
        import("@xterm/xterm"),
        import("@xterm/addon-fit"),
      ]);
      if (disposed) return;
      if (!document.querySelector('link[href*="xterm.css"]')) {
        const link = document.createElement("link");
        link.rel = "stylesheet";
        link.href = "/css/xterm.css";
        document.head.appendChild(link);
      }

      term = new Terminal({
        cursorBlink: true,
        fontSize: 14,
        fontFamily: "'JetBrains Mono', 'Cascadia Code', Consolas, monospace",
        theme: buildTerminalTheme(),
        scrollback: 5000,
        convertEol: true,
        allowProposedApi: false,
      });

      fit = new FitAddon();
      term.loadAddon(fit);
      term.open(containerRef.current!);
      fit.fit();

      termRef.current = term;
      fitRef.current = fit;

      historyRef.current = loadCommandHistory();
      writePromptRef.current();

      term.onData((data: string) => {
        const termInst = term;
        if (!termInst) return;
        if (data === "\x03") {
          interruptRef.current();
          return;
        }
        if (shellReadyRef.current && (data === "\x04" || data === "\x1a")) {
          void shellInputRef.current(data).catch((error) => termInst.writeln(`✕ ${formatThrownError(error)}`));
          return;
        }
        if (loadingRef.current) return;

        if (data === "\r") {
          const cmd = inputRef.current.trim();
          inputRef.current = "";
          termInst.writeln("");
          if (cmd) {
            saveCommandHistory(cmd);
            historyRef.current = loadCommandHistory();
            histIdxRef.current = historyRef.current.length;
            execRef.current(cmd);
          } else {
            writePromptRef.current();
          }
          return;
        }

        if (data === "\u007f") {
          if (inputRef.current.length > 0) {
            inputRef.current = inputRef.current.slice(0, -1);
            termInst.write("\b \b");
          }
          return;
        }

        if (data === "\x1b[A") {
          if (historyRef.current.length > 0 && histIdxRef.current > 0) {
            histIdxRef.current--;
            const histCmd = historyRef.current[histIdxRef.current];
            for (let i = inputRef.current.length; i > 0; i--) termInst.write("\b \b");
            inputRef.current = histCmd;
            termInst.write(histCmd);
          }
          return;
        }

        if (data === "\x1b[B") {
          if (histIdxRef.current >= 0 && histIdxRef.current < historyRef.current.length - 1) {
            histIdxRef.current++;
            const histCmd = historyRef.current[histIdxRef.current];
            for (let i = inputRef.current.length; i > 0; i--) termInst.write("\b \b");
            inputRef.current = histCmd;
            termInst.write(histCmd);
          } else if (histIdxRef.current >= 0) {
            histIdxRef.current = historyRef.current.length;
            for (let i = inputRef.current.length; i > 0; i--) termInst.write("\b \b");
            inputRef.current = "";
          }
          return;
        }

        if (data === "\x0c") {
          termInst.clear();
          writePromptRef.current();
          termInst.write(inputRef.current);
          return;
        }

        if (data === "\x09") {
          const currentInput = inputRef.current;
          const trimmed = currentInput.trim();
          const matches = getCompletions(trimmed, osTypeRef.current || "windows", specsRef.current);

          if (matches.length === 1) {
            const completed = matches[0];
            const suffix = completed.slice(trimmed.length);
            if (suffix) {
              inputRef.current = currentInput + suffix;
              termInst.write(suffix);
            }
          } else if (matches.length > 1) {
            termInst.write("\r\n");
            termInst.write(formatCompletionList(matches, specsRef.current));
            termInst.write("\r\n");
            termInst.write(promptRef.current);
            termInst.write(currentInput);
          }
          return;
        }

        if (!data.startsWith("\x1b")) {
          inputRef.current += data;
          termInst.write(data);
        }
      });

      const ro = new ResizeObserver(() => fit?.fit());
      if (containerRef.current) ro.observe(containerRef.current);

      termCleanupRef.current = () => {
        ro.disconnect();
        term?.dispose();
      };
    };

    initTerminal().catch((err) => {
      toast.error(tRef.current("shell.init_failed", { error: String(err) }));
    });

    return () => {
      sessionGenerationRef.current += 1;
      const shellID = shellIDRef.current;
      shellIDRef.current = null;
      shellReadyRef.current = false;
      if (shellID) {
        void api.postJson(paths.tasks.create, {
          agent_id: agentId,
          type: "interactive_shell_stop",
          command: shellID,
        }).catch((err) => toast.error(tRef.current("shell.stop_failed", { error: String(err) })));
      }
      disposed = true;
      abortRef.current?.abort();
      abortRef.current = null;
      inputRef.current = "";
      termCleanupRef.current();
      termRef.current = null;
      fitRef.current = null;
    };
  }, [agentId]);


  return (
    <div className={className || "relative isolate flex h-full min-h-[20rem] flex-col overflow-hidden bg-(--shell-terminal-bg) text-slate-100"}>
      <div
        ref={containerRef}
        className="relative min-h-0 flex-1"
        style={{ background: SHELL_TERM_BG }}
        onClick={() => termRef.current?.focus()}
      />
      <div ref={a11yLogRef} role="log" aria-live="polite" aria-atomic="false" className="sr-only" />
    </div>
  );
}
