# Go coding standards

This first version covers the essentials for Go applications. The conventions and examples are project-neutral; adapt business package names to the application.

- **Requirements** use “must” or “do not” and apply to every relevant change.
- **Defaults** use “prefer” or “by default” and are starting choices within approved design.
- **Deferred choices** need a project decision when the need arises; this guide does not approve a package or framework implicitly.

Routine implementation within these rules or approved project design can proceed. Agents must follow the approval instructions in [AGENTS.md](../AGENTS.md) for uncovered choices. The guide evolves when approved rules change or an approved practice is worth standardizing; after approval, update it and relevant examples in the same change only when the human wants a reusable convention.

## Package boundaries and size

**Requirements:** Separate HTTP transport, business logic/domain types, and storage from the beginning. Domain logic may depend on relevant domain types, but must not import concrete HTTP or Postgres adapters. Wire concrete implementations at startup. Export only what callers need.

**Defaults:** Use `cmd/<app>` for startup/wiring, `internal/httpapi` for HTTP transport, `internal/postgres` for the Postgres adapter, and `internal/<domain>` for business logic and types. Domain names must describe actual business concepts and may differ by app. Create packages as behavior needs them; an empty scaffold is not required.

Keep application packages under `internal/` by default. Go enforces `internal/` import visibility. Move consciously reusable code intended for other projects into `pkg/<name>` and document its supported API. `pkg/` is a convention, with no special compiler enforcement.

Group cohesive logic. Split a file when it becomes hard to scan; split a package when callers need distinct responsibilities or dependencies, not at an arbitrary line count. Prefer predictable behavior-based filenames, such as `routes.go` for route registration, `create.go` for creation behavior, and `create_test.go` for its tests.

### Illustrative inventory application

This is a generic example, not a required project layout:

```text
cmd/inventory/main.go          startup and concrete wiring
internal/httpapi/routes.go    routes, request/response translation
internal/inventory/create.go  business operations and domain types
internal/postgres/items.go    database adapter
```

`httpapi` and `postgres` may import `inventory` for its types. `inventory` imports neither adapter. Startup constructs the Postgres store, supplies it to the inventory service, and supplies that service to the HTTP handler.

## Interfaces at boundaries

**Requirements:** Use small, consumer-defined interfaces across boundaries, including between an HTTP handler and business operations. Accept only operations that consumer needs. Do not add interfaces for plain data or pure functions just to mock them.

For example, in the illustrative inventory app, the HTTP package owns its business-operation contract:

```go
// In internal/httpapi; inventory is the application's domain package.
type itemCreator interface {
	Create(ctx context.Context, name string) (inventory.Item, error)
}

type Handler struct {
	creator itemCreator
}

func NewHandler(creator itemCreator) *Handler {
	return &Handler{creator: creator}
}
```

The inventory package similarly defines the small storage interface its operations consume. Startup passes concrete implementations to constructors; implementations satisfy interfaces implicitly. Test each side independently and use integration tests to verify real wiring where appropriate.

## Transaction boundaries

**Defaults:** When a use case needs an explicit transaction, put the boundary in the application layer (for example, `internal/app`). The application decides which operations must succeed or fail together. HTTP handlers and background workers call the same use cases rather than opening their own transactions. A simple operation does not need an extra application package or an explicit transaction just to follow this pattern.

**Requirements:** The storage adapter owns begin, commit, and rollback. The application passes handles scoped to the same transaction to the participating packages through small, consumer-defined interfaces. Each package owns its own reads, locks, rules, and writes; the application coordinates operations rather than taking over their logic. Participating packages must not open a nested transaction or fall back to an unscoped store for work that must be atomic. Keep SQL and concrete transaction types in the storage adapter and pass the caller's context through to queries.

Keep external side effects, such as sending email, outside the database transaction; a rollback cannot undo them. If an external action depends on committed data, perform it only after commit. If it must be reliably delivered despite process failures, design that guarantee explicitly (for example, with a transactional outbox).

For example, an order use case can reserve stock through the inventory package and create the order through the orders package, using the same transaction. Each package carries out its own database operations. If either operation fails, neither change commits. Any confirmation email is sent after the commit.

## Naming and formatting

**Requirements:** Follow standard Go naming and run `gofmt` on changed Go files. Use consistent initialisms, such as `HTTP`, `ID`, and `URL` (`userID`, `ServeHTTP`). Names must describe purpose.

**Defaults:** Use short locals when their meaning is obvious (`i`, `err`, `ctx`); use descriptive names for wider scope. Prefer concise package names and avoid repeating the package name in exported identifiers, such as `inventory.Item` rather than `inventory.InventoryItem`.

## Errors, validation, and logging

