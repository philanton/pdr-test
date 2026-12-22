# Trainer architecture

**V1 architecture.** This is the implementation baseline for [issue #3](https://github.com/philanton/pdr-test/issues/3). See the [product design](product-design.md) for the UI and the [HTTP API](http-api.md) for the wire contract.

## Scope and components

PDR Test is a Ukrainian driving theory knowledge tester, without theory pages. The signed-out landing page offers a quick exam and suggests creating an account to track progress. V1 targets guest and authenticated exams plus authenticated Learn by topic. Guest delivery can ship first without redesigning exam ownership or the exam engine.

The frontend and Go backend build and deploy separately but share one browser origin per environment: `/` serves the web app; `/api` reaches Go. The browser owns navigation, unsubmitted selections and the countdown display. Go owns authorization, question selection, answer evaluation and exam state; PostgreSQL stores them. Identity, question bank, exams and practice are domain boundaries, not separate services. Follow the [Go standards](go-coding-standards.md), [dependency catalog](go-dependencies.md) and [release workflow](git-and-release-workflow.md); no new dependencies are selected here.

`internal/trainer` owns trainer operations, including loading/locking owned data, restoring validated domain state, applying rules and deciding what to save. `internal/app` composes trainer and authentication operations inside one transaction and passes transaction-bound storage handles; it does not assemble exam aggregates or decide trainer writes. `internal/postgres` implements trainer-owned storage interfaces, and HTTP maps commands and safe results. Trainer does not begin or commit transactions. See the [trainer service boundary](trainer-service.md) for the implemented operations and persistence contracts.

The implemented [application boundary](app-service.md) accepts one app-owned
storage dependency with pool-backed independent reads and one `WithinTx` callback
supplying a single transaction-bound store. Auth and trainer keep their own narrow
consumer interfaces. PostgreSQL owns transaction lifecycle; simple immutable
question reads do not open an explicit transaction.

The [HTTP transport](http-service.md) uses Gin routing and middleware over `net/http` and explicit safe
DTOs. Image reads use `/api/v1/images/{image_id}` with an immutable ID per version.
Trainer permits current-bank assets and historical assets referenced by exams
owned by the credential-proven guest/account; PostgreSQL supplies those metadata
and ownership reads through the same transaction-bound store. App opens the
S3-compatible AWS SDK v2 stream only after authorization commits. No caller bucket,
key or provider URL is accepted, and image responses are private/no-store with no
shared authorization cache. Runtime and seed/upload wiring remain separate work.

## Question bank

Use the prepared, locally available question, answer and image set associated with [HSC's official source](https://hsc.gov.ua/index/poslugi/vidacha-posvidchennya-vodiya/pitannya-ta-ispit-z-pdr/) dated **2025-10-29** (Order No. 225). No PDF parsing or automated sync in v1. Add future releases alongside older ones, never overwriting historical questions, options, solutions or assets. Activate a validated bank atomically once its assets are available; new exams use the active version and existing exams keep their original ticket. Practice history and progress reference the exact question version. In v1, guests and signed-in learners use the latest activated bank for new work, with no automatic progress carryover. A later Account setting can let signed-in learners select a supported edition for new exams, topic practice and progress views. Guests will continue to use the latest activated bank. Changing the setting will not switch an in-progress exam or rewrite history. No account preference or version-selection API is needed in v1.

Manual operator import is outside the public HTTP API. Validate topic/question/option positions, correct answer references, asset availability and enough eligible distinct questions before activation. The prepared 2025-10-29 export was checked locally: 2,332 questions across 65 source sections, four with a dotted subsection number. Map `N` to `topic_number` with no subtopic, and `N.M` to `topic_number = N` and `subtopic_number = M`. Use the one-based local question number for topic ordering. Each question has 2–5 ordered choices and exactly one correct position; the supplied correct text matched the choice at that position in every row. The largest section has 357 questions. There are 0–2 image references per question; all 1,166 distinct JPEG/PNG files referenced exist and are nonempty. The export does not provide diagram descriptions or populated explanations. These checks validate the local export structure, not editorial accuracy or permission to redistribute. Store question image bytes in object storage, outside the application build; PostgreSQL keeps references and metadata. Clients use stable, versioned same-origin application URLs, never provider-specific bucket URLs. Validate assets before activating a bank; old editions retain their referenced images. The storage provider and app URL pattern are implementation decisions. **Redistribution clearance is pending.** Keep official questions and images out of the public repository and trainer until reuse is confirmed; use synthetic fixtures for public development.

## Exam and practice behavior

The v1 rollout assumes exactly one live question-bank edition for both exams and Learn by topic. Before releasing a second edition, implement explicit learner edition selection; a release must not replace an in-flight exam ticket or silently switch a learner's topic practice. Edition switching and account preferences are outside the initial trainer implementation. Versioned question references and pinned exam tickets remain required.

An exam starts with **20 distinct random questions** from the active bank, saved in order in the same transaction that creates the exam. No pre-generated tickets or persisted selection policy in v1; changes to the selection logic go through an ADR. The server derives the deadline from `started_at + 20 minutes`. Refresh and resume never replace the ticket or extend time. The current question and skip markers are browser-local UI state, not part of the server exam record. A browser with no local state opens an active exam at the first unanswered slot in ticket order, using the server's submitted answers. Pin duration per exam before changing the constant if existing exams must keep their original deadline.

The learner can navigate and skip, optionally mark an answer unsure, and see the correct answer immediately after a successful submission. An exam answer locks on submission. Do not reveal solutions for unanswered questions. Unsure does not affect scoring.

| Exam event | Final result |
| --- | --- |
| Third wrong answer | Fail immediately |
| All 20 questions answered before expiry, with at most two mistakes | Pass |
| Deadline reached | Pass with at least 18 correct; otherwise fail. Skipped slots earn no points. |
| Learner explicitly abandons an active exam | Abandoned, retaining the number of correct answers; not a pass or fail |

One active exam per guest session or account. Start resumes it; to start over, abandon it and then start again. There is no separate restart operation. At or after the deadline, never accept a fresh answer or relabel an expired exam as abandoned. Answer/abandon transitions serialize on the exam; saves of the last answer and its resulting terminal state are atomic. A matching retry of an already committed answer returns its feedback and current authoritative exam state, even after termination; a changed answer or unsure flag conflicts.

Learn by topic opens individual questions, without topic rounds, saved in-round completion, or reset actions. Each intentional answer saves an append-only history entry and returns immediate feedback. An exact retry does not add history. Exam review includes wrong **or** unsure submissions from that exam, including correct-but-unsure answers. V1 exposes the latest available exam result and its review, plus current topic progress. Preserve earlier exam and practice records, including imported exams, but do not ship a separate history list or practice timeline.

For progress, choose the latest submitted answer across account-owned exams (including imported exams) and account-owned practice attempts, by exact question version. Use `submitted_at` with a stable ID tie-break for deterministic results; unanswered slots, drafts, skips and revisits do not count. If two writes to the same question must resolve in actual commit order rather than submission timestamp order, review ordering before implementation. Compute topic and overall counts as question counts in the active bank, not percentages averaged across topics. Keep the immutable catalog and per-account projection distinct. Initially fetch the latest states for an entire topic in one batched PostgreSQL lookup; add no shared cache or Redis for these per-account views in v1. The browser can keep the current topic’s status map in memory and revalidate on grid open; update after accepted submissions. Use a private, no-store response for per-account progress. The grid needs only IDs/positions and result categories, not option text or solutions.

## Authentication and ownership

Use Google sign-in and passwordless email sign-in with a one-time code entered in the originating browser. After successful ordinary sign-in, always show signed-in Home, regardless of entry point. Identity linking returns to Account. Do not accept caller-provided return URLs. Google issues an ID token for the backend to verify; PDR Test does not issue a JWT for either sign-in method. The app issues a random opaque token in a host-only cookie (`Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/`, no `Domain`), storing only the token digest in PostgreSQL. Use a persistent cookie for signed-in sessions, with the cookie and server-side expiry aligned to 30 days from sign-in. Closing the tab does not end the session; expiry, revocation, logout or clearing site data end access. There is no idle timeout or automatic renewal in v1. A later change may renew a still-valid session on return and let inactive sessions expire; it must not revive an already expired session. Logout revokes the current account session, clears the app cookie, and returns the UI to guest Home; it does not revoke all devices, delete progress or unlink identities. For browser writes, require the exact configured app origin (scheme, host and port) from `Origin`, falling back to the origin of `Referer` only if `Origin` is absent. Reject missing, opaque or mismatched origins. Do not derive the expected origin from an untrusted request header. The Google callback is an explicit cross-origin top-level GET exception: validate the one-time state bound to the originating browser in addition to the provider checks below. A link callback also requires the initiating account session. Ordinary GETs do not accept user mutations; a result read may materialize an expiry already determined by the server deadline.

For local development, use a distinct mock email sender with an ephemeral mailbox holding the latest unexpired delivered code per recipient. Never log codes or expose them in ordinary API responses. A private local test endpoint reads only this mailbox and never bypasses browser-bound verification. Startup must refuse the mock outside explicitly local mode. Only delivery is mocked; Compose uses PostgreSQL for authentication state. The production email transport is deferred. These decisions from [issue #13](https://github.com/philanton/pdr-test/issues/13) supersede the earlier process-log and in-memory-challenge approach. See the [auth service boundary](auth-service.md).

The implemented retrieval boundary is `internal/localtestserver`, compiled only
with the explicit `pdr_local` build tag and enabled only with local-mode opt-in.
It opens a separate numeric loopback listener for `GET /_local/email-code?email=…`;
the normal build always refuses to open it, even with local settings supplied.
The handler checks the actual local socket and loopback peer, cannot be mounted
on a different listener, and returns only the latest unexpired delivered code
with `Cache-Control: no-store`. It issues no authentication cookie and registers
no application routes. The public `/api/v1` router has no mailbox endpoint in
either build. Runtime #17 owns serving/shutdown; no frontend proxy or published
host port may expose this private listener. Verification still uses the normal
browser-bound challenge flow and real database state.

Both methods use short-lived, browser-bound pending state, with single-use verification. Email codes are valid for 10 minutes after issuance; allow resend after 60 seconds. A successful resend invalidates the previous code for that flow. Apply the same timing to sign-in and identity linking. Invalidate a code after five wrong guesses. Allow at most five issuances per normalized email in a rolling hour across browsers and purposes; serialize the budget check and issuance, and retain budget history independently of challenge consumption or invalidation. Commit failed-guess updates even when verification rejects. Google verifies the callback state, nonce, PKCE and ID token. Do not retain pending state as login history; retain only the challenge/budget state needed for cooldown and the rolling-hour limit. Use PostgreSQL for pending flows in all environments, including local Compose. Both flows distinguish ordinary sign-in from adding a method. For linking, store a link intent bound to the initiating authenticated account and session, and require that same live session when completing verification. Never turn a link callback into a sign-in to another account, silently merge by matching emails, or allow a revoked session to complete a link. Cancel or verification failure does not change the account.

V1 Account is add-only. Allow at most one email-code identity and one Google identity per account; verify the new method before attaching it. V1 has no separate contact email. Use the provider’s stable subject for Google identity lookup, not Google’s email. For email sign-in, use the normalized verified address as the subject. Display the verified address associated with each provider where available; display email is not an ownership key. Example: a Google-first learner adds a different, unused verified address. Either verified method now opens the same account, exams and progress. If the identity already belongs to a different account, reject the link without modifying either account. An exact same-account repeat can return the already-linked state.

On ordinary sign-in, first look up the verified provider and subject. If that identity is not linked, but its verified email matches an existing account's verified email, do not create an account, start a session, link the identity, or import guest exams. Ask the learner to sign in with their original method and add the new one from Account. Apply this in both directions. Check only after verification; an unverified provider email does not trigger the rule. A matching email is a duplicate-account signal, not authorization.

Use one `sessions` table. An anonymous session is created only when needed and is proven by the cookie, not by a client-supplied ID. Guest sessions expire exactly seven days after creation; account sessions expire exactly 30 days after sign-in. Both lifetimes are fixed, without runtime settings or automatic renewal. Expiry prevents access through the credential but does not delete stored history. On authentication, issue a fresh account session and retire the old guest credential. Do not turn an existing guest credential into an account credential. A signed-in exam belongs to the account, so another signed-in device can resume it; an anonymous exam belongs to the guest session that created it.

**Block sign-in while the browser has an active guest exam.** Check when sign-in starts and again before completing it, including across tabs. The learner must finish, reach the deadline or explicitly abandon the exam first. The gate depends on the effective deadline, not whether an expiry write has already run. It applies to that guest browser, not to sign-ins on other devices.

Current v1 import rule: only sign-in that creates a new account may claim all ended exams from the proven guest session in that browser. Signing in to an existing account does not import guest exams under the current rule; revisit only if explicitly approved. When importing, transfer ownership atomically with account creation and preserve ticket, answers and result. Never rely on a revoked guest cookie to authorize a later transfer. In v1, retain guest session records and their exam history; do not add a guest-history purge yet. This preserves the option to use suitable data for future statistics without committing to a specific reporting model. Retention does not extend the guest credential lifetime or allow an expired or revoked credential to access or import exams. Before adding statistics or a cleanup policy, decide which records or aggregates actually need to be retained and for how long; record a material change in an ADR. Account exams do not depend on historical sign-in session rows.

## PostgreSQL model

The diagram shows ownership and catalog relations; the field list covers the candidate tables. It is **not** a migration or a final API commitment.

```mermaid
erDiagram
    ACCOUNTS o|--o{ SESSIONS : authenticates
    ACCOUNTS ||--o{ ACCOUNT_IDENTITIES : has
    ACCOUNTS o|--o{ EXAMS : owns
    SESSIONS o|--o{ EXAMS : guest_owns
    QUESTION_BANK_VERSIONS ||--o{ QUESTION_TOPICS : contains
    QUESTION_TOPICS ||--o{ QUESTIONS : groups
    QUESTIONS ||--|{ QUESTION_ANSWER_OPTIONS : offers
    QUESTIONS ||--o| QUESTION_SOLUTIONS : has
    QUESTIONS ||--o{ QUESTION_IMAGES : illustrates
    QUESTION_BANK_VERSIONS ||--o{ EXAMS : pins
    EXAMS o|--|{ QUESTION_ANSWER_ATTEMPTS : orders
    QUESTIONS ||--o{ QUESTION_ANSWER_ATTEMPTS : records
    QUESTION_ANSWER_ATTEMPTS ||--o| LEARN_ITEMS : practice_owner_link
    ACCOUNTS ||--o{ LEARN_ITEMS : owns
```

Fields are required unless marked `?`. All times use `timestamptz`. Pending auth tables are shown in the field list, not the ownership diagram.

The current email/trainer subset is implemented by the embedded migration in
`internal/postgres`. See [PostgreSQL storage](postgres-storage.md) for migration
and disposable database commands, constraints and locking. Google pending flows
remain a candidate for the later provider implementation.

| Table | Fields | Rules |
| --- | --- | --- |
| `accounts` | `id uuid`, `created_at timestamptz` | PK. No account-level email used for identity lookup. |
| `account_identities` | `id uuid`, `account_id uuid`, `provider text`, `subject text`, `display_email text?`, `created_at timestamptz` | Account FK; unique `(provider, subject)` and unique `(account_id, provider)`. For email-code use the verified subject for display; for Google, copy a verified email if present and refresh it on a successful Google verification, without changing the subject. |
| `sessions` | `id uuid`, `account_id uuid?`, `token_digest bytea`, `created_at timestamptz`, `expires_at timestamptz`, `revoked_at timestamptz?` | Nullable account FK; unique digest; null account means guest. |
| `email_code_challenges` | `id uuid`, `email text`, `code_digest bytea`, `browser_binding_digest bytea`, `failed_attempts integer`, `created_at timestamptz`, `expires_at timestamptz`, `used_at timestamptz?`, `intent text`, `session_id uuid?` | Latest challenge per browser/purpose/session, including consumed state through expiry. Bind sign-in to its proven guest when present; linking requires its initiating account session. |
| `email_code_issuances` | `challenge_id uuid`, `email text`, `issued_at timestamptz` | Independent rolling-hour issuance history; replacing or consuming a challenge cannot refund its budget. |
| `google_sign_in_flows` | `id uuid`, `state_digest bytea`, `browser_binding_digest bytea`, `nonce_digest bytea`, `pkce_verifier_ciphertext bytea`, `created_at timestamptz`, `expires_at timestamptz`, `used_at timestamptz?`, `intent text`, `link_session_id uuid?` | Unique state digest, browser binding, expiry and atomic one-time use. Link intent requires the initiating account session; sign-in intent has no link session. |
| `question_bank_versions` | `id uuid`, `approved_on date`, `source_url text`, `imported_at timestamptz`, `is_active boolean` | Unique source date for this bank; at most one active version. |
| `question_topics` | `id uuid`, `bank_version_id uuid`, `topic_number integer`, `subtopic_number integer?`, `title text` | Bank FK; unique version and topic/subtopic pair, including when subtopic is null. |
| `questions` | `id uuid`, `topic_id uuid`, `position integer`, `prompt text` | Topic FK; unique position within topic. Derive bank through the topic. |
| `question_answer_options` | `question_id uuid`, `position integer`, `body text` | PK `(question_id, position)`; immutable source ordering. |
| `question_solutions` | `question_id uuid`, `correct_answer_position integer` | One solution per question; composite FK to that question's answer option. |
| `question_images` | `id uuid`, `question_id uuid`, `position integer`, `storage_key text`, `content_type text`, `content_digest bytea`, `alt_text text?` | Question FK; unique position within question. |
| `exams` | `id uuid`, `account_id uuid?`, `guest_session_id uuid?`, `bank_version_id uuid`, `started_at timestamptz`, `ended_at timestamptz?`, `score integer?`, `abandoned boolean` | Exactly one owner; guest FK refers only to a guest session. Separate partial unique indexes over account and guest owners for rows with no end timestamp. Score is null while active and 0–20 when finalized, including abandonment. Derive outcome from score and abandonment, not a separate outcome or end-reason column. |
| `question_answer_attempts` | `id uuid`, `question_id uuid`, `exam_id uuid?`, `exam_position integer?`, `answer_position integer?`, `unsure boolean?`, `submitted_at timestamptz?` | Exam ID and exam position are both present or both absent. Exam slots unique by both position and question within an exam; 20 slots in the pinned bank are inserted at creation. Answer, unsure and submission time are all null for unanswered exam slots, otherwise all present. Composite FK checks that the answer position belongs to the question. |
| `learn_items` | `attempt_id uuid`, `account_id uuid` | Attempt ID is PK/FK. Links the account to exactly one completed non-exam attempt. Insert link and answer in the same transaction. |

For exam answers, populate the three answer fields on the existing slot exactly once. The slot ID identifies the target and a retry of its committed payload, so there is no separate `exam_items` or `submission_id` column. For practice, a fresh UUID identifies each intentional submission; the same UUID, owner and payload identify a retry. Filter to submitted rows for counts and review. Write transactions must enforce ownership, exam-slot consistency with the pinned bank, and one owner link per practice attempt.

## UI data and transport

See the [HTTP API](http-api.md) for named request and response shapes, errors, ownership checks and route examples. Start and resume return the ordered exam ticket, counters and accepted feedback. Answer writes return saved feedback and the current exam summary, including the terminal result when applicable. The topic index needs aggregate counts; by contrast, the practice grid needs only ordered question IDs/positions and latest result states. Question detail for practice must not return a previous choice or solution. The authenticated Account view reads verified methods and links a new one only through explicit verification.

An exam reason for the UI does not require another persisted column. Explicit abandonment derives from `abandoned`; terminal mistakes and completion derive from submitted answers. For deadline, use the effective deadline as the end time when expiry wins, including when it is recognized lazily. Check deadline before accepting a new answer/abandon request. Preserve the priority of the third mistake over completion when both would be reached on the same accepted answer.

## Persisting exam expiry

In v1, the Go service sweeps every 30 seconds. Use a partial index on `started_at` for rows with `ended_at IS NULL`, and process due exams in bounded batches (`started_at <= database time - 20 minutes`). Replicas claim rows with `FOR UPDATE SKIP LOCKED`. Under the exam row lock, recheck that the exam is still due and unfinished, count correct committed answers, and persist `ended_at = started_at + 20 minutes` and the score in one transaction. The exam passes at 18 or more correct answers. Already finalized exams are not changed.

The sweep updates the stored result; it does not enforce the timer. API requests check the effective deadline even if the sweep is delayed. A result read can finalize on demand, and starting another exam first finalizes the owner's overdue exam in the same transaction before inserting the new one. Finalization shares the same serialization as answer and abandon operations. A fresh answer is rejected at or after the deadline; a matching retry still returns its saved feedback. The sweep can move to a separate worker later without changing these rules; no broker is required in v1.

## Implementation follow-ups and deferred features

1. **Import and publication follow-up:** The prepared bank was checked against this schema. Implement importer validation and test invalid inputs before activation. Redistribution clearance remains separate. Cross-version matching is not needed for v1 or for a future edition picker.
2. **Auth hardening and retention:** Cleanup for expired sign-in sessions and guest-history retention remain deferred as described above. Challenge limits and the fixed seven-day guest / 30-day account credential lifetimes are approved in issue #13. No auto-merge or provider disconnect in v1.
3. **Deferred history design:** Revisit older exam browsing, a practice timeline or separate practice review, and presentation of earlier-bank progress when designing a history feature; none is required in v1.
4. **HTTP and delivery:** Verify the response contract with handler and frontend integration tests. Production email transport is deferred; local development uses the mock sender described above. Full Ukrainian descriptions for question diagrams are also deferred from v1, so some image-based questions may not be independently answerable with a screen reader. Preserve useful, reviewed source descriptions when available; do not invent a description or disclose the solution.

Use an ADR to record material changes to this baseline (for example, replacing random question selection), and update the affected documents together.
