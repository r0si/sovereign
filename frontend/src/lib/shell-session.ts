import type { WSMessage } from "@/lib/wsContext";

/**
 * Decode one shell output frame.
 *
 * The agent base64-encodes the raw bytes the shell wrote to stdout, which are
 * NOT necessarily UTF-8: a child process inherits the console code page, and on
 * a zh-CN Windows host that is 936 (GBK). Decoding those bytes as UTF-8 turned
 * every Chinese path and hostname into U+FFFD. The order matters: try UTF-8
 * strictly first (the common case, and the only correct one for Linux agents),
 * then fall back to GBK so a legacy-codepage Windows shell stays readable.
 */
export function decodeShellOutput(data: string, encoding?: unknown): string {
  if (encoding !== "base64" || !data) return data;
  let bytes: Uint8Array;
  try {
    const binary = atob(data);
    bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0));
  } catch {
    return data;
  }
  return decodeShellBytes(bytes);
}

/** Exposed for tests: byte-level decoding with a codepage fallback. */
export function decodeShellBytes(bytes: Uint8Array): string {
  try {
    return new TextDecoder("utf-8", { fatal: true }).decode(bytes);
  } catch {
    // Not valid UTF-8: a Windows console on a legacy code page produced these
    // bytes. GBK covers code page 936 (the zh-CN default); a decoder the
    // runtime does not ship throws, in which case the lossy UTF-8 form is the
    // best remaining answer rather than an empty terminal.
    try {
      return new TextDecoder("gbk").decode(bytes);
    } catch {
      return new TextDecoder("utf-8").decode(bytes);
    }
  }
}

export function shellWriteCommand(shellID: string, data: string): string {
  return `${shellID}:${data}`;
}

export function isShellOutputFrame(
  msg: WSMessage,
  agentID: string,
  shellID: string | null,
): msg is WSMessage & { type: "shell_output"; shell_id: string; data: string; encoding?: string } {
  return msg.type === "shell_output"
    && msg.agent_id === agentID
    && msg.shell_id === shellID
    && typeof msg.data === "string";
}
