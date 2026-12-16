# Trainer architecture

**Status: draft for [issue #3](https://github.com/philanton/pdr-test/issues/3).** This captures the current decisions and a proposed database and API. Next, validate the user journeys in Figma ([issue #4](https://github.com/philanton/pdr-test/issues/4)), then revise the model and finish the HTTP contracts. Keep issue #3 open until the database model, HTTP requests and responses, and authentication flows are documented and reviewed together.

## Scope and components

PDR Test is a Ukrainian driving theory knowledge tester, without theory pages. The signed-out landing page offers a quick exam and suggests creating an account to track progress. V1 targets guest and authenticated exams plus authenticated Learn by topic. Guest delivery can ship first without redesigning exam ownership or the exam engine.

The frontend and Go backend build and deploy separately but share one browser origin per environment: `/` serves the web app; `/api` reaches Go. The browser owns navigation, unsubmitted selections and the countdown display. Go owns authorization, question selection, answer evaluation and exam state; PostgreSQL stores them. Identity, question bank, exams and practice are domain boundaries, not separate services. Follow the [Go standards](go-coding-standards.md), [dependency catalog](go-dependencies.md) and [release workflow](git-and-release-workflow.md); no new dependencies are selected here.

## Question bank

Use the prepared, locally available question, answer and image set associated with [HSC's official source](https://hsc.gov.ua/index/poslugi/vidacha-posvidchennya-vodiya/pitannya-ta-ispit-z-pdr/) dated **2025-10-29** (Order No. 225). No PDF parsing or automated sync in v1. Add future releases alongside older ones, never overwriting historical questions, options, solutions or assets. Activate a validated bank atomically once its assets are available; new exams use the active version and existing exams keep their original ticket. Practice history references the exact question version. Cross-version progress matching is open.

Manual operator import is outside the public HTTP API. Validate topic/question/option positions, correct answer references, asset availability and enough eligible distinct questions before activation. Confirm taxonomy and single-choice assumptions against the prepared bank. **Redistribution clearance is pending.** Keep official questions and images out of the public repository and trainer until reuse is confirmed; use synthetic fixtures for public development.

## Exam and practice behavior

An exam starts with **20 distinct random questions** from the active bank, saved in order in the same transaction that creates the exam. No pre-generated tickets or persisted selection policy in v1; changes to the selection logic go through an ADR. The server derives the deadline from `started_at + 20 minutes`. Refresh and resume never replace the ticket or extend time. Pin duration per exam before changing the constant if existing exams must keep their original deadline.

The learner can navigate and skip, optionally mark an answer unsure, and see the correct answer immediately after a successful submission. An exam answer locks on submission. Do not reveal solutions for unanswered questions. Unsure does not affect scoring.

| Exam event | Final result |
| --- | --- |
| Third wrong answer | Fail immediately |
| All 20 questions answered before expiry, with at most two mistakes | Pass |
| Deadline reached | Pass with at least 18 correct; otherwise fail. Skipped slots earn no points. |
| Learner explicitly abandons an active exam | Abandoned, retaining the number of correct answers; not a pass or fail |

One active exam per guest session or account. Start resumes it; to start over, abandon it and then start again. There is no separate restart operation. At or after the deadline, never accept a fresh answer or relabel an expired exam as abandoned. Answer/abandon transitions serialize on the exam; saves of the last answer and its resulting terminal state are atomic. A matching retry of an already committed answer returns its feedback and current authoritative exam state, even after termination; a changed answer or unsure flag conflicts.

**Open question: How do we update the exam data when exam becomes expired?** The rules above are fixed, but when and how the expiration is persisted is intentionally undecided.

Learn by topic opens individual questions, without topic rounds, saved in-round completion, or reset actions. Each intentional answer saves an append-only history entry and returns feedback. Retrying the same submission must not add history. Review includes wrong **or** unsure answers, including correct-but-unsure answers. How to surface topic history, progress, and repeat attempts belongs in Figma; do not assume a particular aggregation or resumption UI.

## Authentication and ownership

Use Google sign-in and passwordless email sign-in with a one-time code entered in the originating browser. Google issues an ID token for the backend to verify; PDR Test does not issue a JWT for either sign-in method. The app issues a random opaque token in a Secure, HttpOnly cookie, storing only the token digest in PostgreSQL. A browser can keep the cookie across tab closures; expiry, revocation, logout or clearing site data end access. Exact cookie lifetime, SameSite policy, CSRF controls and logout contract still need review.

Both methods use short-lived, browser-bound pending state, with single-use verification. Email verification also limits code requests and incorrect guesses; Google verifies the callback state, nonce, PKCE and ID token. Do not retain pending state as login history after it is consumed or expires. PostgreSQL is the proposed deployed store so a different replica can complete a flow; local single-process development can use memory. Account linking is open: do not silently merge unlinked identities based on a matching email.

Use one `sessions` table. An anonymous session is created only when needed and is proven by the cookie, not by a client-supplied ID. On authentication, issue a fresh account session and retire the old guest credential. Do not turn an existing guest credential into an account credential. A signed-in exam belongs to the account, so another signed-in device can resume it; an anonymous exam belongs to the guest session that created it.

**Block sign-in while the browser has an active guest exam.** Check when sign-in starts and again before completing it, including across tabs. The learner must finish, reach the deadline or explicitly abandon the exam first. The gate depends on the effective deadline, not whether an expiry write has already run. It applies to that guest browser, not to sign-ins on other devices.

Current v1 import rule: only sign-in that creates a new account may claim all ended exams from the proven guest session in that browser. Signing in to an existing account does not import guest exams under the current rule; revisit only if explicitly approved. When importing, transfer ownership atomically with account creation and preserve ticket, answers and result. Never rely on a revoked guest cookie to authorize a later transfer. Session retention is open: account exams do not require old account session rows; an owner row for unclaimed guest exams must remain while those exams reference it.

## Proposed PostgreSQL model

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

| Table | Proposed fields | Rules |
| --- | --- | --- |
| `accounts` | `id uuid`, `email text`, `created_at timestamptz` | PK; normalized verified email unique. |
| `account_identities` | `id uuid`, `account_id uuid`, `provider text`, `subject text`, `created_at timestamptz` | Account FK; unique `(provider, subject)`. |
| `sessions` | `id uuid`, `account_id uuid?`, `token_digest bytea`, `created_at timestamptz`, `expires_at timestamptz`, `revoked_at timestamptz?` | Nullable account FK; unique digest; null account means guest. |
| `email_code_challenges` | `id uuid`, `email text`, `code_digest bytea`, `browser_binding_digest bytea`, `failed_attempts integer`, `created_at timestamptz`, `expires_at timestamptz`, `used_at timestamptz?` | Keyed code digest, browser binding, expiry and atomic one-time use. |
| `google_sign_in_flows` | `id uuid`, `state_digest bytea`, `browser_binding_digest bytea`, `nonce_digest bytea`, `pkce_verifier_ciphertext bytea`, `created_at timestamptz`, `expires_at timestamptz`, `used_at timestamptz?` | Unique state digest, browser binding, expiry and atomic one-time use. |
| `question_bank_versions` | `id uuid`, `approved_on date`, `source_url text`, `imported_at timestamptz`, `is_active boolean` | Unique source date for this bank; at most one active version. |
| `question_topics` | `id uuid`, `bank_version_id uuid`, `topic_number integer`, `subtopic_number integer?`, `title text` | Bank FK; unique version and topic/subtopic pair, including when subtopic is null. |
| `questions` | `id uuid`, `topic_id uuid`, `position integer`, `prompt text` | Topic FK; unique position within topic. Derive bank through the topic. |
| `question_answer_options` | `question_id uuid`, `position integer`, `body text` | PK `(question_id, position)`; immutable source ordering. |
| `question_solutions` | `question_id uuid`, `correct_answer_position integer` | One solution per question; composite FK to that question's answer option. |
| `question_images` | `id uuid`, `question_id uuid`, `position integer`, `storage_key text`, `content_type text`, `content_digest bytea` | Question FK; unique position within question. |
| `exams` | `id uuid`, `account_id uuid?`, `guest_session_id uuid?`, `bank_version_id uuid`, `started_at timestamptz`, `ended_at timestamptz?`, `score integer?`, `abandoned boolean` | Exactly one owner; guest FK refers only to a guest session. Separate partial unique indexes over account and guest owners for rows with no end timestamp. Score is null while active and 0–20 when finalized, including abandonment. Derive outcome from score and abandonment, not a separate outcome or end-reason column. |
| `question_answer_attempts` | `id uuid`, `question_id uuid`, `exam_id uuid?`, `exam_position integer?`, `answer_position integer?`, `unsure boolean?`, `submitted_at timestamptz?` | Exam ID and exam position are both present or both absent. Exam slots unique by both position and question within an exam; 20 slots in the pinned bank are inserted at creation. Answer, unsure and submission time are all null for unanswered exam slots, otherwise all present. Composite FK checks that the answer position belongs to the question. |
| `learn_items` | `attempt_id uuid`, `account_id uuid` | Attempt ID is PK/FK. Links the account to exactly one completed non-exam attempt. Insert link and answer in the same transaction. |

For exam answers, populate the three answer fields on the existing slot exactly once. The slot ID identifies the target and a retry of its committed payload, so there is no separate `exam_items` or `submission_id` column. For practice, a fresh UUID identifies each intentional submission; the same UUID, owner and payload identify a retry. Filter to submitted rows for counts and review. Write transactions must enforce ownership, exam-slot consistency with the pinned bank, and one owner link per practice attempt.

## HTTP surface to validate in Figma

These are working routes under `/api/v1`, not a finalized contract. Every private resource is checked against the current session principal. Requests cannot set authoritative owners, scores, questions or deadlines. Return question text, choices and allowed assets without correct answers until a submission is accepted.

| Operation | Working request and response |
| --- | --- |
| `GET /session` | Current guest/account/signed-out state. |
| `POST /exams` | No ticket or owner from the browser. Create a guest session if needed; return 201 for new exam or 200 for resumed exam, with ordered slots, deadline and server time. |
| `GET /exams/{id}` | Owned exam state, progress, submitted feedback and result when ended. |
| `PUT /exams/{id}/answers/{attempt_id}` | `{answer_position, unsure}`; return saved feedback and current exam state. Matching retries succeed; changed locked answers and fresh late/terminal answers conflict. |
| `POST /exams/{id}/abandon` | Abandon an owned active exam and return its result. Start separately to get a new exam. |
| `GET /topics`, `GET /topics/{id}/questions` | Signed-in topic navigation and questions without solutions. Exact pagination and detail shape depend on the screens. |
| `POST /practice/answers` | `{id, question_id, answer_position, unsure}`; return saved feedback. Same ID with a changed payload conflicts. |
| `GET /me/exams`, `GET /me/answers` | Owned history and review; filters and presentation depend on Figma. |
| `POST /auth/email/code`, `POST /auth/email/verify` | Request a code and verify the pending challenge. Successful verification issues an account cookie. |
| `GET /auth/google/start`, `GET /auth/google/callback` | Begin verified redirect flow and complete it with an account cookie. |
| `POST /auth/logout` | Revoke the authenticated session and clear its cookie. |

Specify exact fields, status codes, validation hints, safe authentication errors, pagination, replay behavior, asset delivery, and error bodies after reviewing the flows. Failed submissions do not reveal the answer. Missing and inaccessible private resources should be indistinguishable.

## Next review: Figma

Start with low-fidelity flows, then use them to check what each screen reads and what each action writes:

1. Guest landing → start/resume exam → navigate, skip, answer and mark unsure → automatic result or abandon → wrong/unsure review.
2. Sign-in blocked during the exam → Google or email code after it ends → guest history displayed for a newly created account.
3. Signed-in exam across devices, history and review.
4. Learn by topic → answer and see feedback → intentionally answer again → see history/review.

Revisit the database fields, indexes, full HTTP request/response examples and auth flows after Figma. Document significant accepted changes, including future question-selection logic, in ADRs. No implementation, migration, issue closure or release is implied by this draft.
