# Repository instructions for coding agents

## Mission

Evolve StreamForge into a secure, horizontally scalable, production-grade event delivery platform. Prefer durable engineering progress over contribution volume. All automated work must be clearly described as AI-assisted.

## Required workflow

1. Read `README.md`, `ROADMAP.md`, the current implementation, open PRs, and recent CI status.
2. If main or an active PR is broken, repair it before starting a new feature.
3. Select the earliest incomplete roadmap item that fits one reviewable pull request.
4. Create a dated branch using `agent/YYYY-MM-DD-short-scope`.
5. Implement the complete vertical slice, including failure behavior.
6. Add unit tests and integration tests where boundaries change.
7. Update documentation, roadmap checkboxes, and operational notes.
8. Open a Draft PR. Never push feature work directly to `main`.

## Quality gates

Every change must be formatted and must pass:

```bash
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/streamforge
```

Do not merge when checks are failing, tests are missing, review requests changes, or the change weakens security.

## Engineering rules

- Keep packages cohesive and dependency direction inward toward the domain.
- Accept `context.Context` at I/O boundaries and honor cancellation.
- Bound queues, goroutines, request bodies, retries, and response reads.
- Use explicit timeouts for network and database operations.
- Avoid package globals, hidden goroutines, and untestable clocks.
- Wrap errors with operation context; classify expected domain errors.
- Never log payloads, secrets, authorization headers, or API keys.
- Treat delivery as at-least-once and preserve stable idempotency keys.
- Validate all tenant ownership at the storage boundary.
- Prefer PostgreSQL transactions over distributed consistency claims.
- Document schema, API, and operational behavior changes.
- Add dependencies only when their value exceeds their maintenance cost.

## Daily change-size rule

The owner requested at least 500 meaningful changed lines per daily increment. Count implementation, tests, migrations, and useful documentation. Never use filler, generated code, vendored dependencies, repeated fixtures, blank lines, or formatting churn to reach the target. If a coherent safe change is smaller, combine it with directly related tests, observability, and documentation rather than unrelated features.

## Pull request format

Every Draft PR must include:

- problem and production impact;
- design and alternatives considered;
- API or schema changes;
- failure modes and security considerations;
- verification commands and observed results;
- deployment or rollback notes;
- roadmap items advanced;
- disclosure: `AI-assisted implementation; human review required.`

## Prohibited behavior

- No fake activity-only commits.
- No automatic merging of unreviewed feature code.
- No weakening tests to make CI pass.
- No secrets, credentials, personal data, or environment dumps.
- No force pushes, history rewrites, or destructive repository actions.
- No claim that a command passed unless its result was actually observed.
