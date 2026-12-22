# Email and signed-in learner UI

Implemented and checked on 2026-12-20 in the same separate `feat/guest-exam-frontend` worktree. This completes the milestone's email-based learner UI against development-only, contract-faithful fixtures. Google authentication is explicitly deferred. Real Go HTTP integration still must be validated before closing #21.

## Preview and retrieve a code

From the repository root:

```sh
cd frontend
npm ci
npm run dev:mock
```

1. Open `http://127.0.0.1:5173` and choose **Меню → Увійти або зареєструватися**.
2. Enter a synthetic address such as **anton@example.test**, then **Отримати код**.
3. Paste **http://127.0.0.1:5176/** into the address bar of a separate tab. Refresh that tab after requesting a code. Read the newest six-digit code for your address.
4. Return to the app, enter the code and choose **Підтвердити й увійти**. Home now has the signed-in menu with **Навчання за темами** and **Обліковий запис**.

Codes expire after 10 minutes; resend is available after 60 seconds. A successful resend invalidates the previous code. No code is hardcoded, printed in process logs or returned by the ordinary API. No email is sent. The mock accepts `.test` addresses and reserved `example.com` addresses only. The production frontend performs normal email validation and uses the normal API; the address restriction belongs only to the development sender.

The mailbox is a separate HTTP listener bound exclusively to `127.0.0.1:5176`. It is not `/api/v1`, not embedded in the app, and cannot authenticate a browser or skip verification. It rejects foreign Host/Origin/Referer requests and cross-origin browser access, supplies no CORS permission, and disallows framing/scripts. Open it directly rather than linking to it from another website. The app itself never calls this listener.

Stopping/restarting the mock clears its accounts, messages and all exam/practice data. A source reload restarts the API and mailbox together; this lifecycle was tested with actual synthetic delivery before and after reload. The normal preview requires both default ports to be free; an alternative mailbox port can be supplied with server-only `PDR_MOCK_MAILBOX_PORT`.

## Implemented paths

- Email code request, verification, wrong-code correction, editing the address, cooldown/resend, expiry/rate errors and cancellation/back navigation. Codes and challenge state stay in React memory; browser-bound flow material and sessions remain in HTTP-only cookies.
- Guest-active-exam gate at request and verification, including a second tab starting an exam after code delivery. The UI offers resume instead of sign-in while the guest exam is active.
- A new account claims ended exams from the proven guest session, preserving review and progress. Existing-account sign-in does not import new guest history and resumes the account's own active exam. Sign-in always opens Home; no caller-controlled return URL.
- Signed-in Home/menu, start/resume exam, results/review, and account/logout. Signed-in Home has no guest teaser. Guest Home, exam geometry and approved green/red feedback are preserved.
- Topics, aggregate/topic segmented progress, five-state counts/percent legend, ordered manifests, separate question details, first-unanswered entry, on-demand refreshed grid, response locking, uncertainty, immediate feedback and repeat/revisit behavior. A revisit displays only the latest status, never the old selection or correctness.
- Practice writes use a fresh UUID per intentional submission and preserve the exact UUID/payload on failed/lost-response retry. Feedback and progress update only after API acceptance. Replaying an older submission returns its original feedback with current aggregates.
- Account identities and logout. Email is the available sign-in method. The conditional add-email form uses the specified identity-link endpoints when an authenticated account lacks email; ordinary email-only preview accounts already have it. No Google authentication/linking endpoint or functioning Google control was added; Google is visibly disabled. No disconnect or history UI was introduced.

Signed-in sessions expire after 30 days in the mock as well as in cookie lifetime. Logout revokes the current session only, removes private UI state and exam hints, and preserves server-side account history for a later verified sign-in. Protected routes cannot be reopened from browser history after logout.

## API and build boundaries

All product requests are relative `/api/v1` requests using native fetch and same-origin cookies. No mock shortcut, mailbox call, public runtime-config endpoint, owner ID, score or deadline is sent by the frontend. Only exam position/skip markers use session storage. API sessions, identities, selected answers, feedback, progress, OTPs and deadlines never enter browser storage.

`frontend/dev/learner.ts` supplies email/account/topic/practice fixtures behind the normal HTTP contract. It starts with zero progress; the comparison script creates reference-matching progress through ordinary practice writes in isolated fixtures. There is no seeded progress in the shipped UI. The original synthetic bank/diagrams remain development-only.

The production build excludes the mock API, mailbox, synthetic questions/diagrams and development controls. The exclusion check now includes mailbox and browser-binding markers. No dependency was added. Backend/shared Go, API contract, Compose, CI, auth checkout, reference source and sharing were not edited. Nothing was pushed, opened as a PR, merged or deployed.

## Build and unit checks

```sh
npm --prefix frontend run check
npm --prefix frontend run build
npm --prefix frontend test
npm --prefix frontend run check:production
git diff --check
```

All **26** tests pass: the original 16 plus empty logout responses/stale-auth-response isolation and email binding/rotation, wrong/expired/replayed code, cooldown/failure limits, active-exam races, first-account import/existing-account resume, private-route/logout protection, session expiry/delivery failure, practice replay/current aggregates and a 357-question manifest. The source build retains the previously documented React Router `use client` bundler warning; the static app builds successfully.

## Browser behavior checks

