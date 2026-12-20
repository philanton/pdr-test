# Trainer service boundary

`internal/trainer.Service` is the entry point for application code. It owns loading and locking trainer data, validating and restoring domain snapshots, applying the pure rules, saving changed answers and terminal fields, and returning safe results. The pure exam and progress functions remain independently testable.

The application authenticates the caller, opens a transaction, and supplies trainer storage bound to that transaction. It can invoke other domains with their handles bound to the same transaction. On an error it rolls back; on success it commits before returning accepted feedback to HTTP. Trainer neither begins nor commits a transaction. An error after a storage write still requires rollback. Real database guarantees, isolation, and lock implementations belong to the PostgreSQL adapter and its integration tests.

For example, inside an application-owned transaction:

```go
result, err := trainerService.SubmitExamAnswer(ctx, trainerStore, trainer.SubmitExamAnswerCommand{
    ExamCommand: trainer.ExamCommand{Owner: owner, ExamID: examID},
    AttemptID: attemptID,
    AnswerPosition: answerPosition,
    Unsure: unsure,
})
```

The application does not load or construct an `Exam`, call its pure transition itself, or decide whether an answer/result needs writing.

## Operations

| Service method | Trainer responsibility |
| --- | --- |
| `StartExam` | Lock the owner and any unfinished exam. Resume its saved ticket, or finalize overdue expiry and create a new random ticket from the live bank in the supplied transaction. Return whether creation occurred. |
| `GetExam` | Lock and restore the owned exam, sample fresh time, materialize effective expiry when necessary, and return the ordered ticket and accepted feedback. |
| `SubmitExamAnswer` | Lock and restore the owned exam, then sample time. Apply the answer, save a changed answer and any resulting terminal state together, and return feedback/current summary. |
| `AbandonExam` | Lock and restore, then sample time. Save abandonment only while active. A matching abandonment retry returns the original result without a write. |
| `ReviewExam` | Require an effectively terminal exam, materialize overdue expiry when needed, and return submitted wrong-or-unsure answers once each in ticket order. |
| `ExamStatus` | Return the effective active exam and latest available ended result for session/Home and the application’s active-exam gate. Finalize overdue expiry before finding the latest ended result. |
| `SubmitPracticeAnswer` | Lock the submission ID, distinguish intentional submissions from retries, evaluate/save a new attempt plus owner link, and return its feedback with current latest result and topic/overall counts. |
| `Topics` | Read the live catalog and batched account history; return ordered topics and question-count aggregates. |
| `TopicQuestions` | Read one batch of submitted results for the topic; return its ordered compact manifest and counts, including unanswered questions. |
| `TopicQuestion` | Return question content and its latest-result category, without the old selection or a solution. |
| `Question` | Return immutable question content without a solution, using a pool-backed read without an explicit transaction. |
| `FinishGuestSignIn` | Recheck effective guest status under the shared guest session lock; finalize overdue expiry and transfer ended exams only when app supplies a newly created account ID. |
| `ExpireExams` | Claim one bounded batch through storage, recheck effective expiry and save terminal results in the supplied transaction. |

V1 assumes one live bank edition. Versioned references/history and pinned exam tickets are retained, but no switching, cross-edition retry/progress policy, or account edition setting is implemented. Explicit edition selection must precede a second live edition.

## Storage contracts

The consumer-owned interfaces are `ExamStore`, `ExamStartStore`, `ExamStatusStore`, `ProgressStore`, and `PracticeStore`. Each operation receives only the interface it consumes. They contain no SQL, database driver, or transaction management API. Adapters own SQL rows and translate them into trainer values.

`QuestionStore`, `GuestImportStore` and `ExpiryStore` add the narrow immutable
read, guest transfer and batch claim operations used by app. For guest owners,
`LockOwner` shares auth's session-row lock and retains it through commit, including
after rotation writes revocation. See the [app service boundary](app-service.md)
for transaction outcomes and post-commit side effects.

