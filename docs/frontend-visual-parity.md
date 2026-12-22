# Version 13 visual comparison

See the subsequent [signed-in learner comparison](learner-ui-verification.md) for the completed email, topic/practice and account screens. This report records the guest visual baseline.

Compared on 2026-12-20 on `feat/guest-exam-frontend`, continuing the separate frontend worktree. This is visual verification of the in-scope guest screens, not a claim about the deferred signed-in product or real Go API integration.

## Reference and access

The approved reference is [PDR Test version 13](https://pdr-test-exam-review.polishedtoast8.chatgpt.site). The connected Sites account confirmed saved version 13, source commit `b10dc8553d503a1d9d11cec7e665d19355926893`, version ID `appgprj_6b22854578288191826c6a80c7cd5e6c~appgver_762268d075d4819180bbc10ca481f8a5`.

The ordinary browser reached the private sign-in gate. Authorized Sites service access returned the actual published HTML and `car.svg` with HTTP 200. The unmodified HTML was rendered locally at `http://127.0.0.1:5175` for controlled comparisons. This was the actual version 13 source, not a reconstruction from the product-design document. The car SVG is byte-for-byte identical to the existing `assets/logo.svg`.

The Site's sharing, settings, source repository, saved versions and deployment were never modified. No new source-write credential was requested. Reference HTML and credentials are not committed. Only the reference's CSS treatment and explicitly synthetic question/diagram fixtures were carried into the frontend; its authentication, scoring, storage, and prototype state code were not copied.

## Matched screens

At **1280×900** and **390×844**, both versions used identical synthetic prompts, options, diagrams, chosen answers, uncertainty flags, question positions, skip markers and results. Each width has 18 matched states:

| Area | States |
| --- | --- |
| Home | Initial Home, open guest menu, active-exam resume Home and latest-result Home. |
| Exam | Unselected short question, selected/unsure, accepted correct/unsure feedback, wide image, tall image/long prompt/five choices, paired strip/portrait images, image enlargement, and open question grid. |
| Results | Third-mistake failure, complete 20/20 pass, and abandonment. |
| Review | Four wrong-or-unsure items in exam order, and empty review. |
| Confirmation | Abandonment dialog. |

The comparison checked **656 rendered boxes across 36 states**. Position, dimensions, typography, padding, radii and non-exempt colors/borders agree within **0.1 CSS px**. Native React Router links retain actual navigation semantics; their transparent menu surface paints identically over the white popover. Controls are matched by rendered position rather than the prototype's DOM order.

**27 of the 36 PNG pairs are byte-identical.** The other nine have only the retained answer-state colors described below (three pairs) or 1–9 differing raster pixels in SVG/text edges (six pairs: desktop abandonment dialog, desktop latest-result Home, desktop paired media, desktop failure result, mobile paired media, mobile review). No unexplained layout or typography discrepancy remains in the checked states. Countdown values are live estimates and are not asserted to remain synchronized between separate runs.

## Discrepancies resolved

- Replaced the invented outer Home label, footer, book symbol and arrow treatments with the actual reference hierarchy and copy.
- Matched the system font stack, weights, responsive heading sizes/line breaks, 22 px card geometry, header tagline, natural Home/exam header heights, exact menu icon/popover, original car and negatively rotated yellow plate.
- Matched equal-width stat tiles, the compact Home CTA, guest/resume note, learning teaser layout and mobile sign-in button width.
- Removed the extra question card surface; matched the progress row/track, full-width grid trigger, yellow question badge, prompt/choice spacing, choice letters and bordered uncertainty row.
- Matched image shapes and dimensions using intrinsic image ratios, plus control placement, the 960 px image-dialog limit, on-demand grid/bottom sheet, inline grid markers and legend spacing.
- Matched fixed footer geometry and its two-control submitted state, feedback text and separate repeat flag, quiet abandonment action, confirmation geometry and copy.
- Matched the yellow result hero, full-size left-aligned heading, score tiles, inline review action and separate navigation card; matched review introduction, pill badges, images and chosen/correct text blocks.
- Corrected native-link vertical text alignment and single-text-node shaping where the prototype's native buttons had subtly different raster output.

## Deliberately retained v1 differences

These are required by the approved product/API behavior and are not copied from prototype implementation:

1. **Accepted answer colors:** the prototype's checked-radio selector overrides its good/bad row backgrounds, leaving the selected submitted answer blue. The app explicitly keeps the documented green correct row/red incorrect chosen row, with textual correctness labels. Geometry is identical. This difference appears in the two feedback captures and behind the desktop question-grid overlay; the mobile grid itself is pixel-identical.
2. **Time and connection state:** the client timer is display-only. At zero the app disables fresh answers and waits/retries for the API's result, including an offline checking state. The under-two-minute treatment remains the documented soft yellow warning; version 13 uses a reddish warning. Neither prototype client-side scoring nor browser-stored deadlines/answers were imported.
3. **Persistence and scope:** only position/skip hints persist in session storage; responses, scores, expiry and ownership stay authoritative behind relative `/api/v1` requests. Unsubmitted selections are transient. Sign-in/topics remain explicitly deferred rather than copying fake auth or seeded progress. Image enlargement retains native focus management and error/retry views remain available.

There is therefore no claim that every prototype behavior or every pixel in every state was reproduced. The in-scope reference layouts are verified, with the above v1 differences retained. Safari/cross-browser rendering and widths other than those listed remain unverified against the reference; the existing 320×740 functional pass checks overflow and all 20 questions.

## Evidence and repeatable commands

Private captures remain local, outside the repository:

- `/private/tmp/pdr-parity/before`: original Home, menu and exam at both widths.
- `/private/tmp/pdr-parity/after`: the final 72 reference/local screenshots, paired images (`desktop-pair-*.png`, `mobile-pair-*.png`), `measurements.json`, `comparison.json` and `geometry-differences.json` and `pixel-differences.json`.
- `/private/tmp/pdr-parity/smoke`: refreshed functional-flow evidence, including offline expiry with 17 versus 18 correct.

The reference and paired Home, exam, feedback, grid, result, long-media and review screens were visually inspected. PNG comparisons additionally verified the identical pairs.

With authorized version 13 HTML and its car asset already saved to a local directory, start the reference server and the two app previews in separate terminals. Replace the example reference path with your local copy:

```sh
python3 -m http.server 5175 --bind 127.0.0.1 --directory "/path/to/local/reference"
npm --prefix frontend run dev:mock
PDR_MOCK_DURATION_SECONDS=5 npm --prefix frontend run dev:mock -- --port 5174 --bypass-lock
```

If Node cannot resolve `playwright`, set `PDR_PLAYWRIGHT_MODULE` to the absolute path of the Playwright module entry point in an existing installation. The scripts use Playwright's installed Chromium by default; set `PDR_CHROME_PATH` only to use a different local browser executable. The scripts do not require adding Playwright to this project's dependencies.

From the repository root:

```sh
node frontend/scripts/visual-reference.mjs
# Recheck saved geometry and PNG equality without repeating the flows:
node frontend/scripts/visual-reference.mjs --compare-only
PDR_SMOKE_SHORT_ORIGIN=http://127.0.0.1:5174 node frontend/scripts/browser-smoke.mjs
npm --prefix frontend run build
npm --prefix frontend test
npm --prefix frontend run check:production
git diff --check
```

Strict TypeScript/build, all 16 unit/contract tests, production mock exclusion, the 36-state visual comparison and the existing desktop/mobile/320 px functional checks pass. Functional coverage still includes retry/lost response, response locking, uncertainty, skip/grid, reload/resume, browser history, third mistake, review deduplication, abandonment/cancel, full pass and offline expiry/reconnect at 17/18 correct. Browser selectors follow the approved reference copy; no test scenario or assertion was removed. A pre-existing replay-test timing flake was corrected by injecting a fixed mock clock while preserving its exact replay assertions.

Only frontend presentation, synthetic development fixtures, test helpers and frontend documentation changed. Backend, API contract, Compose, CI, auth checkout and dependencies remain untouched. No push, PR, merge, Site write or deployment was performed.