`frontend/scripts/learner-smoke.mjs` checks 1280×900 and 390×844: random OTP through the separate mailbox; guest credential rotation/import/review; private menu/Home; topics/legend; no progress from a selection; lost practice response and exact retry; repeat/reload without previous answer disclosure; refreshed grid; account identity/Google-disabled state; logout/private state cleanup; and existing-account exam resume. It also checks wrong-code correction, cooldown UI, cross-tab completion gating, and actual mailbox Host/Origin rejection.

The isolated stress fixture is:

```sh
PDR_MOCK_MAILBOX_PORT=5180 PDR_MOCK_LARGE_TOPIC=1 PDR_MOCK_EMPTY_TOPIC=1 \
  npm --prefix frontend run dev:mock -- --port 5177 --bypass-lock
```

The browser test verifies all 357 controls in one grid, no per-question request fanout on grid open, scrolling/jumping to 357, last-boundary controls, an empty topic and zero-count legend. These are explicit test fixtures, not extra UI controls or production settings.

The original `browser-smoke.mjs` also passes again at desktop/mobile/320 px, including all four media fixtures, skip/grid, refresh/resume, third mistake, review deduplication, abandonment, complete pass, lost response, terminal conflict and offline expiry/reconnect at 17 versus 18 correct. The timeout fixture uses port 5174 and a distinct mailbox port:

```sh
PDR_MOCK_DURATION_SECONDS=5 PDR_MOCK_MAILBOX_PORT=5178 \
  npm --prefix frontend run dev:mock -- --port 5174 --bypass-lock
```

With approved Playwright available to Node (or `PDR_PLAYWRIGHT_MODULE` pointing at its installed module and `PDR_CHROME_PATH` at Chrome):

```sh
PDR_LARGE_ORIGIN=http://127.0.0.1:5177 PDR_LARGE_MAILBOX=http://127.0.0.1:5180 \
  node frontend/scripts/learner-smoke.mjs
PDR_SMOKE_SHORT_ORIGIN=http://127.0.0.1:5174 node frontend/scripts/browser-smoke.mjs
node frontend/scripts/visual-learner.mjs
node frontend/scripts/visual-reference.mjs
```

## Actual v13 visual comparison

The authorized, unmodified version 13 HTML and original car from the previous [visual comparison](frontend-visual-parity.md) were rendered locally at port 5175. The hosted reference and its access settings were never changed. `visual-learner.mjs` uses the reference's own form controls, and a fresh isolated local API/mailbox per width. It obtains local codes only from the mailbox and seeds synthetic comparison progress only through normal API writes.

At **1280×900 and 390×844**, 13 paired states per width cover email, code, signed-in Home/menu, topics, progress legend, practice before/after/repeat, practice grid, account, signed-in exam and logout. **300 measured boxes agree within 0.1 CSS px with no unexplained geometry differences.** The prior guest comparison is rerun separately to verify all 36 previously matched states.

The implementation now follows the reference's auth/account card widths, typography, borders and spacing; topic rows and segmented bars; practice question/status geometry; and fixed footer controls. Comparison also caught and resolved progress-card styles leaking into the legend dialog and an extra mobile account-row wrap caused by the longer disabled Google label. The original car asset and prior guest layout remain matched. The final guest rerun measured 656 boxes and produced 30 byte-identical PNG pairs; signed-in captures add 300 boxes and 12 byte-identical pairs. The remaining paint differences are the documented behavior/control differences below, plus isolated text rasterization edges.

Private evidence remains outside Git:

- `/private/tmp/pdr-learner-parity`: reference/local signed-in captures, paired PNGs, measurements and geometry comparison.
- `/private/tmp/pdr-learner-evidence`: functional captures, including 357-grid/empty-topic and imported exam review.
- `/private/tmp/pdr-parity/after`: repeated guest visual comparison.

Deliberate differences from v13 remain explicit: Google controls are unavailable; resend is 60 seconds rather than the prototype's 30; new accounts have zero progress; topic entry uses the first unanswered question; submitted answer rows retain approved green/red rather than the prototype's checked-blue override; and expiry/results depend on the server. Account does not invite an already signed-in learner to create another account after an exam. OTP mailbox and error/retry states are development/contract functionality, not copied prototype shortcuts.

## Approved exam-grid follow-up

The active exam grid now derives green ✓ / red × cells solely from saved `ExamSlot.feedback.correct`, using the same CSS colors as practice. Unsure does not affect this grid's colors; all practice states, stored uncertainty and review inclusion remain unchanged. Accessible status labels and a text legend accompany the markers. Skipped dots, neutral unanswered cells and the current outline remain visible. Accepted submissions update the grid; an unsubmitted selection or rejected write never reveals correctness. Reload/resume reads saved feedback from the ordinary API, with no new storage or API fields.

`node frontend/scripts/exam-grid-smoke.mjs` verifies guests and signed-in accounts at 1280×900 and 390×844: correct/wrong with and without unsure, selection and rejected-write neutrality, accepted updates, skip/current markers, refresh/Home resume and unchanged review inclusion. Captures are in `/private/tmp/pdr-exam-grid-evidence`. Build, 26 existing tests and production exclusion pass. The previous v13 measurements above describe the baseline before this approved change; the reference comparison now records the changed grid modal as an intentional difference and keeps checking its surrounding screen. The reference itself is unchanged. The main preview/API/mailbox stayed running throughout, without restarting or resetting existing sessions.

Real Go API integration and Safari/cross-browser rendering remain unverified. Conditional email linking for a pre-existing account without email is not a normal email-only preview path; Google-only accounts were not fabricated or bypassed for the demo. #21 should remain open until real-API validation is complete.
