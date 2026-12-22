# PDR Test HTTP API

**V1 HTTP contract.** All routes are relative to `/api/v1` on the app origin. This contract supports the [product design](product-design.md); it does not define a framework or email provider. Field names below are JSON snake_case. UUIDs are strings, positions are one-based, timestamps are UTC RFC 3339, and nullable keys are present as `null` unless noted. IDs are opaque to the browser. Private responses use `Cache-Control: private, no-store`.

## Shared shapes

| Shape | JSON fields |
| --- | --- |
| `Image` | `id`, `url` (same-origin URL), `alt` (reviewed Ukrainian description, or `null` when unavailable in v1). |
| `Question` | `id`, `position` (in topic), `prompt`, `options: [{position, text}]`, `images: Image[]`. No correctness metadata. |
| `Feedback` | `answer_position`, `correct_answer_position`, `correct` (boolean), `unsure` (boolean), `submitted_at`. |
| `ExamSlot` | `attempt_id`, `position` (in exam), `question: Question`, `feedback` (`Feedback` or `null`). Its ID is also the exam answer retry correlation key. |
| `ExamSummary` | `id`, `state` (`active`, `passed`, `failed`, `abandoned`), `started_at`, `deadline_at`, `ended_at`, `server_time`, `total_questions`, `answered_count`, `correct_count`, `wrong_count`, `score` (null until terminal), `end_reason` (null while active; otherwise `complete`, `third_mistake`, `expired`, or `abandoned`). Server derives deadline and reason rather than exposing how they were persisted. |
| `Exam` | All `ExamSummary` fields plus `slots: ExamSlot[]`. |
| `Progress` | `correct`, `correct_unsure`, `wrong_unsure`, `wrong`, `unanswered`, `total` (all integer question counts). |
| `LatestResult` | One of `correct`, `correct_unsure`, `wrong_unsure`, `wrong`, `unanswered`. This never contains an answer choice. |
| `Identity` | `provider` (`email` or `google`), `display_email` (nullable). Never return provider subjects, credential material or token data. |
| `Session` | `kind` (`signed_out`, `guest`, `account`), `active_exam_id`, `last_ended_exam_id` (each nullable); IDs belong only to the current owner. |
| `Error` | `{"message":"…","fields":{"field_name":"…"}}` for input errors. `fields` may be omitted; use actionable English validation hints. Do not require a universal public error code in v1. |

The browser sends no owner, result, question list or end time. Answers accept position within the stored question; reject positions outside that question. Do not expose a correct choice, correctness flag, or solution in unsubmitted slots, topic details, or grid responses. Codes and API examples are illustrative, not production secrets.

## Session and exams

Guest credentials expire seven days after creation; account credentials expire
30 days after sign-in. These are fixed lifetimes without runtime settings or
automatic renewal. Expiry ends credential access and does not delete history.

| Method and route | Request | Success |
| --- | --- | --- |
| `GET /session` | No body. Does not create a guest session. | **200** `Session`. |
| `POST /exams` | Empty body. | **201** new or **200** resumed, `Exam`. Set the opaque guest cookie only when a new guest session is needed. |
| `GET /exams/{exam_id}` | No body. | **200** `Exam` with accepted feedback and effective terminal state, even if expiry persistence is deferred. |
| `PUT /exams/{exam_id}/answers/{attempt_id}` | `{"answer_position":2,"unsure":true}` | **200** `{"feedback":Feedback,"exam":ExamSummary}`. First submission and matching retries use the same shape, with no ticket included. |
| `POST /exams/{exam_id}/abandon` | Empty body. | **200** `Exam` if abandoned, including a retry of that abandonment. |
| `GET /exams/{exam_id}/review` | No body. Only terminal exams. | **200** `{"exam_id":uuid,"items":[{"position":int,"question":Question,"feedback":Feedback}]}`. Filter submitted wrong/unsure slots, deduplicate and preserve exam order. |

