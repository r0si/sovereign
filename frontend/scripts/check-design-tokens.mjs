import { readFileSync } from "fs";
import { readdirSync, statSync } from "fs";
import { resolve, dirname, join } from "path";
import { fileURLToPath } from "url";

const __dirname = dirname(fileURLToPath(import.meta.url));
const srcRoot = resolve(__dirname, "../src");
const cssPath = resolve(srcRoot, "styles/globals.css");

const HEX_RE = /#[0-9a-fA-F]{3,8}\b/g;

// Files where raw hex is legitimate: CSS-var fallbacks (xterm theme),
// vis.js graph config, user-facing color pickers, and PNG chart export
// (html-to-image needs explicit pixel colors; CSS vars do not paint).
const HEX_EXEMPT = new Set([
  "components/ShellTerminal.tsx",
  "lib/shell-ui.ts",
  "components/TopologyGraph.tsx",
  "pages/groups/GroupsPage.tsx",
  "pages/tags/TagsPage.tsx",
  "lib/chartExport.ts",
]);

const errors = [];
const css = readFileSync(cssPath, "utf-8");

function walk(dir, out = []) {
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) {
      walk(full, out);
    } else {
      out.push(full);
    }
  }
  return out;
}

// --- Rule 1: Card must stay rounded-lg (radius contract) ---
const cardSrc = readFileSync(resolve(srcRoot, "components/ui/card.tsx"), "utf-8");
if (/rounded-(2xl|3xl)/.test(cardSrc)) {
  errors.push("Card radius contract violated: components/ui/card.tsx must NOT use rounded-2xl/rounded-3xl (Card surface is rounded-lg).");
}

// --- Rule 2: every named shadow utility used in src must resolve to a --shadow-* token ---
const files = walk(srcRoot);
const usedShadows = new Set();
for (const f of files) {
  if (!/\.(ts|tsx)$/.test(f)) continue;
  const content = readFileSync(f, "utf-8");
  for (const m of content.matchAll(/(?<!drop-)shadow-(2xl|xl|lg|md|sm|base|none)(?![a-z0-9-])/g)) {
    usedShadows.add(m[1]);
  }
  // Arbitrary shadows are raw elevations — must go through a token.
  if (content.includes("shadow-[")) {
    errors.push(`${rel(f)}: arbitrary shadow class shadow-[...] — define a --shadow-* token instead.`);
  }
}
const defined = new Set([...css.matchAll(/--shadow-([a-z0-9]+)\s*:/g)].map((m) => m[1]));
for (const s of [...usedShadows]) {
  if (!defined.has(s)) {
    errors.push(`shadow-${s} used in src but globals.css has no --shadow-${s} token.`);
  }
}

// --- Rule 3: raw hex colors are banned outside exempt files ---
for (const f of files) {
  if (!/\.(ts|tsx)$/.test(f)) continue;
  const relPath = rel(f);
  if (HEX_EXEMPT.has(relPath)) continue;
  const lines = readFileSync(f, "utf-8").split("\n");
  for (let i = 0; i < lines.length; i++) {
    const m = lines[i].match(HEX_RE);
    if (m) {
      errors.push(`${relPath}:${i + 1}: raw hex ${m[0]} — use a design token (--primary, --card, --chart-*, ...) or add the file to HEX_EXEMPT with a reason.`);
    }
  }
}

// --- Rule 4: icon/box sizing uses the size-* shorthand, not w-N h-N pairs ---
// Tailwind v4's `size-N` is the canonical width+height token; paired
// `w-4 h-4` classes are legacy drift. Only bare numeric pairs are flagged —
// single-axis utilities (h-6 control heights) and responsive variants are
// legitimate.
const PAIR_SIZE_RE = /(?:^|[\s"'{(])([wh])-((?:\d+(?:\.\d+)?))\s+[wh]-\2(?=\s|"|'|$)/g;
for (const f of files) {
  if (!/\.(ts|tsx)$/.test(f)) continue;
  const lines = readFileSync(f, "utf-8").split("\n");
  for (let i = 0; i < lines.length; i++) {
    // matchAll (not match): /g + match() drops capture groups.
    for (const mm of lines[i].matchAll(PAIR_SIZE_RE)) {
      const pretty = mm[0].trim().replace(/^[^a-z0-9]+|[^a-z0-9]+$/gi, "");
      errors.push(`${rel(f)}:${i + 1}: paired "${pretty}" — use size-${mm[2]} instead.`);
    }
  }
}

function rel(f) {
  return f.slice(srcRoot.length + 1).replace(/\\/g, "/");
}

// --- Rule 5: `text-(--fs-*)` is not a font-size utility ---
// Tailwind resolves `text-(value)` to `color:` unless the value is a bare
// color-ish custom property, and even then it never maps to font-size. The
// old `text-(--fs-compact)` spelling therefore emitted
// `color: var(--fs-compact)` — a length in a color slot, discarded by the
// browser — so ~360 call sites silently rendered at the inherited 14/15px
// instead of the documented ramp (page titles came out at 15px instead of
// 24px, table headers at 14px instead of 10px). The size ramp must be
// `@theme --text-<name>` + `text-<name>`.
const FS_UTILITY_RE = /text-\(--fs-[a-z0-9-]+\)/g;
for (const f of files) {
  if (!/\.(ts|tsx)$/.test(f)) continue;
  const lines = readFileSync(f, "utf-8").split("\n");
  for (let i = 0; i < lines.length; i++) {
    for (const mm of lines[i].matchAll(FS_UTILITY_RE)) {
      const token = mm[0].slice("text-(--fs-".length, -1);
      errors.push(
        `${rel(f)}:${i + 1}: "${mm[0]}" compiles to color, not font-size — use "text-${token}".`,
      );
    }
  }
}

// --- Rule 6: the size ramp must actually exist in @theme ---
// A class name is only a font-size utility when `--text-<name>` is declared,
// and only tracks density when it points at the --fs-* ramp.
const REQUIRED_TEXT_TOKENS = ["micro", "micro-sm", "xs-sm", "compact", "page-title", "section", "stat-value", "prose"];
const declaredText = new Set([...css.matchAll(/--text-([a-z0-9-]+)\s*:/g)].map((m) => m[1]));
for (const name of REQUIRED_TEXT_TOKENS) {
  if (!declaredText.has(name)) {
    errors.push(`globals.css: @theme is missing --text-${name} (the dense-console size ramp).`);
  }
}

if (errors.length > 0) {
  console.error("\n❌ design-token contract violations:\n");
  errors.forEach((e) => console.error(`  ${e}`));
  console.error("\nDesign tokens live in src/styles/globals.css (--elevation-*, --shadow-*, --fs-*, ...). Elevations, radii and colors must go through tokens, not raw values.\n");
  process.exit(1);
} else {
  console.log("✅ design tokens OK — no raw hex, tokenized shadows, Card radius contract held, font-size ramp declared.");
}