- `LockExam` enforces ownership and keeps the exam row locked until the application ends its transaction. Missing/inaccessible resources return `ErrNotFound`.
- `LockOwner` serializes start/resume and status operations even when there is no unfinished exam. `LockActiveExam` also locks a returned exam. This supports the one-active-exam invariant without requiring a new database column.
- `Now` supplies fresh authoritative time when invoked, never a cached transaction-start timestamp. Exam services call it only after obtaining the relevant locks. No domain code calls the wall clock or sleeps.
- `SaveExam` receives an `ExamChange` describing an optional accepted answer and optional terminal fields. A final answer and its end state are included in the same call and transaction. The adapter does not decide the exam outcome.
- `InsertExam` writes the exam and 20 fixed, ordered slots. Construct the trainer with `trainer.NewService()`. It supplies UUIDv4 IDs for the exam and attempts, and uniform random draws for the ticket, without external dependencies or caller configuration.
- `LockPractice` serializes the ID even if it is unused. A nil snapshot means a new ID; an inaccessible/reserved ID returns `ErrNotFound`. The adapter must distinguish IDs already reserved by exam slots as well as another account’s practice attempts. `InsertPractice` writes the answer and ownership link in the supplied transaction.
- `SubmittedAnswers` supplies submitted account-owned exam answers (including active and imported exams) and practice answers for the bank, optionally limited to an entire topic. It can return all such submissions or only each question’s latest row using submission timestamp and lexicographically greatest ID. Never return unanswered slots, drafts or guest-owned history. Progress reads use a batch, not a query per question.

Snapshots use only the [documented persisted state](architecture.md#postgresql-model): exam identity/owner/bank/start, optional end time/score/abandonment, and ordered attempt IDs with optional answer/unsure/submission time. A single optional `Answer` represents the three nullable submission fields; adapters reject partial tuples. Feedback is reconstructed against the immutable solution, not stored in new columns. Outcome and end reason are derived, not persisted.

Restoration rejects inconsistent state, including duplicate slots/questions, a different pinned bank, invalid option references or timestamps, mismatched scores, and terminal answers without an atomically saved result. `ErrInvalidState` identifies invalid storage data separately from invalid caller input.

## Replays and safe results

An exact exam-answer replay returns the original feedback and current effective summary, including after expiry, completion, the third mistake, or abandonment. It does not rewrite an answer or lazily persist expiry. A changed replay or a fresh submission at/after the deadline conflicts without writes. `ExamConflict` carries the current summary and unwraps to `ErrConflict`; HTTP chooses its response mapping. Result/status/review reads and starting another exam can persist overdue expiry instead.

Practice retries do not append history or replace their original feedback. Latest-result/progress values are computed from current history, so replaying an older practice answer does not overwrite a later exam or practice result. New visits and unanswered slots contribute no submission and cannot erase progress.

Storage-boundary `QuestionData`, `ExamSnapshot`, and the pure `Exam` are internal server values containing answer keys. App/HTTP use service results such as `ExamView`, `ExamAnswerResult`, `ReviewView`, and `PracticeAnswerResult`. `QuestionView` and `QuestionContent` omit solutions; successful feedback is the only result that reveals the correct choice. Image values identify application assets; the transport owns URL formatting. Domain values have no JSON tags or HTTP status codes.

## Verification

Run `go test ./...` from the repository root. Service tests invoke the same public methods intended for app, with storage fakes that reload snapshots on each operation. They cover after-lock clock timing, ownership, cancellation, write failures, restoration, final-answer/end writes, expiry and abandonment, replay/conflict behavior, current progress after older retries, and a 357-question topic batch. Fixtures are synthetic and use no sleeps or external services.

Fakes verify service decisions and calls, not SQL constraints, locking across processes, transaction rollback/commit, or HTTP mapping. Those checks require the later concrete adapters.
