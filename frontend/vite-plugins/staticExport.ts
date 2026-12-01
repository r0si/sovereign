import type { Plugin } from "vite";

/**
 * Static route map for the Vite export.
 *
 * The Next.js "app dir" had 70 page.tsx files. Vite produces a single
 * index.html shell; this plugin re-emits it as <route>.html plus
 * <route>/index.html for every route so the Go spaFS contract keeps
 * working unchanged: a directory path (e.g. /dashboard) serves the
 * sibling <name>.html, a dynamic segment (e.g. /agents/<id>) falls
 * through to the root index.html exactly like the Next export did.
 *
 * Kept in lockstep with the router table (src/router.tsx) by
 * src/static-export-routes.test.ts: a retired route left here ships dead
 * HTML, and a new page missing here never gets its own file.
 */
export const STATIC_ROUTES: string[] = [
  "login",
  "forbidden",
  "ai",
  "asset-management",
  "attack",
  "audit",
  "automation",
  "autotag",
  "beacons",
  "bloodhound",
  "bof",
  "campaign",
  "chat",
  "circuit-breaker",
  "cloud",
  "credentials",
  "dashboard",
  "dns",
  "domain-fronting",
  "events",
  "groups",
  "infrastructure",
  "integrations",
  "lateral",
  "listeners",
  "loot",
  "macros",
  "ntlm",
  "opsec",
  "payload-generator",
  "phishing",
  "pivoting",
  "plugins",
  "privilege-escalation",
  "proxy-chains",
  "report",
  "roles",
  "scanner",
  "scripting",
  "settings",
  "tags",
  "tokens",
  "toolkit",
  "topology",
  "traffic",
  "transport-matrix",
  "users",
  "beacons/_",
  "beacons/_/config",
  "beacons/_/files",
  "beacons/_/persistence",
  "beacons/_/remote-desktop",
  "beacons/_/screen",
  "beacons/_/shell",
  "beacons/_/token",
  "beacons/_/traffic",
  "listeners/_",
];

export function staticExportPlugin(): Plugin {
  return {
    name: "sovereign-static-export",
    apply: "build",
    enforce: "post",
    generateBundle(_options, bundle) {
      const html = bundle["index.html"];
      if (!html || html.type !== "asset") return;
      const source =
        typeof html.source === "string" ? html.source : Buffer.from(html.source).toString("utf8");
      // Vite sees the lazy router imports from the application entry and
      // emits modulepreload tags for every route. That defeats route-level
      // code splitting: a dashboard visit downloads Agent, AI, credentials,
      // and every other page before the operator opens it. Keep only the
      // entry's static import closure: those are the chunks first paint needs
      // anyway (vendor-*, plus since Vite 8 the shared `utils` chunk that
      // carries the English dictionary). Route chunks stay out.
      type ChunkLike = { type: "chunk"; fileName: string; imports: string[] };
      const critical = new Set<string>();
      const visit = (chunk: ChunkLike) => {
        if (critical.has(chunk.fileName)) return;
        critical.add(chunk.fileName);
        for (const dep of chunk.imports) {
          const next = bundle[dep];
          if (next && next.type === "chunk") visit(next);
        }
      };
      const entry = Object.values(bundle).find(
        (item) => item.type === "chunk" && item.isEntry,
      );
      if (entry && entry.type === "chunk") visit(entry);
      const shell = source.replace(/<link rel="modulepreload"[^>]*>/g, (tag) => {
        const href = tag.match(/href="\/assets\/([^"]+)"/)?.[1];
        if (!href) return "";
        const keep =
          critical.size > 0 ? critical.has(`assets/${href}`) : href.startsWith("vendor-");
        return keep ? tag : "";
      });
      html.source = shell;
      this.emitFile({ type: "asset", fileName: "404.html", source: shell });
      for (const route of STATIC_ROUTES) {
        this.emitFile({ type: "asset", fileName: `${route}.html`, source: shell });
        this.emitFile({ type: "asset", fileName: `${route}/index.html`, source: shell });
      }
    },
  };
}
