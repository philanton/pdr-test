# Auth service boundary

`internal/auth.Service` owns challenge, verified email identity and session reads,
locks, decisions and writes. Its public operations take context, a small
consumer-owned store, then a command. App supplies stores bound to one
application-owned transaction. Auth never starts, commits or rolls back it.

Issue email codes with `IssueEmailCode`; complete ordinary sign-in with
`CompleteEmailSignIn` and account linking with `CompleteEmailLink`. The two
completion paths share private verification, but linking cannot sign into another
account, issue a credential, or import exams. `CreateGuestSession` issues a fresh
guest credential only when app needs one. `ResolveSession` proves a credential
without renewing it; `RevokeSession` retires only that credential and is safe to
repeat. Store values are internal data, without HTTP or SQL concerns.

`Identities` reads only safe provider/display-email views for an app-proven
account. App's linking entry points require a live account before entering the
link flow. See the [application boundary](app-service.md) for shared guest locking,
transaction outcomes, import and post-commit credential/delivery ordering.

An **error requires rollback**, even if auth already wrote something. A result
with `Decision.Rejection` and no error is an expected rejection: **commit it** so
wrong guesses, invalidation, or successful code consumption persist. Failed
storage writes never masquerade as expected verification rejection. A successful
code proof is consumed even if the subsequent verified identity check rejects a
duplicate account or conflicting link.

App must check the effective active guest exam before starting sign-in and again
in the completion transaction. A successful completion returns the credential-
proven guest session ID, whether it created the account, and the new account
session. App uses these facts to recheck trainer's gate and import eligible ended
guest exams **only on account creation**. If the gate rejects completion, app
rolls back the whole operation, including challenge consumption and rotation.
Auth does not query or import exams. App must keep the guest ownership lock used
by trainer through commit so another tab cannot start an exam between gate and
rotation. No browser-supplied owner ID authorizes import.

## Adapter contracts

- Every lock lasts until the application transaction ends. Lock absent keys as
  well as existing rows. Use a consistent order: initiating session, normalized
  email budget (issuance only), browser/purpose/session flow, verified email
  identity (completion only), and existing account (linking only). Other domain
  locks must follow a consistent application-wide order too.
- `LockFlow` returns only the latest challenge for the exact originating browser,
  purpose and session. Email is outside the flow key: changing the address still
  supersedes its prior challenge and respects its resend cooldown. Retain the
  newest consumed/invalidated challenge through its expiry; it still carries the
  resend deadline. Link flows require the initiating live account session.
- Lock the normalized email issuance budget across **all** browsers, sessions and
  purposes before reading it. Sample fresh authoritative time after locks. Read
  issuance timestamps in `(now - 1 hour, now]`, then atomically replace the flow's
  challenge and append an issuance. Five issuances fill the budget. Challenge
  consumption, invalidation and cleanup must never delete a still-relevant
  issuance. This requires separate budget history or equivalent durable state;
  the old candidate challenge table alone is insufficient.
- Expiry is exclusive: verification at exactly ten minutes rejects. Resend at
  exactly 60 seconds is allowed. Every wrong code on the accessible current
  challenge increments its counter; at five it is invalid, including for the
  correct code. Stale IDs, other browsers, other purposes and other sessions
  cannot spend guesses on an inaccessible challenge.
- Session lookup takes a SHA-256 digest of a cryptographically random 32-byte
  opaque credential. Store only the digest, not the credential. Account sessions
  last 30 days and guest sessions seven days, fixed without runtime settings or
  renewal. Expiry prevents credential access and does not delete history.
  Rotation inserts a fresh session and revokes the
  proven guest credential without changing the guest row into an account row.
  Retain guest records/history. Session resolution, revocation, guest rotation
  and linking share the session lock.
- Email codes are six decimal digits from `crypto/rand`. Store a challenge-bound
  HMAC-SHA-256 digest with a shared secret key of at least 32 random bytes;
  comparisons use `hmac.Equal`. Browser bindings are high-entropy secrets from
  trusted application code and are stored as SHA-256 digests. Construct auth with
  `auth.NewService(codeKey)`: it copies the shared key and supplies UUIDv4 IDs,
  following trainer's constructor. No JWT or third-party dependency is involved.
- Normalize email by trimming outer space and lowercasing the address. Accept an
  address without a display name; do not apply provider-specific alias rewriting.
  Exact email subjects take precedence. Only after verification, check all
  providers' verified emails to prevent duplicate-account creation. Future
  provider writers must share the email lock; account/provider uniqueness and
  provider/subject uniqueness also need database constraints.

## Delivery and local development

Issuance returns a safe result and a **separate pending `Delivery`**. Send through
`auth.Sender` only after commit. Never serialize delivery into an ordinary API
response. Its plaintext code is private and standard formatting redacts it; only
sender implementations should call `Code()`. A delivery failure does not undo an
already committed issuance or refund its budget. There is no email transport or
delivery retry policy in this change.

`internal/auth/localmail.Mailbox` implements the sender in process memory, with
only the latest unexpired delivered code per normalized recipient. It has no
access to auth stores, writes no logs and sends no email. Delayed older deliveries
cannot replace a newer issuance. The later private test endpoint may read
`Latest` from this mailbox, never the challenge store, and must run normal
browser-bound verification afterwards. Startup must refuse this mock outside
explicit local mode. Local mode still uses PostgreSQL for authentication state;
only delivery is ephemeral. HTTP routes and mode wiring are outside this change.

## Verification

Run `go test ./...` and `go vet ./...` from the repository root. Tests call the
same public service methods intended for app. They cover challenge boundaries,
bindings, wrong guesses, rolling shared issuance limits, identity conflicts,
credential rotation, expiry/revocation, context propagation and storage errors.
A serialized fake transaction harness exercises concurrent email-budget
decisions; race tests also cover concurrent mailbox access.

These tests do not prove real SQL locking, constraints, rollback, application exam
gates/import, cookies, private-route access or local-mode startup refusal. Those
require the later PostgreSQL, app and HTTP adapters.
