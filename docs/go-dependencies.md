# Go dependency catalog

Read the [Go coding standards](go-coding-standards.md#dependencies-and-open-choices) before selecting a dependency. This catalog records approved direct dependencies; it does not grant approval to new ones.

When adding an approved direct dependency, fill in the template below with its purpose, where it is used, and why the standard library or existing approved choices were insufficient. Keep versions in `go.mod`.

| Module | Purpose | Where used | Why existing choices were insufficient |
| --- | --- | --- | --- |
| `github.com/jackc/pgx/v5` | PostgreSQL driver and pool with explicit SQL; approved in [#15](https://github.com/philanton/pdr-test/issues/15). | `internal/postgres`: native `pgxpool` for app storage, `stdlib` adapter only for migrations. | The standard library provides no PostgreSQL driver; native pgx supports context-aware queries and transaction-bound handles without an ORM. |
| `github.com/pressly/goose/v3` | Embedded, versioned SQL migrations with PostgreSQL session advisory locking; approved in [#15](https://github.com/philanton/pdr-test/issues/15). | `internal/postgres.Migrate`, invoked by `cmd/migrate` and disposable database tests. | Neither the standard library nor pgx provides migration discovery, version tracking and serialized migration application. |

Add rows only after approval. Versions belong in `go.mod`; the selected releases retain the project's Go 1.25 toolchain.
