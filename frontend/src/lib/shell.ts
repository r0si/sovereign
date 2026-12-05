import { SHELL_HISTORY_KEY } from "./shell-ui";

const MAX_HISTORY = 100;

export function loadCommandHistory(): string[] {
  try {
    const raw = localStorage.getItem(SHELL_HISTORY_KEY);
    return raw ? JSON.parse(raw) : [];
  } catch {
    return [];
  }
}

export function saveCommandHistory(cmd: string) {
  const hist = loadCommandHistory().filter((c) => c !== cmd);
  hist.unshift(cmd);
  try {
    localStorage.setItem(SHELL_HISTORY_KEY, JSON.stringify(hist.slice(0, MAX_HISTORY)));
  } catch {
    // Storage blocked/quota-exceeded (Safari lockdown, webviews): history is
    // best-effort — never let it break command execution.
  }
}
