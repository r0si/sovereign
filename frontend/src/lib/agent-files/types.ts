import { formatTime, formatBytes } from "@/lib/utils";

export { formatBytes };

export interface FileEntry {
  name: string;
  is_dir: boolean;
  size: number;
  mod_time: string;
}

interface DriveInfo {
  letter: string;
  label: string;
  total: number;
  free: number;
}

type RawDrive =
  | string
  | {
      letter?: string;
      path?: string;
      name?: string;
      label?: string;
      volume_label?: string;
      total?: number;
      total_size?: number;
      free?: number;
      free_space?: number;
    };

export type FileKind = "dir" | "image" | "code" | "archive" | "document" | "media" | "file";

const CODE_EXTS = new Set([
  "ts", "tsx", "js", "jsx", "mjs", "cjs", "py", "go", "rs", "c", "cpp", "cc", "h", "hpp",
  "java", "kt", "rb", "php", "sh", "bash", "zsh", "ps1", "bat", "cmd", "cs", "swift",
  "json", "yaml", "yml", "toml", "xml", "ini", "conf", "cfg", "env", "sql", "graphql",
  "html", "htm", "css", "scss", "less", "md", "txt", "log", "dockerfile", "makefile",
]);
const ARCHIVE_EXTS = new Set(["zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar", "cab", "iso"]);
const DOCUMENT_EXTS = new Set(["pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "csv", "rtf", "odt"]);
const MEDIA_EXTS = new Set(["mp3", "wav", "flac", "ogg", "m4a", "mp4", "mkv", "avi", "mov", "webm", "wmv"]);

export function isImageFile(name: string): boolean {
  const ext = name.split(".").pop()?.toLowerCase() || "";
  return ["jpg", "jpeg", "png", "gif", "bmp", "ico", "svg", "webp", "tiff"].includes(ext);
}

export function isHiddenFile(name: string): boolean {
  return name.startsWith(".");
}

export function classifyFile(entry: Pick<FileEntry, "name" | "is_dir">): FileKind {
  if (entry.is_dir) return "dir";
  if (isImageFile(entry.name)) return "image";
  const lower = entry.name.toLowerCase();
  const dot = lower.lastIndexOf(".");
  const ext = dot > 0 ? lower.slice(dot + 1) : lower;
  if (CODE_EXTS.has(ext)) return "code";
  if (ARCHIVE_EXTS.has(ext)) return "archive";
  if (DOCUMENT_EXTS.has(ext)) return "document";
  if (MEDIA_EXTS.has(ext)) return "media";
  return "file";
}

export function formatTimestamp(ts: string): string {
  if (!ts) return "-";
  return formatTime(ts);
}

export function joinPath(currentPath: string, name: string, osType: "windows" | "linux"): string {
  const sep = osType === "linux" ? "/" : "\\";
  return currentPath.replace(/[\\/]+$/, "") + sep + name;
}

export function parentPath(currentPath: string, osType: "windows" | "linux"): string {
  const cleaned = currentPath.replace(/[\\/]+$/, "");
  const parts = cleaned.split(/[\\/]/).filter(Boolean);
  if (parts.length === 0) return osType === "linux" ? "/" : "C:\\";
  parts.pop();
  if (osType === "linux") return "/" + parts.join("/");
  const parent = parts.join("\\");
  // C14 fix: derive the drive letter root from the original path instead of
  // hardcoding "C:\\". This ensures "Up" from "D:\foo" goes to "D:\", not "C:\\".
  const driveMatch = cleaned.match(/^([A-Za-z]:)/);
  const fallback = driveMatch ? driveMatch[1] + "\\" : "C:\\";
  return parent ? parent + "\\" : fallback;
}

export function parseDrives(raw: RawDrive[]): DriveInfo[] {
  return raw.map((d) => {
    if (typeof d === "string") {
      return { letter: d, label: "", total: 0, free: 0 };
    }
    return {
      letter: d.letter || d.path || d.name || "??",
      label: d.label || d.volume_label || "",
      total: d.total || d.total_size || 0,
      free: d.free || d.free_space || 0,
    };
  });
}
