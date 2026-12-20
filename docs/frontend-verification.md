# Guest frontend verification

The subsequent [complete learner verification](learner-ui-verification.md) adds email sign-in and signed-in flows; its current limitations supersede the initial deferred-UI list below.

Verified on 2026-12-20 in the separate `feat/guest-exam-frontend` worktree, based on `origin/main` at `ca73fe16dc429265816f8a56c7bab728b8b22b4a`. The normal checkout and in-progress auth branch were not switched or edited. This is the first guest slice of #20/#21; it does not close the full learner UI issue.

The subsequent [version 13 visual alignment report](frontend-visual-parity.md) supersedes the initial visual treatment and fixture copy described by this first pass. The same functional scenarios remain covered.

## Build and unit/contract checks

From the repository root:

```sh
npm ci --prefix frontend
npm --prefix frontend run check
npm --prefix frontend test
npm --prefix frontend run build
npm --prefix frontend run check:production
git diff --check
```

- Strict TypeScript check and production build pass.
- All 16 Vitest tests pass. They cover native fetch payloads/errors, validated storage hints, storage failure, the server-aligned countdown, guest owner isolation, fixed-ticket resume, no correctness before acceptance, answer validation, exact retries/conflicts, third-mistake termination, full completion, review filtering/order/deduplication, abandonment, and timeout with 17 versus 18 correct.
- The production artifact check scans all emitted files for the development API/cookie, synthetic question/diagram, and mock-control markers. It passes: only the HTML entry point, browser JS, and CSS are emitted. Development middleware and synthetic assets are not included.
- npm reports zero known vulnerabilities for the installed lockfile.
- Vite reports React Router's `use client` directive as a bundler warning. This client-only static app builds and runs successfully; no server component behavior is used.

## Desktop and mobile browser checks

`frontend/scripts/browser-smoke.mjs` uses the approved Playwright Chromium API with an existing tooling installation. It is not a new direct dependency. With Playwright available to Node, run two previews in separate terminals:

```sh
npm --prefix frontend run dev:mock
PDR_MOCK_DURATION_SECONDS=5 npm --prefix frontend run dev:mock -- --port 5174 --bypass-lock
```

Then run:

```sh
PDR_SMOKE_SHORT_ORIGIN=http://127.0.0.1:5174 node frontend/scripts/browser-smoke.mjs
```

The verification environment used installed Playwright and the existing Chrome binary via these optional script-only overrides:

```sh
PDR_PLAYWRIGHT_MODULE=/Users/phil/.cache/codex-runtimes/codex-primary-runtime/dependencies/node/node_modules/playwright/index.mjs \
PDR_CHROME_PATH='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome' \
PDR_SMOKE_SHORT_ORIGIN=http://127.0.0.1:5174 \
node frontend/scripts/browser-smoke.mjs
```

At 1280×900 and 390×844, the smoke checks exercise Home/menu and Escape focus return; starting a guest exam; selection versus submission; a failed answer preserving the selected choice and unsure flag; retry with immediate feedback and response locking; text-only, wide, tall/long-copy, and paired illustrations; image enlargement and focus return; footer clearance; on-demand grid, skipping and last-position return to outstanding questions; reload and Home resume; browser back/forward; third-mistake result; ordered wrong/unsure review; direct review refresh; abandonment/cancel; and empty review. They assert no horizontal overflow and verify that the HTTP-only guest cookie is not in browser storage. Session storage contains only position/skip hints and is cleared on termination.

At 320×740, all 20 answers are submitted through the UI, exercising each fixture again and reaching the passing result without a manual final-submit step. No horizontal overflow occurs.

A lost-response case lets the mock server accept an answer, drops that response, then retries the exact attempt URL and payload. Correctness stays hidden until the retry succeeds, with one accepted answer in the counters. A separate race ends the exam on the server before the pending answer is accepted and verifies that the terminal 409 summary routes directly to Result.

For timeout, the script submits 17 or 18 correct answers through the actual same-origin HTTP boundary, clears navigation hints, reloads to the first unanswered question, and goes offline. At zero, it asserts the checking state, disabled answer submission and absence of a provisional outcome. Reconnecting obtains the server's fail at 17 and pass at 18, both with the expired reason.

Screenshots are generated under `/tmp/pdr-frontend-evidence` (override with `PDR_SMOKE_OUTPUT`): `home-*`, `feedback-*`, `tall-*`, `paired-*`, `grid-*`, `wide-*`, `result-*`, `review-*`, and `offline-expiry-17/18.png`. These are synthetic fixtures, not official bank material. Home, question/media, grid and result/review captures were visually inspected.

The browser checks found and fixed the icon-only mobile menu's missing accessible name. The final source also protects accepted answers from older refresh responses and prevents completed requests navigating away after the learner has left the exam screen.

## Limits and deferred work

- All HTTP behavior here is from the development-only Node mock. The Go HTTP application is not implemented on this base, and real-API integration was explicitly deferred. The pure Go backend, API contract, Compose, and CI were not changed or tested as part of this slice.
- Full sign-in/account and topic/practice flows remain unimplemented. Their entry point explains availability rather than simulating an authenticated account.
- The mock stores data only for its Node process lifetime. Browser refresh/resume is verified; restarting the mock server intentionally loses its sessions. Its synthetic ticket is deterministic and repeats layout patterns with distinct question IDs.
- Production upstream routing, cookie security, durable persistence, real question/image authorization, Compose/CI Playwright smoke tests (#23), and cross-browser/Safari checks remain unverified. Deployment must serve the SPA shell for app routes and route `/api/…` to Go without a frontend fallback.
- No push, PR, merge, or deployment was performed.
