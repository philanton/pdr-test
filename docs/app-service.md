# Application use cases

`internal/app.Service` is the entry point for HTTP and the expiry worker. Construct
it with `app.New(store, authentication, sender)`: one app-owned `Store`, the
configured auth service and an email sender. There are no SQL, pgx, HTTP or runtime
dependencies in app. PostgreSQL implements storage in #15; handlers and transport
mapping belong to #16. Google authentication, scheduling and runtime wiring remain
outside this implementation.

## Storage and transactions

`Store` exposes the independent immutable question read and one
`WithinTx(ctx, func(TxStore) error) error`. The adapter owns begin, commit and
rollback. It supplies a single transaction-bound store for the entire callback,
returns commit failures, and must not automatically retry the callback. Domain
methods consume their narrow interfaces from this handle. All operations preserve
the caller's context. No transaction handle escapes its callback, and no operation
inside one falls back to pool-backed queries.

`Question` calls trainer directly through the pool-backed store. Session/Home,
exam reads and review use transactions because they authenticate a private owner
and can finalize expiry. Topic/progress and identity reads keep session validation
and their related queries together. Start, answer, abandon, practice and auth
completion each choose one atomic boundary.

Auth resolves the incoming credential under its session lock. App derives account
or guest ownership from that result; public commands accept neither owner IDs nor
submission timestamps. Invalid private exam credentials produce not-found;
account-only operations require a live account. `GetSession` reports signed-out
without creating a guest. `StartExam` creates a guest only when necessary, together
with its exam and fixed ticket; failed creation publishes neither.

For guest owners, trainer's `LockOwner` **must lock the same guest session row as
auth's `LockSession`**, including when the guest has just been retired by auth in
the current transaction. Retain that row and its lock until commit. Every exam
start resolves/locks the session before trainer locks ownership. Sign-in follows
auth's session/flow/email locking order, then trainer's guest owner/exam locks,
then the resulting account owner for Home state. Issuance resolves the session
before checking guest ownership and then invokes auth issuance. The PostgreSQL
adapter must enforce consistent shared locks, one active exam per owner, all
constraints and real concurrency behavior.

## Auth and external effects

Code issuance gates ordinary sign-in through trainer's effective guest status in
the same transaction. It commits the challenge and issuance budget before calling
the sender with the original context. A sender failure returns an error **and the
safe committed issuance result**; it does not refund the budget or cooldown.
There is no reliable delivery/retry guarantee here.

Expected auth rejections return decisions without errors and **commit**: wrong
guesses, invalidation and consumed proofs must persist. Storage errors roll back.
Successful ordinary sign-in uses auth's `ProvenGuestSessionID`, never a caller ID.
Trainer rechecks the live guest exam while holding the shared guest session lock,
finalizes overdue expiry, and rejects a still-active exam. That rejection rolls
back the entire sign-in, including code consumption, account creation and guest
rotation. Only `AccountCreated` authorizes transferring all ended guest exams to
the new account. Existing accounts still pass the gate but import no history.
Transfer preserves ticket, answers and results. Retired guest records remain.

App builds the resulting session/Home view in the same transaction. It returns a
new cookie credential only after commit; failures return no credential or accepted
result. Linking consumes a link-specific proof and returns safe identities without
sign-in, rotation or import. Logout revokes only the supplied session and is safe
to repeat. Cookie writing, origins/CSRF, response serialization, image URLs and
HTTP status mapping belong to transport.

## Exam results and expiry

Trainer owns ticket selection, timing after locks, restoration, feedback, terminal
transitions, exact replays and progress. App never constructs an exam aggregate or
chooses answer/end writes. A last answer and result commit together. Exact answer
replays retain original feedback and current effective state without saving lazy
expiry. Fresh deadline answers and changed replays return trainer conflicts.

An abandonment rejected because expiry won is followed by trainer's result read
inside the same transaction. App commits the materialized expiry and only then
returns the expected conflict. Persistence or commit failure takes precedence and
rolls back; a conflict must not hide it. Other private reads, Home and starting a
new exam can also materialize expiry through trainer.

`ExpireExams(ctx, limit)` processes one positive, bounded batch in a transaction.
Trainer asks storage to claim due rows, rechecks effective timing and state, and
saves terminal results. PostgreSQL supplies fresh time and row claiming with
`SKIP LOCKED`. Scheduling the approved 30-second sweep belongs to later wiring.

## Verification

App tests call public service entry points with real auth/trainer services and
distinct pool and transaction fakes. The transaction fake deep-copies mutable state
and discards it on callback/commit failure, including injected errors after writes.
Tests cover independent reads, fixed tickets/resume, terminal answer atomicity,
replay/review/abandonment, expiry conflict commits, bounded sweep rollback,
credential/delivery ordering, guest gates/import, linking, logout and current
practice progress. They check context identity and cancellation without sleeps.

These tests do not prove PostgreSQL isolation, locks, constraints or concurrency,
HTTP/cookie behavior, production mail delivery, or runtime configuration. Those
remain with the later adapter tickets.

The implemented [PostgreSQL adapter](postgres-storage.md) supplies this storage
contract and separate real database tests for locks, constraints, transaction
outcomes and post-lock timing. App's fake tests remain independent of PostgreSQL.
