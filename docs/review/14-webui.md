# `webui` review

> **Remaining on main (2026-12-02):** 🟡 3 partly fixed · ⬜ 12 open. Fixed findings are removed; the others keep their numbers, which other files refer to. A 🟡 status line says what remains.

## Findings

### 🟡 4. [Medium] Ctrl/Cmd+D (the browser bookmark shortcut) deletes the selected treemap item, with no prompt once "do not ask again" is set (Confirmed)
- **Status:** 🟡 #755 leaves keys pressed with Ctrl, Cmd or Alt to the browser. Still open: matching `event.code` rather than the layout-aware `event.key`, and keys acting while the Help modal is open.
- **Where:** `frontend/src/components/TreeMapView.tsx:157-176`.
- **Problem:** The handler checks `event.code === 'KeyD' || event.key === 'Delete'` but ignores `metaKey`, `ctrlKey` and `altKey`. The `KeyP` branch does check modifiers. Cmd+D on macOS and Ctrl+D elsewhere, the near-universal "bookmark this page" shortcut, therefore calls `requestDelete()`. Its `preventDefault()` also suppresses the bookmark dialog. If the user previously ticked "Do not ask again" with "Delete Permanently", `requestDelete` → `performDelete(node, 'permanent')` runs at once. The same applies to `KeyO` (Cmd+O). Two smaller issues:
  - `event.code` is a physical key position, so on Dvorak the key labelled "E" deletes, while the help text says "D".
  - The handler ignores an open Help modal, so D still acts on the item selected behind it.
- **Why it matters:** A muscle-memory browser shortcut can cause a permanent deletion.
- **Suggestion:** Return early when `event.metaKey || event.ctrlKey || event.altKey`. Match `event.key.toLowerCase() === 'd'` (layout-aware) rather than `event.code`. Ignore keys while any modal is open: lift `showHelp` into the check, or use one modal stack. Add a test that Ctrl+D and Cmd+D do nothing.

