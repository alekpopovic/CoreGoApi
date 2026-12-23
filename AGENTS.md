# CoreGoApi

## Repository rules

- Write and maintain all `AGENTS.md` and `README.md` files in English, regardless of the language of the prompt.
- Start each task with `git status --short`. Preserve existing user changes and keep unrelated changes out of the commit.
- After every prompt, run the relevant checks, review the staged diff, commit the work, and push the current branch to its upstream before replying. If the prompt produces no file changes, use an empty commit with a brief description of the task.
- Verify that the upstream branch contains the commit. Report the commit hash and push status. If the push fails, preserve the local commit and explain the blocker. Never force-push to bypass a rejection.

## Development

- Use Go 1.27.5. If the shell selects another version, run `mise exec -- go ...` and `mise exec -- gofmt ...`. Keep `go.mod`, `mise.toml`, `Dockerfile`, and `Dockerfile.local` in sync when upgrading Go.
- Run `make check` from the repository root. For concurrency changes, also run `.codex/check.sh -race`. To run the anonymous route tests alone, use `mise exec -- go test ./internal/server -run TestAnonymousRoutes -v`.
- Format only the Go files you change. Run `make help` to discover available targets.
- Follow [README.md](README.md) to start the server. Startup applies migrations when GO_API_AUTO_MIGRATE is enabled, so use a dedicated development database. Keep connection strings, SMTP passwords, tokens, and raw SQL arguments out of reports.

## Request flow and architecture

1. `cmd/api/main.go` loads configuration, opens the database, runs optional migrations via `internal/database`, and initializes the models and mailer. `internal/server/server.go` adds request tracing and logging.
2. `internal/server/routes.go` registers routes. Requests pass through panic recovery, CORS, rate limiting, and authentication before reaching the router. Use `requirePermission` for permission checks. It also checks account activation.
   The HTTP layer delegates account changes to `internal/users` and movie patches to `internal/movies`. Configure flags and environment variables in `internal/config`.
3. In handlers, use `readJSON`, `writeJSON`, `envelope`, and the response helpers in `errors.go`. Preserve existing HTTP status codes and JSON keys. Keep model validation in `internal/data` and use `internal/validator`.
4. Keep SQL in the models under `internal/data`. Use query parameters, timeouts, and an allowlist for sort fields. Preserve optimistic locking and the error mappings for `ErrEditConflict` and `ErrRecordNotFound`.
5. For schema changes, add the next numbered pair of `.up.sql` and `.down.sql` files in `migrations/`. Test both directions on a disposable database.
6. Email templates in `internal/mailer/templates` are embedded at build time. Queue mail via `internal/jobs` in the same transaction as account creation. SQL instrumentation lives in `internal/database/db.go` and `internal/querypulse`.

## Testing

Use `net/http/httptest` for HTTP contracts. See `internal/server/routes_test.go` for examples. Cover successful requests and relevant failures, including denied access. Verify SQL changes against PostgreSQL 16. Report which checks ran and what remains unverified.

- Run `make test-integration` for schema, account, mail or session changes. Use `make coverage` for the same checks with coverage output.
- Update `docs/openapi.yaml` when changing HTTP contracts. Keep the documentation routes restricted to development.
- Run `make docker-build smoke` for release changes. The smoke test operates on isolated temporary containers.
