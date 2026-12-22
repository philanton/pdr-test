# Frontend standards

Approved baseline: [issue #20](https://github.com/philanton/pdr-test/issues/20), [product design](product-design.md), and [HTTP contract](http-api.md). The milestone implements guest and signed-in Home/exams/results/review, email authentication, topics/practice/progress and account/logout for [#21](https://github.com/philanton/pdr-test/issues/21). Google is explicitly deferred. Real API validation and Compose/CI smoke coverage remain separate work; #21 must not close based on mocks alone. See the [complete learner preview and verification guide](learner-ui-verification.md).

## Stack and direct dependency catalog

Use npm and commit `frontend/package-lock.json`. Run `npm ci` for reproducible installs. Node 22.12 or newer is required by this tooling.

| Direct dependency | Purpose |
| --- | --- |
| `react`, `react-dom` | Components, transient state, and browser rendering. |
| `react-router` | Declarative `BrowserRouter`, `Routes`, links and browser history. No framework/data-router architecture. |
| `typescript` | Strict static checking of browser and development-server code. |
| `@types/react`, `@types/react-dom`, `@types/node` | Type declarations for the approved React and Node tooling. |
| `vite` | Development server and static production build; native JSX transform, no extra React plugin. |
| `vitest` | Unit and development-contract tests in Node, without a DOM test dependency. |

Use native `fetch`, ordinary React hooks and plain CSS with shared design variables. No state library, UI kit, CSS framework, HTTP client, or additional direct dependency without human approval. Playwright/Chromium is approved for the separate Compose browser smoke test in #23; this slice does not add that dependency or change CI. The lockfile pins the installed versions.

## State and transport

Keep fetched sessions, tickets, feedback, review, selected choices, uncertainty and request status in React memory. The HTTP-only cookie owns identity. Never put credentials, answers, scores, deadlines, or entire API responses in browser storage.

The only persisted UI hints are `sessionStorage["pdr:exam:" + examId]` with `{position, skipped}`. Fetch the owner's exam before applying them, validate positions against its slots, and remove answered skip markers. Missing, invalid or inaccessible storage falls back to the first unanswered slot. Terminal exams discard hints. Logout clears all exam hints and private in-memory state. Selection is never a submission. Changing questions discards an unsubmitted local selection.

Call relative `/api/v1` URLs with same-origin credentials and no-store caching. Do not expose secrets or upstream hosts in the bundle. No public runtime config endpoint/file is needed. Deployment routes `/api/…` to Go and serves the frontend shell for other app paths, including direct loads of result/review; never apply the shell fallback to API requests. Upstream routing belongs outside the JS bundle. Vite preview is a static-artifact check, not an API server.

Merge accepted feedback into its request's slot and update counters/outcomes from `ExamSummary`. Correctness is absent before acceptance. After an uncertain or failed write, retain the exact retry payload and attempt ID, lock editing, and let the learner retry; do not optimistically score. Revalidate on resume, visibility/focus and reconnection. A terminal conflict summary routes directly to Result; other conflicts trigger a full exam read. A client timer estimates remaining time from `server_time`, `deadline_at`, and monotonic elapsed time. At zero, block fresh answers, fetch the authoritative exam and retry every five seconds/after reconnect; show a checking state until a server result arrives. Never calculate pass/fail in browser code or add a final-submit request.

## Interface conventions

The visual reference is the approved [version 13 clickable site](https://pdr-test-exam-review.polishedtoast8.chatgpt.site). Follow its actual rendered geometry and typography; see the [matched-screen report](frontend-visual-parity.md) for evidence and deliberately retained v1 differences. Do not import prototype authentication, scoring or browser persistence.

Use Ukrainian copy, the existing original car asset, and the exact blue/yellow product palette. Keep header/content at 760 px including padding, use 44 px minimum controls, and preserve safe-area/footer clearance. Use real radios and checkboxes, visible keyboard focus, textual status markers, native modal dialogs with focus restoration, and an on-demand five-column question grid. The exam grid shows saved correct/wrong answers using practice green/red plus ✓/× and accessible labels, ignoring uncertainty only for its coloring; skipped and unanswered remain distinct. Never expose correctness for an unsubmitted selection. The practice grid retains all five latest-result states. Images use contain sizing and an accessible enlargement dialog. Short, wide, tall/long-copy, and paired synthetic fixtures exercise layout without publishing licensed question-bank content.

## Development API

`npm run dev:mock` explicitly enables Vite middleware in `frontend/dev`. The browser still makes real native HTTP requests to `/api/v1`; it has no fetch replacement. The middleware creates an HTTP-only, SameSite=Lax development guest cookie, isolates owners, keeps exams only in its Node process, and handles scoring, deadlines, replay, abandonment and review. Refreshing the browser retains the ticket; restarting the server clears all mock sessions. The deterministic synthetic ticket repeats layout patterns with unique question IDs and is not a production random-ticket implementation. The development sender delivers random, expiring synthetic email codes to a separate loopback-only mailbox at `http://127.0.0.1:5176/`; it sends no email and never logs or returns codes through the ordinary API. Browser binding, fresh credentials, the active-exam gate, account import/resume, protected topic/practice data and logout follow the contract. Google is unavailable.

The mailbox is opened only after Vite listens, and closed through its dev-plugin lifecycle; source restarts replace API/mailbox together. Mailbox Host/Origin/Referer checks, no CORS and a restrictive CSP keep it separate from the product API.

The mock modules and fixtures are imported only by Vite's `serve`/`mock` config branch, never by browser source or a production entry point. Synthetic diagrams are served by the middleware, not copied to public build assets. Do not deploy the mock development server. Plain `npm run dev` and production builds require the real same-origin API. For local failure/expiry checks, the mock process accepts `PDR_MOCK_FAIL_ANSWER_ONCE=1` and `PDR_MOCK_DURATION_SECONDS=5`; these are development-process controls, never browser configuration. Default duration is 20 minutes. These fixtures verify the frontend boundary; they do not validate the Go HTTP implementation.

## Commands

From `frontend/`:

```sh
npm ci
npm run dev:mock
npm run check
npm test
npm run build
npm run check:production
```

Open http://127.0.0.1:5173. Stop with Ctrl-C. To use a shortened deadline/fail the first answer, stop the server and run:

```sh
PDR_MOCK_DURATION_SECONDS=30 PDR_MOCK_FAIL_ANSWER_ONCE=1 npm run dev:mock
```

`npm run preview` serves `dist` at http://127.0.0.1:4173 with no mock API. Real-API proxy/hosting/validation, Google and the Compose/CI Playwright test remain deferred. Review the [verification report](frontend-verification.md) alongside this document for exact commands, browser evidence, and current limits.

API error messages and field-hint values are English diagnostics and must never
be rendered directly. Map existing status, endpoint, field keys and exam state
locally to Ukrainian text; unexpected exceptions use a safe Ukrainian fallback.