### ⬜ 5. [Medium] File names that are not valid UTF-8 are sent lossily, so the browser can act on a *different* item (Confirmed with a throwaway test)
- **Status:** ⬜ Open: `toNodeJSON`/`childByName` unchanged; the `Deleter` (#739) checks the resolved sibling's path, which is valid, so it does not catch this.
- **Where:** `tree.go:71` (`Path: it.GetPath()` passed through `encoding/json`), `tree.go:293-303` (`childByName` matches exactly).
- **Problem:** `encoding/json` replaces invalid UTF-8 bytes with U+FFFD. This is common on Linux, for example with Latin-1 names from old archives. Two outcomes follow:
  - Navigate, delete and reveal on such an item return 404, because the name the browser sends back no longer matches.
  - If a sibling's name really is the U+FFFD form, the request resolves to that sibling. My test built `a\xff` and `a\uFFFD` under one root. The wire path for `a\xff` came back as `/x/root/a�`, and `findNode` returned the *other* file. A delete or reveal would then hit the wrong item, and both look identical in the UI.
- **Why it matters:** This is a data-safety problem: the item deleted may not be the item the user confirmed.
- **Suggestion:** Do not use lossy paths as identifiers. Either:
  - Send an opaque, lossless identifier, such as base64 of the raw path bytes, or a child-index path like `0/17/3` checked against a tree generation; or
  - At minimum, have `childByName` refuse when the segment contains U+FFFD and more than one child (or a child whose name is not valid UTF-8) maps to it. Refuse destructive actions on names that are not valid UTF-8.

### ⬜ 6. [Medium] `GET /api/v1/nodes` has no size limit, and the file table renders every row (Confirmed by code)
- **Status:** ⬜ Open: `buildNodeResponse` still appends every child; `FileTable.tsx` unchanged.
- **Where:** `tree.go:307-319` (all children, no limit), `frontend/src/components/FileTable.tsx:79-145` (no virtualization), `handlers.go:320-326` (`json.Encoder.Encode` buffers the whole document).
- **Problem:** `/tree` is capped at `maxTreeNodes`, but `/nodes` serializes every immediate child. Each one carries its full absolute path and cleanup annotations, about 150-300 B. A directory with 10⁶ entries (mail spools, caches, `node_modules/.cache`, CI artifact dirs) produces a JSON body of hundreds of MB. The server builds it in memory, the browser parses it, and React then mounts a million `<tr>`. `colorMapFor` and `computeSlices` also sort the full list on each render. The TUI handles the same directory fine.
- **Why it matters:** The server spikes in memory and the tab freezes on exactly the large directories a disk-usage tool exists to find.
- **Suggestion:** Cap `children` (for example at the top 1,000 for the active sort) and report `childrenTotal`/`truncated` so the UI can show "N more…". Optionally add `offset`/`limit` paging. Virtualize the table, or render only the first N rows. Dropping `path` from children (it is `parent.path + name`) would also cut payloads by more than half.

### ⬜ 7. [Medium] Ctrl-C always takes 5 seconds while any browser tab is open (Confirmed, reproduced)
- **Status:** ⬜ Open: `server.go` and the SSE loop in `handleEvents` unchanged.
- **Where:** `server.go:44-62`, `handlers.go:286-297`.
- **Problem:** `srv.Shutdown` waits for active connections to go idle. The SSE handler never goes idle: it only exits on `r.Context().Done()` or a closed channel, and `Shutdown` triggers neither. A standalone copy of this pattern printed `Shutdown returned after 5.001s: context deadline exceeded`. `StartUILoop` then waits on `shutdownDone`, so every exit with the UI open hangs for the full timeout and logs a spurious "shutdown" error. `srv.Close()` is never called after the timeout.
- **Why it matters:** gdu feels stuck on exit, and the error log is misleading.
- **Suggestion:** Either close the hub in `srv.RegisterOnShutdown(...)` (e.g. a `hub.closeAll()` that closes every subscriber channel, so handlers return through `!open`), or give the server a `BaseContext` derived from a context that is cancelled before `Shutdown`. Call `srv.Close()` if `Shutdown` times out. Add a test that starts `StartUILoop` (or factor out `serve(ctx, listener)`), opens `/api/v1/events`, cancels, and asserts it returns in under 1 s.

### 🟡 9. [Low] `--collapse-path` is silently ignored, and several fields and methods are dead (Confirmed)
- **Status:** 🟡 #740 calls `ReadFromStorage` again for `-r`; #758 removes the dead `collapsePath`. Remains: `--collapse-path` is still silently ignored by the web UI, `getter` is never read, and the error state is still unreachable.
- **Where:** `webui.go:48,122-124` (`collapsePath` is written, never read), `webui.go:40,132` (`getter` is never read), `webui.go:262-281` (`ReadFromStorage` is never called by `cmd/gdu/app`), `handlers.go:64,87-89` with `App.tsx:17-24` (the "error" state can only come from `ReadAnalysis`, whose error aborts `Run` before `StartUILoop`, so the error screen cannot be reached).
- **Why it matters:** Users get no feedback that a flag has no effect, and the dead code makes the interface look wider than it is (architecture-todo P7, still valid).
- **Suggestion:** Implement collapsing in `buildNodeResponse`/`buildTree` or warn when the flag is used with `--web`. Delete `getter`. Either surface scan errors properly or drop the error state.

### 🟡 10. [Low] Under backpressure the hub drops the newest status snapshot, and two publish races can leave clients on stale state (Confirmed by code; races Suspected)
- **Status:** 🟡 The progress-poller race is gone (#740, merged): the session observer stops before `Scan` returns, so no tick can publish after the final status. Remains: `publish` still drops the newest message when a buffer is full, classifier publishes still compute `statusJSON()` outside the hub lock, and the client `fetchStatus` can still roll status back.
- **Where:** `hub.go:41-51`, `webui.go:294-298`, `frontend/src/model.tsx:214-217`.
- **Problem:**
  - Each message is a full state snapshot. When a subscriber's 8-slot buffer is full, `publish` drops the *new* message and keeps 8 stale ones. The final `done` or `classifying:false` message, after which nothing more is published, can be the one lost.
  - `statusJSON()` is computed outside the hub lock. A poller tick that read `scanning=true` can therefore publish *after* the final "done" message and overwrite `hub.last`.
  - On the client, `fetchStatus().then(setStatus)` can resolve after the first SSE message and roll the status back to an older state.
- **Why it matters:** The UI can stay stuck on "Scanning…" or "classifying…" until something else publishes.
- **Suggestion:** Use latest-value semantics: a buffer of 1 with drain-then-send, or a notify channel from which the handler reads `h.last`. Add a monotonically increasing `seq` to `statusResponse`. Have publish ignore older sequence numbers and the client ignore older ones too. Alternatively, drop the redundant `fetchStatus`, since SSE already sends the current state on connect.

### ⬜ 11. [Low] Every path lookup copies and sorts every directory it passes through (Confirmed by code)
- **Status:** ⬜ Open: `childByName` now uses `GetFiles(SortByName, …)`, which still copies and sorts (`pkg/analyze/file.go:372`).
- **Where:** `tree.go:293-303` → `pkg/analyze/file.go:416-432`.
- **Problem:** `childByName` calls `GetFilesLocked(SortByName, …)`, which copies and fully sorts the child slice and then scans it linearly. `findNode` does this once per path segment, on every `/nodes`, `/tree`, `/categories`, delete and reveal request, and `removeNode` does it once more (`cleanup.go:175`). Under a directory with 10⁶ entries, each request costs O(n log n) per level before any real work.
- **Suggestion:** Look children up under `RLock` with `Files.FindByName`, as `RemoveFileByName` already does, or add `fs.Item.GetChild(name)`. Opaque IDs (finding 5) would remove the walk entirely.

### ⬜ 12. [Low] The printed and opened URL cannot perform actions when bound to a wildcard or LAN address (Confirmed by code)
- **Status:** ⬜ Open: `action_token.go` and `server.go` unchanged.
- **Where:** `action_token.go:43-45`, `server.go:28`, `server.go:134-136`.
- **Problem:** `--web-listen :8080` prints `http://[::]:8080/?token=…`, and `--web-listen 0.0.0.0:8080` prints `http://0.0.0.0:…`. Recent Chrome blocks `0.0.0.0` outright. Where the page does load, `Host` is not loopback, so `isLocalRequest` is false: `deleteAllowed` is hidden and every action returns 403, even on the same machine. The same happens with an explicit LAN IP.
- **Suggestion:** When the listener address is unspecified, print and open `http://127.0.0.1:PORT/?token=…` (or `localhost`) for local use, and separately print the network address together with the "read-only remotely" warning.

### ⬜ 13. [Low] Missing hardening headers; directory listing; SPA fallback hides 404s (Confirmed with curl)
- **Status:** ⬜ Open: `embed.go` unchanged.
- **Where:** `embed.go:20-45`, `handlers.go:320-330`.
- **Problem:**
  - No `X-Frame-Options`/`frame-ancestors` header, so the UI can be framed for clickjacking of the delete buttons and keys. Per-tab `sessionStorage` and storage partitioning make this hard, but it is free to close.
  - No CSP (the inline token script can be allowed by hash) and no `X-Content-Type-Options: nosniff` on JSON.
  - `GET /assets/` returns an `http.FileServer` directory listing.
  - Any unknown path, including `/api/v1/nope`, returns `index.html` with status 200, although the SPA has no client-side routing. With the relative `base: './'`, a nested URL such as `/a/b` then loads `/a/assets/*.js` as HTML.
- **Suggestion:** Add a small header middleware: `X-Frame-Options: DENY`, `Content-Security-Policy: default-src 'self'; script-src 'self' 'sha256-…'; frame-ancestors 'none'`, and `nosniff`. Return 404 for missing `/assets/*` and `/api/*`, and serve `index.html` only for `/`.

### ⬜ 14. [Low] Deletion is enabled for trees imported with `-f report.json` (Suspected risk)
- **Status:** ⬜ Open: deletion stays enabled for `-f`, and relative roots still resolve against the cwd. #739's `Deleter` only refuses names that escape a root (`..`, `/etc`).
- **Where:** `webui.go:238-260`, `handlers.go:135-146`.
- **Problem:** The paths in a report are taken as written. The report may describe another machine, or carry a relative root that is then resolved against the current directory: `checkNotRelocated` and `os.RemoveAll` both resolve relative paths against CWD. Sizes shown in the dialog are the report's sizes, not what is on disk. The TUI behaves the same, but the web UI's multi-delete makes the risk larger.
- **Suggestion:** Disable deletion for imported analyses, or reject non-absolute roots in `ReadAnalysis` and `Lstat` the target first, refusing when it is gone or of a different type.

### ⬜ 15. [Low] A failed or partial delete leaves the tree stale (Confirmed by code)
- **Status:** ⬜ Open: `removeNode` (`cleanup.go:169-173`) still only calls `treeChanged()` on error.
- **Where:** `cleanup.go:169-173`.
- **Problem:** When `os.RemoveAll` fails halfway, for example on a permission error deep inside, part of the subtree is gone on disk, but the in-memory node keeps its old size and children. `treeChanged()` only reclassifies. The frontend restores the item, so the user sees the original size.
- **Suggestion:** On error, re-stat or rescan the node's subtree (`Analyzer.AnalyzeDir(node.GetPath())` with the parent attached). At minimum, flag the node (`!`) and say "partially deleted" in the error.

### ⬜ 16. [Low] SSE subscribers are unbounded and writes have no deadline (Suspected)
- **Status:** ⬜ Open: `hub.go`, `handleEvents` and the server timeouts unchanged.
- **Where:** `hub.go:20-27`, `handlers.go:263-298`, `server.go:39-42`.
- **Problem:** No `WriteTimeout`/`IdleTimeout`, and no subscriber cap. A stalled reader holds its goroutine indefinitely in `Fprintf`. On a non-loopback bind, anyone can open thousands of `/events` streams, each one iterated on every 100 ms publish, with a JSON round trip per remote client in `statusJSONForClient`.
- **Suggestion:** Cap subscribers (for example at 32). Use `http.ResponseController.SetWriteDeadline` for each SSE write. Set `IdleTimeout`. Once finding 1 lands, unauthenticated clients cannot subscribe at all.

### ⬜ 17. [Low] Frontend: no "disconnected" state, and swallowed status errors (Confirmed by code)
- **Status:** ⬜ Open: frontend unchanged.
- **Where:** `frontend/src/api.ts:96-106`, `frontend/src/model.tsx:215`.
- **Problem:** `EventSource` has no `onerror`. After gdu exits, the page keeps showing stale data with live-looking buttons, and every action fails with a generic network error. If the first `fetchStatus` fails and SSE never connects, the app shows "Connecting…" forever.
- **Suggestion:** Track the connection state in the model and show a banner ("gdu is no longer running") when the source reaches `CLOSED` or keeps erroring.

### ⬜ 18. [Low] Rendering cost on hover (Suspected; not profiled)
- **Status:** ⬜ Open: frontend unchanged.
- **Where:** `frontend/src/App.tsx:30` (`model={{ ...model, status, currentPath }}` creates a new context value on every render), `frontend/src/components/TreeMap.tsx:208-216`.
- **Problem:** Every `mouseenter` sets `hoveredPath` in the shared model. That re-renders every context consumer, and `TreeMap` re-renders up to 2,000 `<g>` elements with `foreignObject` labels. Each one also calls `deletionStateOf`, which is O(number of deletions). The same happens on every SSE tick while classifying.
- **Suggestion:** Memoize the provider value. Move hover into its own small context, or into local `TreeMap` state with a callback. Wrap the tiles in `React.memo`, keyed on the per-tile props. Precompute a `Set` of deletion prefixes once per `deletions` change.

### ⬜ 19. [Nit] Smaller issues
- **Status:** ⬜ Open: all items unchanged (`analyze.IsArchiveDir` now exists since #742, but `isArchiveType` still matches type names).
- `browserCommand` splits the configured command with `strings.Fields` (`browser.go:23`), so `open -a "Google Chrome"` or any launcher path with spaces cannot be expressed. Use shell-words parsing or a list in YAML.
- `README.md:212` says D "permanently delete[s]" after confirmation, but the dialog offers Trash or Permanent.
- `browser_test.go:22,35`: the `time.Sleep` calls assert nothing.
- `isArchiveType` matches on type-name strings (`tree.go:172-178`). An `analyze.IsArchiveDir(fs.Item)` helper or a marker interface would keep this check in step with `pkg/analyze`.
- `buildCategoryTree` dereferences `nodes[c.category]` without a nil check (`cleanup.go:277-279`). It is safe today only because `Totals` and `Match` are kept consistent by `pkg/cleanup`. A cheap guard would turn a future inconsistency into a skipped item instead of a 500.
- Out of scope but at this package's boundary: the `--enable-profiling` pprof server on `localhost:6060` (`cmd/gdu/app/app.go:774-782`) has no `Host` check, so pprof, including `/debug/pprof/cmdline` with the scanned paths, is open to DNS rebinding. Reuse `requireSafeHost` there.

## Design suggestions

- ⬜ **Opaque node identifiers instead of paths (M).** Fixes finding 5, removes the per-request walk and sort (finding 11), shrinks payloads (finding 6), and makes "this request targets exactly the node the user saw" structural. For example, a per-tree `uint64` id map that is rebuilt on `treeChanged`, with requests carrying `{id, gen}` and refused when `gen` is stale.
- ⬜ **One auth middleware and one header middleware (S).** `requireToken` for all of `/api/*`, `requireLocal` added for actions, and a `securityHeaders` wrapper. Today the policy is spread across `routes`, `handleStatus`, `handleEvents` and `statusJSONForClient`. Re-marshalling the status for each remote client becomes unnecessary once "remote" simply means "no actions".
- ⬜ **`CreateUI(Options)` (S).** Eight positional parameters, four of them bools (`webui.go:83-92`), plus several setters that must be called before `StartUILoop` and without locks (`SetTrashCommand`, `SetCleanupConfig`, `SetCollapsePath`). An immutable options struct makes the "configure before serving" contract explicit and removes the unlocked writes.
- ⬜ **Serve lifecycle seam (S).** Split `StartUILoop` into `serve(ctx, net.Listener) error` plus the signal wiring, so shutdown, timeouts and SSE teardown can be tested (finding 7).
- ⬜ **Hub with latest-value semantics and sequence numbers (S).** See finding 10. That also allows dropping the `fetchStatus`-then-SSE double path in the frontend.
- 🟡 **Narrow the tree dependency (M, ties to architecture-todo P3).** (#757: `fs.Item` is the read facet, and removal goes through the deleter and `analyze.RemoveEntry`; not tested against every analyzer) `webui` needs a read facet (name, sizes, children, parent, path) plus "remove child". Expressing that as a small interface, and testing the package against every analyzer, would have caught finding 2.
- ⬜ **Frontend: split `GduModel` (M).** The single 40-field context mixes rarely changing data (status, node), hot UI state (hover) and action state (deletions). Separate contexts or a selector-based store would remove most re-renders (finding 18) and make the views easier to test in isolation.
- ⬜ **Dist check (S).** `git diff --exit-code -- webui/dist` misses newly added untracked files. Today that only works because `index.html` changes with every hash. `git status --porcelain webui/dist` would be robust. The check passes today: I rebuilt into a temp dir and the output is identical to the committed bundle.

## Test gaps

- **Go:**
  - ⬜ `StartUILoop`/serve: shutdown with an open `/api/v1/events` connection returns promptly; `srv.Close` after a timeout.
  - 🟡 Web UI against every analyzer (`CreateStoredAnalyzer` badger, sqlite, sequential, parallel-top-dir): `/nodes`, `/tree`, delete. This would have caught finding 2. `TestReadFromStorage` now reads and classifies a badger tree; no per-analyzer `/nodes`/`/tree`/delete test. (#740, #742)
  - ⬜ `--web` with `-d` (in `cmd/gdu/app`): rejected, or renders devices.
  - ⬜ A name with invalid UTF-8 next to a U+FFFD sibling (in-memory tree, so it runs on macOS too): navigate and delete must target the right item or refuse.
  - ⬜ The read endpoints reject requests without a token (after finding 1). Today there is no test asserting *any* access policy for GET routes.
  - ⬜ `requireSafeHost` edge cases: empty `Host`, `foo.localhost`, IPv6 `[::1]`, `127.1`, and a configured DNS host with a different case.
  - ⬜ Hub: a full subscriber still ends up with the latest message; publish ordering under concurrent publishers.
  - ⬜ `revealCommand` uses `-R` / `/select,` (after finding 3).
  - ⬜ `/api/v1/nodes` on a directory with more than N children is truncated and marked (after finding 6).
  - ⬜ A partial-delete failure updates or flags the node (finding 15).
  - ⬜ `actionURL` for wildcard listeners (finding 12).
- **Frontend:**
  - ⬜ Ctrl+D, Cmd+D, Alt+D and Cmd+O do nothing; D does nothing while Help is open (finding 4).
  - ⬜ SSE: `onmessage` updates status, malformed frames are ignored, an error or close shows a disconnected banner, and an out-of-order `fetchStatus` does not roll status back.
  - ⬜ The inline token-stripping script in `index.html` is never run under vitest. Extract it into a tiny module (still loaded before the bundle) and test that it removes `token`, survives a `sessionStorage` exception, and keeps other query params.
  - ⬜ A regression guard for file names such as `<img src=x onerror=…>` and names containing `"`/newlines, checked in the table, breadcrumbs, treemap label, tooltip and delete dialog.
  - ⬜ Rendering budget: a directory with 10⁴–10⁵ children renders a bounded number of rows (after finding 6).
