import { isDesktop, saveDesktopFile } from "./desktopBridge";

function bytesToBase64(bytes: Uint8Array): string {
  let binary = "";
  const chunkSize = 0x8000;
  for (let i = 0; i < bytes.length; i += chunkSize) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunkSize));
  }
  return btoa(binary);
}

export function downloadBlob(blob: Blob, filename: string) {
  if (isDesktop()) {
    void blob
      .arrayBuffer()
      .then((buf) => saveDesktopFile(filename, bytesToBase64(new Uint8Array(buf))))
      .catch(() => {
        // User cancellation or desktop dialog error should never crash callers.
      });
    return;
  }
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  setTimeout(() => URL.revokeObjectURL(url), 60_000);
}

/** Fetch an authenticated URL and hand the bytes to the native save dialog. */
export async function downloadUrl(url: string, filename: string): Promise<void> {
  const res = await fetch(url, { credentials: "include" });
  if (!res.ok) throw new Error(`download failed: HTTP ${res.status}`);
  downloadBlob(await res.blob(), filename);
}

export function downloadText(content: string, filename: string, mime = "text/plain") {
  downloadBlob(new Blob([content], { type: mime }), filename);
}

export function downloadJSON(data: unknown, filename: string) {
  downloadText(JSON.stringify(data, null, 2), filename, "application/json");
}

export function downloadBase64(b64: string, filename: string, mime = "application/octet-stream") {
  const bytes = Uint8Array.from(atob(b64), (c) => c.charCodeAt(0));
  downloadBlob(new Blob([bytes], { type: mime }), filename);
}

function parseFilename(header: string | null, fallback: string): string {
  if (!header) return fallback;
  const m = header.match(/filename=([^;]+)/);
  return m ? m[1].trim().replace(/^"|"$/g, "") : fallback;
}

export function downloadFromResponse(res: Response, fallback: string) {
  const filename = parseFilename(res.headers.get("Content-Disposition"), fallback);
  return res.blob().then((blob) => downloadBlob(blob, filename));
}
