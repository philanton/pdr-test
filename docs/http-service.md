# HTTP transport boundary

`internal/httpapi.New(origin, services)` constructs the public router using
Gin routing and middleware over `net/http`. It consumes narrow session, exam, practice and auth
interfaces satisfied by `app.Service`. Runtime #17 supplies those consumers, the
exact app origin and an error-reporting callback; transport chooses no logging
framework and starts no server, database pool or sweep worker.

Routes register native `func(c *gin.Context)` handlers directly. Path identifiers
come from `c.Param`; explicit DTOs are rendered with `c.JSON`, while authorized
images stream through `c.Writer`. GET routes have explicit HEAD registrations.
`New` returns `http.Handler` so callers remain independent of Gin. Only this
transport package imports Gin, and application calls always receive
`c.Request.Context()`. Strict JSON decoding and cookie construction retain their
existing limits and security attributes.

The Markdown [HTTP contract](http-api.md) is the checked-in wire specification;
there is no separate checked-in OpenAPI file. Google routes are not registered.
Each application result is translated into an explicit DTO with snake_case
properties, UTC times, required nullable fields and empty arrays. Credentials,
account/owner identifiers, storage keys, provider subjects and pending deliveries
are never serialized as ordinary responses. Unsubmitted questions contain no
solution or previous selection; only accepted feedback exposes a correct choice.

## Requests, cookies and errors

Every ordinary browser write requires one exact configured `Origin`. `Referer`
is used only when `Origin` is absent, with scheme/host/port checked against that
same configured value. Request Host and forwarding headers do not select the
trusted origin. No CORS permission is added.

JSON writes require `application/json`, one flat object, known unique fields and
at most 16 KiB. UUIDs, required boolean values, answer-position bounds and code
shape are validated with English validation hints. Opaque UUID inputs are normalized to
canonical lowercase before application calls. App/trainer still own membership,
ownership, replay, effective expiry, question-specific choices and all writes.
The request context is passed unchanged to every use case and error reporter.

The host-only `__Host-pdr_session` cookie has `Secure`, `HttpOnly`,
`SameSite=Lax` and `Path=/`, with no Domain. App returns the saved credential
expiry as separate metadata only after successful commit; the transport uses it
for cookie expiry rather than starting a second lifetime on response delivery.
Session reads/resume do not renew it. Logout clears only that credential cookie.

Email challenge flows use a separate high-entropy, host-only, Secure/HttpOnly/Lax
`__Host-pdr_browser` binding cookie. The client cannot supply the binding in JSON.
Issuance creates or retains it after committed issuance, including when delivery
fails after commit. Verification requires the originating browser cookie and
keeps codes as strings, including leading zeroes. Link intent is distinct from
sign-in and never rotates the account credential.

Domain rejections map to the documented 400/401/404/409/429 responses. Typed exam
conflicts include the current safe exam summary. Exact answer replays keep the
same 200 feedback/summary shape; practice replays use 200 instead of new-answer
201. Limits include Retry-After. Unexpected failures return a generic message and
are reported once via the injected callback; error text and codes are not echoed.
Backend messages and validation hints are English diagnostics. The frontend maps
status, endpoint, field names and exam state to Ukrainian UI text; it never
renders API wording directly. Unexpected failures use a safe local fallback.
The response shape remains unchanged.

Private responses use `Cache-Control: private, no-store` and `nosniff`.

## Object storage adapter

`GET /api/v1/images/{image_id}` delegates to `app.NewImages` using the same app
Store/TxStore contract as other use cases. Auth proves the credential, trainer
allows current-bank images or historical images pinned by the current owner's
exams, and PostgreSQL performs the scoped metadata/reference reads. Only after
the authorization transaction commits does app open the object stream. Unknown
and unauthorized IDs return 404 without contacting storage. All image responses
are private/no-store, including current-bank assets; there is no shared cache.

`internal/objectstore` uses the approved AWS SDK for Go v2. Startup supplies SDK
configuration to `objectstore.New`, along with bucket, optional endpoint and
path-style addressing. Application consumers see an app-owned stream/size value,
not SDK response types. SDK configuration loading and credentials are runtime
responsibilities; the adapter does no default credential discovery at creation.
Upload/seed wiring stays in #18.

Adapter tests use the real SDK against a local HTTP server without cloud
credentials. They verify path-style requests, bytes becoming available before the
whole object is sent, missing-object translation and context cancellation.

The public HTTP/PostgreSQL image tests can also use real MinIO. Supply
`PDR_POSTGRES_TEST_URL`, `PDR_MINIO_TEST_ENDPOINT`, `PDR_MINIO_TEST_ACCESS_KEY` and
`PDR_MINIO_TEST_SECRET_KEY`, then run:

```sh
go test ./internal/postgres -run TestImageAuthorizationThroughPublicHTTPAndPostgreSQL -count=1 -v
```

Each case creates a unique test bucket, uploads two synthetic PNGs using the
already approved SDK, and deletes its objects and bucket during cleanup. Tests
check actual image bytes and missing-object errors through the public HTTP
entry point, plus current-bank and owned historical access, unrelated owners,
expired/revoked credentials and no-store headers. This is optional adapter
verification, not runtime/seed wiring or the later Compose integration suite.

## Private local delivery

The ordinary build's `localtestserver.Open` always returns `ErrDisabled`, even
when local settings are supplied. The retrieval implementation is compiled only
with `-tags pdr_local`, and still requires explicit `Enabled: true`, a mailbox and
a numeric loopback bind address. It returns a separate listener and handler;
runtime owns Serve, Close and shutdown. There are no application API routes on
that listener and no mailbox route on the public router in either build.

`GET /_local/email-code?email=…` returns only the latest unexpired delivered code
for one test recipient, with `Cache-Control: no-store`. It reads the ephemeral
mailbox, never the challenge store; the normal browser-bound verification flow is
still required. It sets no authentication cookie and does not log codes. The
handler checks the actual local socket and loopback peer, rejects browser Origin
requests, and fails closed if mounted on a different listener. Do not proxy or
publish this listener through the frontend or another host.

Focused verification:

```sh
go test ./internal/httpapi ./internal/objectstore ./internal/localtestserver
go test -tags pdr_local ./internal/httpapi ./internal/localtestserver
go test -race ./...
go test -race -tags pdr_local ./...
```

Normal-build tests prove runtime flags cannot enable retrieval; local-build tests
prove explicit opt-in, loopback binding, listener isolation, latest-delivery and
expiry behavior. Handler tests exercise all in-scope route mappings, safe DTOs,
cookie expiry, same-origin checks, validation, replay and terminal conflicts.
