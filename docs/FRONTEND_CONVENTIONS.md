# Frontend conventions (operator console)

Short, enforceable rules for `frontend/`. Patterns that have a shared helper
are not open for re-invention; each section names the tool or test that keeps
the rule honest.

## Async mutations: `useMutation` + `useErrorToast`

Use `src/lib/hooks/useMutation.ts` for every operator action that awaits the
API and drives a pending state:

```tsx
const { toastError } = useErrorToast();
const { mutate: save, isPending: saving } = useMutation({
  fn: () => api.postJson(paths.x.save, form),
  onSuccess: () => toast.success(t("x.saved")),
  onError: (e) => toastError(e, "x.save_failed"),
});
```

Why not hand-rolled `useState(saving)` + `try/catch`:

- `useMutation` guards stale completions (`generationRef`) and unmounts
  (`mountedRef`), so a slow save that resolves after a newer one cannot flip
  `isPending` back or fire callbacks out of order — the hand-rolled version
  gets this wrong by default.
- `useErrorToast` normalizes the thrown value (`src/lib/errors.ts`), maps
  backend error codes to i18n keys and falls back to the caller's key. Never
  `toast.error((e as Error).message)`: raw backend text leaks untranslated
  into the UI.
- Keep *validation* toasts direct (`toast.error(t("x.required"))`): that is not
  an API failure and must not go through error normalization.
- For an inline failure surface (an `ErrorState` next to the content that
  failed), use `errorText(t, e, () => t("x.load_failed"))` from
  `src/lib/errors.ts`: the same normalization `useErrorToast` applies, with
  the fallback key lazy — it only resolves when the thrown value carries no
  mapped code and no backend message. `useErrorToast` is a thin wrapper over
  the same resolver; do not re-implement the mapping locally.
- Hand-rolled fan-out stays correct when one operator action fires several
  concurrent requests (e.g. the agents dock's per-row pull/push): a single
  `useMutation` holds one generation, so a sibling request's completion would
  be dropped. Those paths still route errors through `toastError`/`errorText`.
- Every action surface routes failures through the normalizer as of the wave-10
  sweep; do not add `formatThrownError` call sites — it renders a non-`Error`
  rejection as `[object Object]` and stays only for `ShellTerminal`'s
  deliberate 409 branch.
- When a hook drives actions bound to the route's resource id (e.g.
  `/agents/:id`), call the mutation's `reset()` from an effect on id change:
  a completion that lands after the operator switched resources must not fire
  `onSuccess` (toast, reload, history entry) against the new one.