When the client countdown reaches zero, stop sending new answers and fetch `GET /exams/{exam_id}` to obtain the authoritative result. Retry that read after reconnect if needed; no manual final-submit request is required. The countdown is an estimate: if the server still reports `active`, realign it using `server_time` and `deadline_at` rather than inventing a terminal result.

Example after an accepted answer: `{"answer_position":2,"correct_answer_position":3,"correct":false,"unsure":true,"submitted_at":"2026-12-16T12:00:00Z"}`. The slot is now locked. Merge the feedback into the slot identified by the request and update the displayed counters and outcome from the summary. Fetch the full `Exam` on refresh or resume. Repeating the same request after a lost response returns saved feedback, even after the exam ends. Reusing that slot with a different choice/unsure flag, writing a fresh answer at or after deadline, abandoning a differently terminated exam or requesting review while active returns **409**. For a terminal answer conflict, attach current `exam: ExamSummary` to the error for immediate transition to Result, or fetch it again if the request failed without an exam body. Missing/unowned exam or a slot outside that exam returns **404**.

## Topics and practice

| Method and route | Request | Success |
| --- | --- | --- |
| `GET /topics` | Account session; active bank. | **200** `{"bank_version_id":uuid,"progress":Progress,"topics":[{"id":uuid,"title":string,"topic_number":int,"subtopic_number":int,"progress":Progress}]}`. `subtopic_number` may be `null`. Sort by published topic/subtopic order. |
| `GET /topics/{topic_id}/questions` | Account session. Fetch on topic open and revalidate when the grid opens. | **200** `{"topic_id":uuid,"progress":Progress,"questions":[{"id":uuid,"position":int,"latest_result":LatestResult}]}`. Ordered manifest only, including unanswered questions. On topic entry, open the first `unanswered` item in order, or the first item if all have a result. Fetch its detail separately; an empty manifest opens the empty-topic state. |
| `GET /topics/{topic_id}/questions/{question_id}` | Account session; question must belong to requested topic. | **200** `{"question":Question,"latest_result":LatestResult}`. No previous choice or correct choice. |
| `POST /practice/answers` | Account session and `{"id":uuid,"question_id":uuid,"answer_position":2,"unsure":false}`. | **201** new or **200** exact replay, `{"id":uuid,"feedback":Feedback,"latest_result":LatestResult,"topic_progress":Progress,"overall_progress":Progress}`. |

For practice the client generates a new UUID only for an intentional submission and reuses it on network retry. Feedback belongs to that submission; the latest result and aggregates reflect current state, even on replay after a newer answer. A changed replay returns **409**, an inaccessible ID **404**. A grid of 100+ questions is one compact status payload; do not fetch individual statuses one by one. V1 returns the compact grid in one response per topic without pagination. Revisit only if larger editions or measurements justify it. Do not add full exam or practice history list endpoints in v1. The latest available exam result, its review, and topic progress remain in scope.

## Authentication and Account

