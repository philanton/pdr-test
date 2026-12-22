<img src="assets/logo.svg" alt="PDR Test logo" width="100">

# PDR Test

PDR Test is an open-source trainer for Ukraine’s driving theory exam. It started as a tool I built for my own exam preparation. The goal is to help learners test what they know and see what needs more practice. The learner interface is in Ukrainian, and the app focuses on questions rather than theory lessons.

## What you’ll be able to do

- **Take a practice exam.** Start without an account. The exam has 20 questions, a 20-minute limit, and room for two mistakes. You can skip a question and come back to it. The third mistake ends the exam, and you can review wrong answers and answers you marked as unsure afterward.
- **Practice by topic.** Sign in to choose a topic, work through questions at your own pace, and see progress based on your latest answer to each question. Both modes show the correct answer after you submit, and you can mark any answer as unsure.

## Project status

The v1 design, architecture, and HTTP contract are documented. The app is not live yet. The planned setup is a web frontend and a Go API served from the same origin, with PostgreSQL for exam and progress data and object storage for question images.

## Documentation

| Document | Start here if you want to know… |
| --- | --- |
| [Product design](docs/product-design.md) | What the learner sees and how each screen behaves. |
| [Architecture](docs/architecture.md) | How accounts, exams, question-bank editions, and progress are modeled. |
| [Frontend standards](docs/frontend-standards.md) | Approved stack, state boundaries, and local learner preview commands. |
| [HTTP API](docs/http-api.md) | Which requests the frontend makes and what the server returns. |
| [PostgreSQL storage](docs/postgres-storage.md) | How to apply embedded migrations and run disposable database tests. |
| [HTTP transport](docs/http-service.md) | How v1 handlers, image reads and isolated local delivery are wired and tested. |

## Frontend preview

The frontend implements guest exams, email sign-in, topic practice/progress, and account/logout with synthetic, development-only API fixtures. Google authentication is deferred.

```sh
cd frontend
npm ci
npm run dev:mock
```

Open http://127.0.0.1:5173. For email sign-in, use `anton@example.test`, request a code, then open `http://127.0.0.1:5176/` directly in a separate tab and refresh it to read the newest synthetic code. Enter that code in the app. No email is sent and no code is logged or returned by the normal API. See the [learner UI preview and verification guide](docs/learner-ui-verification.md) for the full flow.

See [frontend standards](docs/frontend-standards.md) for state/API boundaries, checks, mock controls, and deferred integration work.

## Contributing

Before changing Go code, read the [Go coding standards](docs/go-coding-standards.md) and [dependency catalog](docs/go-dependencies.md). See the [Git and release workflow](docs/git-and-release-workflow.md) for branches, staging checks, production promotion, and rollback. See [AGENTS.md](AGENTS.md) for repository instructions when working with coding agents.

Run the Go domain tests from the repository root:

```sh
go test ./...
```

`internal/trainer` contains the pure rules and the storage-backed trainer service
for exams, review, practice, and progress. The service accepts transaction-bound
stores; application code owns the transaction. See the [trainer service boundary](docs/trainer-service.md)
for operations, storage contracts, and result types. `internal/auth` implements
email-code authentication, identity linking, opaque guest/account sessions and
an ephemeral local mock mailbox. See the [auth service boundary](docs/auth-service.md)
for commit, storage and delivery contracts. `internal/app` coordinates use cases
through one storage dependency and transaction-bound store. `internal/postgres`
implements that boundary with pgx and embedded Goose migrations. See the
[PostgreSQL guide](docs/postgres-storage.md) for the forward migration command and
real database tests. `internal/httpapi` implements the v1 transport, with an
S3-compatible image adapter and a build-gated private local mailbox endpoint.
Runtime startup, seed/upload wiring and sweep scheduling remain follow-on work.

## License and question bank

The code is [MIT-licensed](LICENSE). The official question bank and its illustrations are separate from that license. Redistribution permission is still pending, so official material is not included in this repository. Use synthetic questions and images for shared examples and tests.
