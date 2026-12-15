# Agent instructions

Before implementing Go, read the [Go coding standards](docs/go-coding-standards.md) and [dependency catalog](docs/go-dependencies.md), plus any relevant approved project design.

If a change needs a new dependency, logic or design decision, or engineering practice not covered by the guide or already approved project design, pause on that choice and ask a human. Examples include choosing logging, configuration, CLI, HTTP, or SQL packages or approaches. Present a recommendation and why; silence is not approval. Routine implementation within established rules or approved design can proceed.

After approval, update the guide and relevant examples in the same change only when the human wants the decision to become a reusable convention. Record approved direct dependencies in the catalog. The guide evolves when approved rules change or an approved practice is worth standardizing.

## Branch and pull request names

Name branches and pull request titles after the change, following the repository’s naming conventions. Do not include Codex or any other tool or agent name in the branch name, PR title, or PR body as a generated-by label or attribution.