Ordinary sign-in starts only if there is no active guest exam for the browser. Verify this again on completion and never import guest exams by accepting an owner ID from the client. Linking requires a live account session throughout and stays in that account. Pending flow state is short lived and bound to the initiating browser; never include a code in an ordinary response or log a code. The explicitly local mock sender retains delivered codes in an ephemeral mailbox, accessible only through a private local test endpoint; it does not bypass verification. See [issue #13](https://github.com/philanton/pdr-test/issues/13) and the [auth service boundary](auth-service.md). All ordinary browser writes require the exact configured app origin via `Origin`, or via `Referer` only if `Origin` is absent. Missing or untrusted origins are rejected with **403**. This includes guest exam creation, sign-in POSTs, linking, and logout. Google’s top-level GET callback is the exception: verify one-time state bound to the originating browser, and the initiating live session for linking. See the [architecture](architecture.md) for cookie settings. Use only fixed internal destinations after verification: signed-in Home on ordinary sign-in, Account on identity linking, and a safe sign-in or blocked state on ordinary sign-in failure. Do not accept a return URL.

For ordinary sign-in, an exact verified provider/subject match takes precedence. If an unlinked identity's verified email matches an existing account, do not create a duplicate or link automatically. After verification, email sign-in returns **409** with guidance to use the original method and add the new one in Account; Google returns to the fixed safe sign-in view with the same guidance. Do not create a session or import guest exams on this path. Code requests and other pre-verification steps must not reveal the match.

| Method and route | Request | Success |
| --- | --- | --- |
| `POST /auth/email/code` | `{"email":"learner@example.com"}` | **202** `{"challenge_id":uuid,"resend_after_seconds":int}`. Codes expire after 10 minutes. `resend_after_seconds` starts at 60. A successful resend starts a new challenge and invalidates the previous one for that flow; tell the learner to use the newest code. Do not disclose whether the email already has an account. |
| `POST /auth/email/verify` | `{"challenge_id":uuid,"code":"012345"}` (code is a string). | **200** `Session` with kind `account` and a fresh session cookie; retire the guest credential and have the client navigate to signed-in Home. Import eligible ended guest exams only on account creation. |
| `GET /auth/google/start` | Browser navigation; no arbitrary return URL. | **303** to Google. Save browser-bound state/nonce/PKCE material. Active guest exam redirects to the blocked sign-in view. |
| `GET /auth/google/callback` | Provider `code` and `state` or provider error for cancellation/failure. | **303** to signed-in Home; issue a fresh cookie after successful verification. Otherwise redirect to a safe sign-in/blocked state. No provider tokens in the redirect. |
| `GET /me/identities` | Account session. | **200** `{"identities":Identity[]}`. Unlinked methods are absent; the UI renders both rows. |
| `POST /me/identities/email/code` | Account session plus `{"email":"other@example.com"}`. | **202** `{"challenge_id":uuid,"resend_after_seconds":int}`. Bind to the current authenticated session and link intent. Use the same 10-minute expiry and 60-second resend cooldown as sign-in. |
| `POST /me/identities/email/verify` | Account session plus `{"challenge_id":uuid,"code":"012345"}`. | **200** `{"identities":Identity[]}`. Add the verified email method without migrating data or treating it as a sign-in. |
| `POST /me/identities/google/start` | Account session, empty body, CSRF-protected browser form navigation. | **303** to Google with link-specific state. |
| `GET /auth/google/callback` (link intent) | Provider code/state; require the original account session and distinct link state. | **303** to Account with confirmation or a safe error. Leave both accounts unchanged on conflict. Never treat the same callback as ordinary sign-in. |
| `POST /auth/logout` | Current session, empty body. | **204** no body; revoke only the authenticated session represented by the incoming cookie and clear that cookie. Safe to repeat. Browser returns to guest Home and drops cached private UI state. |

**400** for malformed data or invalid/expired challenge, **401** if a signed-in route has no valid account session, **403** for an origin/CSRF violation, **404** for missing or inaccessible private resources, **409** for state/replay/link conflicts (including active guest exam for JSON sign-in endpoints), **429** for request/verification limits (include `Retry-After` when appropriate), **500** for unexpected failure and **503** for temporary unavailability. Redirect endpoints send safe internal outcome states rather than raw provider messages. Identity conflicts should use a generic “could not add this sign-in method” message that does not identify another account.

`GET /images/{image_id}` returns the authorized PNG/JPEG stream through the same
origin. Each image version has its own immutable UUID, used in Question image
URLs as `/api/v1/images/{image_id}`. Current-bank images are accessible without an
account. Historical images require a live guest/account credential whose owner
has an exam referencing that image's question; an unrelated, expired or revoked
credential grants no historical access. Unknown or inaccessible images return
404 without exposing storage keys. Responses use `Cache-Control: private, no-store`
and no shared authorization cache. The AWS SDK v2 S3-compatible adapter reads only
catalog-selected keys; callers cannot select a bucket, key or provider URL. There
is no public operator-import endpoint in v1.

API error `message` and `fields` values are English diagnostics, not UI copy. The
frontend maps HTTP status, endpoint, field names and the existing `exam` summary
to Ukrainian text, with a safe generic fallback. English wording is not a stable
discriminator. No new error code or response discriminator is introduced.