- When the pending indicator must name *which* row is in flight, keep that
  identity in local state and wrap the mutation call (`await mutate(...)`) in
  `try/finally`; the mutation still owns error routing and the
  stale-completion guard. (The settings tree's `savingId`-style spinners and
  the users page's toggle/delete actions follow this.)

Reference migrations: `src/pages/settings/components/ExtC2Section.tsx` (the
settings tree) and the agent-detail hooks (`useAgentNotes`,
`useAgentQuickShell`, `useAgentDangerActions`) for the route-id reset pattern.

## Locale-aware formatting: `@/lib/intl`

Every date, time and grouped number rendered for the operator goes through
`src/lib/intl.ts` (`formatDateTime`, `formatDateOnly`, `formatTimeOnly`,
`formatNumber`). It formats with the **UI language** (`getLocale()` from
`src/lib/i18n`), never the browser default: an OS in `en-US` must not leak
`AM/PM` into a zh console, and vice versa.

- No bare `toLocaleString` / `toLocaleTimeString` / `toLocaleDateString` and no
  `Intl.*Format` without an explicit locale tag.
- `lib/utils.ts` (`formatTime`, `nowTime`) delegates to the helpers; keep new
  call sites on those, not on raw `Date` methods.
- Invalid input degrades to `-`; never render `Invalid Date`.

Pinned by `src/lib/intl.test.ts` (locale mapping, option pass-through).

## Store selectors: return stored references

`useAppStore((s) => s.x)` compares with `Object.is`. A selector that returns a
stored reference (even an object or array) needs **no** `useShallow` — the
store replaces the value only when it actually changes:

```tsx
// fine: `stats` gets a new reference only on fetch
const stats = useAppStore((s) => s.stats);
// needs useShallow: new array on every store update
const ids = useAppStore(useShallow((s) => s.agents.map((a) => a.id)));
```

For derived containers, prefer `useMemo` over a custom equality wrapper.

## Accessibility invariants

- Every form control has an accessible name: an associated label
  (`<Label htmlFor="x">` + `<Input id="x">`), a wrapping `<label>`, or an
  `aria-label` on the control. Caption-only `<Label>` elements are the legacy
  pattern and still outnumber associated ones; name the control you touch —
  do not mass-rewrite the repo. Placeholders are not labels.
- **Spot-checked 2026-10 (batch T)**: the six "label + control already has an
  id" candidates resolved to four controls already named by `aria-label`, one
  disabled input and one Switch that got real `htmlFor`/`id` pairs, and one
  trigger that got an `aria-label`. Keep this check in the loop when a form is
  touched.
- `TableHead` renders `scope="col"` by default; pass `scope="row"` explicitly
  for row headers.

## Dead code hygiene

- `npm run audit:unused-exports` should report **0 files**. When a helper stops
  being imported, delete it or drop its `export` — do not keep an exported
  symbol "for the API". A symbol that is only used inside its own file is not
  an export.
- Delete both `en` and `zh` entries together when a key loses its last caller
  (`scripts/prune-i18n.mjs` lists candidates). `npm run check:i18n` only fails
  on *used-but-missing* keys, so dead keys rot silently.
- One route = one lazy chunk (`src/lib/route-imports.ts` + `router.tsx`); never
  import a page statically from another page.

---

## UI, Styling & Design Tokens

### 1. Icon sizing

- Always use Tailwind v4 `size-N` (e.g. `size-4`); never pair `w-4 h-4` (`check-design-tokens.mjs` Rule 4 enforces this).
- Single-axis dimensions (e.g. `h-6`) and responsive variants (`sm:size-4`) are allowed.

### 2. Empty, loading, and error states

- Page- and table-level empty states must use `<EmptyState>` (`compact` inside table cells); do not hand-roll centered `text-muted-foreground` divs. Single-line muted annotations inside charts/mini-panels are allowed.
- Loading uses `Skeleton`/`Spinner`; fetch failures use `DataError` (retaining last good data on refresh); generic errors use `ErrorState`; outcome feedback uses `Banner`. Never use native `confirm()` — use `useConfirm()`.

### 3. Forms & `<Field>`

- Use `<Field>` (`components/ui/field.tsx`) as the single structure for label → control → hint/error (`gap-1.5`, `aria-describedby` via `fieldErrorId`).
- Mark required fields with `<Label required htmlFor=...>` (do not type `*` manually).
- Do not repeat `text-xs font-medium text-muted-foreground` on `<Label>` call sites (owned by the primitive); pass only layout classes (`mb-1.5`, `block`).

### 4. Spacing, typography & layout rhythm

- **Spacing (`p`/`m`/`gap`)** must use the spacing scale or tokens (`p-(--card-spacing)`, `gap-3`), never arbitrary px like `p-[13px]`. Content-driven layout constraints (`max-w-[200px]`, `min-h-[44px]`, `max-h-[400px]`) may use arbitrary px.
- **Font sizes** must use `text-<name>` (`micro`, `micro-sm`, `xs-sm`, `compact`, `page-title`, `section`, `stat-value`, `prose`). Never write `text-(--fs-*)` — Tailwind compiles it as `color:` and browsers drop it (`check-design-tokens.mjs` Rule 5/6).
- **Page rhythm** uses `--page-pad-x` / `--page-pad-y` / `--page-gap` (defined in `globals.css`). `AppLayout` owns outer padding; `PageContainer` owns max-width (`standard` / `wide` / `workspace`). Use `gap-(--page-gap)` for page-level vertical rhythm (never `space-y-4/5/6` on page roots, and note Tailwind v4 does not compile `space-y-(--page-gap)`). Sticky filter bars go in `PageContainer`'s `toolbar` slot (`stickyToolbar`).
- **Cards & list rows**: use `p-(--card-spacing)` (`p-0` for flush table cards); use `components/ui/list-row.tsx` for interactive list rows; wide tables must pin the trailing action column with `sticky-end` and hide secondary columns progressively (`max-md:hidden` .. `max-2xl:hidden`).
- **Dialogs & sheets**: use `DialogContent` `size` (`sm`/`md`/`lg`/`xl`/`2xl`/`full`) and `SheetContent` `size` (`xs`..`full`) instead of `max-w-*` or `w-[..vw]` in `className`.

### 5. Color, status roles & motion

- Always use design tokens (`--primary`, `--chart-*`); raw hex is blocked by `check-design-tokens.mjs`. Avoid no-op `/100` opacity suffixes.
- **Status colors have four roles** (`globals.css`, `lib/ui/statusStyles.ts`, gated by `check:contrast`):
  - `--X`: base hue for fills, borders, dots (never light-surface text).
  - `--X-solid`: solid chip/button fill.
  - `--X-foreground`: ink placed on `--X-solid`.
  - `--X-ink`: text/icon color on neutral surfaces and `bg-X/8..20` tints.
- Desktop styling is flat and opaque: cards use `rounded-lg` + a 1px border, no
  hover lift. No glass blur (`backdrop-blur`), decorative gradients, entrance
  animations or View Transitions; page swaps are instant. Colour
  transitions are ≤100ms and respect `prefers-reduced-motion`.

### 6. Copy & i18n

- All user-visible copy goes through `t("key")` with both `en` and `zh` added together (`check:i18n`).
- Non-hook library code may retain English fallback tokens (e.g. `"Aborted"`), but UI call sites must wrap them via `t(key, { message })` rather than rendering raw strings. Short universal labels (`REC`, `WS`, `N/A`, `fps`) may stay literal.