**Defaults:** Prefer sentinel errors for expected conditions callers need to branch on. Use typed errors when callers need structured details. Add contextual wrapping with `%w` when it helps diagnose a failure while preserving its identity.

```go
var ErrNotFound = errors.New("item not found")

// Preserve identity when adding useful context.
return fmt.Errorf("load item %s: %w", id, err)

// At the consuming boundary:
if errors.Is(err, inventory.ErrNotFound) {
	// Translate to the API's not-found response.
}
```

These are separate fragments illustrating error declaration, wrapping, and inspection. Use `errors.As` to retrieve structured details from typed errors.

**Requirements:** Use `errors.Is`/`errors.As` for error identity/details; do not match error strings. Translate implementation errors at boundaries: a storage adapter maps a database's missing-row condition to an appropriate domain error, and HTTP maps domain errors to safe client responses. Do not expose internal errors to API clients. Log unexpected failures once where they are handled; do not log and return the same failure through every layer.

Validation failures must explain what input is wrong and how to fix it, with field details where useful (for example, `name: must contain at least one non-space character`). API error codes are optional and separate from internal errors. The logging package/framework and API error representation are deliberately deferred.

## Context, concurrency, and cleanup

**Requirements:** Pass request context through business operations to every database query the request initiates and through other cancelable calls. Put `ctx context.Context` first in every application or domain service operation, before storage handles and command arguments, and in any other function or interface method that takes a context. Constructors and pure helpers that do not perform cancelable work do not need a context. Keep request context out of stored structs and do not replace it midway with `context.Background()`.

Set the overall timeout at the request boundary and arrange cancellation there. Its duration is project-specific; add a tighter timeout only for a clear reason. For example, inside an HTTP handler:

```go
ctx, cancel := context.WithTimeout(r.Context(), requestTimeout)
defer cancel()
item, err := h.creator.Create(ctx, name)
```

Here `requestTimeout` is a project-chosen duration and `name` is validated input. The operation must pass `ctx` onward; a standard-library SQL adapter would use `QueryContext`, `QueryRowContext`, or `ExecContext` with that context. This example does not choose a SQL package.

Choose sequential work, batching, or concurrency case by case. Every goroutine must have a defined owner, a cancellation/exit path, and a way for the owner to wait for completion. Bound parallel work where applicable; do not spawn unbounded goroutines per input item.

Whoever acquires a resource must arrange cleanup unless ownership is explicitly transferred. Prefer `defer` near acquisition when that lifetime fits: cancel derived contexts, close response bodies and query rows, and roll back transactions unless committed. Check iteration errors and handle cleanup errors when they affect correctness. Avoid deferring per-item cleanup in a long loop when resources need earlier release.

## Tests

**Defaults:** Add focused tests for new or changed behavior, especially pure logic and package boundaries. Cover useful failure paths, such as invalid input, missing data, storage failures, and cancellation propagation. Prefer assertions about observable behavior over implementation details; use table-driven cases when they make related scenarios clearer.

Test pure logic directly. Test HTTP translation using a small fake of its business interface, and test business behavior with a fake of its storage interface. Use real integration tests for important wiring and database behavior where appropriate; fakes alone cannot verify SQL, constraints, transactions, or the concrete adapters working together.

Run focused tests for changed behavior, and run `go test ./...` when the repository has a Go module and a runnable suite. Exact database-integration policy, environment setup, and test tooling are deliberately deferred until the project starts writing integration tests.

## Dependencies and open choices

**Defaults:** Prefer the standard library where suitable, then existing approved dependencies, before introducing a new dependency. Consult the [dependency catalog](go-dependencies.md).

**Requirements:** For an approved direct dependency being added, record its purpose, where it is used, and why existing choices were insufficient in the catalog. Versions belong in `go.mod`; do not duplicate them in the catalog or invent approvals.

**Deferred:** Logging, configuration, CLI, HTTP and SQL choices beyond the approved project designs; changes to API error representation/codes; timeout durations; and new database-integration policy/tooling need explicit project choices when needed. Agents must pause on any new dependency, logic or design decision, or engineering practice not covered here or by approved project design, present a recommendation and why, and ask a human. Silence is not approval. Record approved direct dependencies in the catalog; standardize approved practices in the guide and examples only when the human requests that convention.

## Approved HTTP and language boundary

For PDR Test #16, Gin owns public HTTP routing and middleware (PR #30 review).
Keep standard Go request contexts, app consumer interfaces and explicit DTOs;
do not pass Gin contexts into app, trainer, auth or storage. Backend API errors
and validation hints are English diagnostics. The frontend owns Ukrainian UI
copy, maps stable response structure/status rather than English wording, and
uses a safe local fallback for unexpected failures.
