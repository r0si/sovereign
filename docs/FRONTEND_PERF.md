# Desktop console delivery

The React console is no longer hosted by the Teamserver. It ships only inside the
Windows Wails v2 desktop client (`dist/sovereign-desktop.exe`), which embeds
`frontend/out` through `//go:embed all:frontend_dist`. This page records the
delivery contract, bundle budgets and the verification commands for that path.

## Where it lives

| File | Role |
| --- | --- |
| `scripts/build-desktop.ps1` | `npm run build` → sync `frontend/out` into `desktop/frontend_dist` → `wails build` (or `go build -tags production`) |
| `desktop/handler.go` | Custom Wails asset handler: proxies API/WS requests and returns `index.html` for deep client routes after injecting `/wails/runtime.js` and `/wails/ipc.js` |
| `desktop/proxy.go` | Loopback proxy to the selected Teamserver; requires a per-process capability token |
| `frontend/scripts/check-bundle.mjs` | Raw bundle budget, critical-path referee and font ceiling (0 B: system fonts only) |
| `frontend/vite.config.ts` | `manualChunks`, incl. the measured base-ui core/forms split |
| `frontend/src/lib/route-prefetch.ts` + `route-imports.ts` | Hover/focus route prefetch; shared with `router.tsx` (no idle warm-up) |

The Teamserver serves `/api/*`, `/ws`, `/health`, `/ready`, beacon endpoints and
artifact downloads only. The root path and the retired `/login` page are not
console shells and are not part of the operator API.

## Routing and runtime contract

- Static files in `frontend/out` (assets, favicon, vendored xterm/vis-network)
  are served by Wails' `AssetServer` from the embedded `fs.FS`.
- Deep client routes such as `/connect`, `/dashboard` and `/beacons/:id/...`
  are served `index.html` by `desktop/handler.go`. Because Wails only injects
  its runtime for paths ending in `/` or `/index.html`, the handler injects the
  two runtime scripts itself; `injectWailsRuntime` is idempotent.
- API calls are proxied over HTTP and WebSockets through the loopback proxy at
  `http://127.0.0.1:<ephemeral>/`. The login entry point is `POST /api/login`
  (form body, JSON envelope response); the desktop connection page is `/connect`.
- Downloads in the console route through the native Wails Save File
  dialog (`downloadBlob` → `SaveFile`).

## Bundle budgets

`frontend/scripts/check-bundle.mjs` enforces raw bytes (compression does not
change what it measures):

- Total JS + CSS budget: 5.0 MB
- Critical path (entry + transitive static imports): 675 KiB
- Authenticated path (critical path + shell chrome): 720 KiB
- Fonts (`woff2` total): 300 KiB ceiling; the desktop console currently emits
  0 B because it uses the Windows system font stack (`Segoe UI`, `Cascadia Mono`).

`npm run build` writes `frontend/out`; `npm run check:bundle` reads that output
and must run after a build. The production-alias split keeps the English
dictionary out of the synchronous entry; per-page dictionaries and page-only
base-ui/icons are lazy chunks.

## Verification commands

```powershell
cd frontend
npm run build
npm run check
npm run test
npm run lint
npx tsc --noEmit
npm run check:bundle
cd ..
powershell -ExecutionPolicy Bypass -File scripts/build-desktop.ps1
```

`desktop/` has its own Go module; CI runs `go vet` and `go test` there after
copying `frontend/out` into `desktop/frontend_dist`.
