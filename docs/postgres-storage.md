# PostgreSQL storage and migrations

`internal/postgres.New(pool)` implements the merged app `Store` and `TxStore`
contracts with pgx v5 `pgxpool` and explicit SQL. The caller owns pool construction
and closure. Application transactions use native pgx; `database/sql` and pgx's
stdlib adapter are used only by the Goose migration entry point. The only new
direct dependencies are the two approved in [issue #15](https://github.com/philanton/pdr-test/issues/15).

## Apply forward migrations

Against a fresh PostgreSQL 15+ database, from the repository root:

```sh
DATABASE_URL='postgres://app:password@127.0.0.1:5432/pdr_test?sslmode=disable' go run ./cmd/migrate
```

The database and its role must already exist. This command is usable locally and
in CI and applies only embedded forward migrations. It does not start an API,
seed questions or schedule workers. It also returns errors with a nonzero exit
status, requires an explicit connection string and supports interrupt cancellation.
The callable library entry point is `postgres.Migrate(ctx, databaseURL)` for later
runtime wiring.

Goose v3 runs the versioned SQL transactionally and records applied versions. Its
PostgreSQL **session advisory locker is explicitly enabled** with
`lock.NewPostgresSessionLocker()` and `goose.WithSessionLocker(...)`; repeated runs
are idempotent and simultaneous migration runners serialize. Use a direct
PostgreSQL connection or session pooling for migrations: transaction-mode pooling
cannot preserve session advisory locks. The application pool is independent of
the migration connection pool.

## Schema and access

The migration creates accounts, verified identities, fixed-lifetime sessions,
browser/purpose/session-bound email challenges, independent issuance history,
versioned question banks/topics/questions/options/solutions/image metadata, exams,
answer slots and practice ownership links. Image bytes remain outside PostgreSQL.
Only the implemented email auth flows need pending-flow storage in this change;
Google flow implementation remains outside the local v1 scope.

The challenge's `session_id` binds either a proven guest sign-in or an account
link flow, as required by the merged auth contract. It supersedes the earlier
candidate `link_session_id`-only shape. Replacing a challenge replaces its latest
flow row; it never deletes its independent hourly issuance history.

Constraints enforce provider/subject and account/provider uniqueness, one live
bank, published positions, option references, exactly one exam owner, guest-only
session ownership, one unfinished exam per owner, complete nullable answer/end
tuples, valid score ranges, unique questions/positions per ticket and a pinned
bank. Deferred constraint triggers require 2–5 consecutive choices and one solution
per question, all 20 exam slots and exactly one
account link for each submitted non-exam practice attempt at commit. Session
ownership, practice ownership, ticket slot identity and accepted answers cannot
be rewritten. Terminal decisions and result reconstruction remain in trainer.

Question reads use the pool directly. Transaction callbacks use only their bound
pgx transaction, run once and commit only on nil callback error. Errors and panics
roll back, including deferred constraint errors at commit. Constraints are
translated while preserving driver error details for diagnostics and expected
trainer error identities. App/HTTP remain free of SQL and concrete driver types.

## Locks and authoritative time

Auth resolves a credential with a session-row `FOR UPDATE` lock. Guest exam owner
locking locks that **same row**, including after rotation has written revocation
inside the transaction. Account ownership/linking locks the account row. Exam
answer, abandonment, result reads and expiry all lock the exam row before trainer
restores its snapshot and asks for time. They retain locks to commit or rollback.

Absent session digests, email budgets, verified email subjects, browser flows and
practice IDs use namespaced transaction-scoped advisory locks. This allows
serialization before a row exists. UUID practice reservations canonicalize the
ID before locking. Advisory hash collisions only add serialization. Future
identity writers must use the same verified-email lock as email completion.
The [app](app-service.md) and [auth](auth-service.md) lock orders still apply.

`Now(ctx)` executes `SELECT clock_timestamp()` on every call; it does not use
`now()`, `CURRENT_TIMESTAMP`, host time or a cached transaction-start timestamp.
Trainer samples it after acquiring relevant locks. The bounded expiry claim query
uses fresh database time, `LIMIT` and `FOR UPDATE SKIP LOCKED`; trainer rechecks
claimed snapshots and saves the effective deadline/result in that transaction.

Catalog content/solutions are loaded in batches, including ordered options and
safe image references. Per-account progress uses one history query for a bank or
topic, selects only submitted exam/practice answers and orders latest results by
submission timestamp then UUID. Unanswered slots and other owners never contribute.

## Real database tests

Set a connection string to a PostgreSQL server where the test role can create
databases, then run:

```sh
PDR_POSTGRES_TEST_URL='postgres://postgres:postgres@127.0.0.1:5432/postgres?sslmode=disable' go test ./internal/postgres -count=1 -v
```

Each test creates a unique disposable database, applies the embedded migrations,
loads synthetic SQL fixtures and drops that database during cleanup. The database
named in the connection string is used only for control connections; tests do not
migrate or truncate it. Without the environment variable, database tests explicitly
skip; domain and app fake tests still run. Setting it for `go test ./...` and
`go test -race ./...` includes actual storage checks too.

The two-connection deadline regression holds an exam row, starts an app answer
request and observes the actual waiter through `pg_blocking_pids` and
`pg_stat_activity`. It clears the observer's statistics snapshot between polls.
The test proves the waiter's transaction began before the exam deadline, releases
the row after the database clock passes that deadline, and checks a typed conflict
with the terminal summary and an unchanged slot. It then checks successful exact
replay and committed expiry after the equivalent abandonment conflict. No host
clock timing assumption or fixed sleep is used to infer that a lock was reached.

Other tests exercise migration-lock cancellation/idempotency, commit-time failure
rollback, shared guest session locking/cancellation, concurrent account starts,
practice retries and issuance budgets, challenge replacement, guest import,
linking/logout, query ownership, constraints and bounded expiry with a locked row.

These are PostgreSQL adapter tests. Compose API integration tests remain in #19,
and browser smoke tests remain in #23. HTTP, seeding and sweep scheduling are
separate follow-ons.
