# CoreGoApi

CoreGoApi is a Go REST API for registering and activating accounts, issuing tokens, and managing movies. It stores data in PostgreSQL 16 and sends email over SMTP.

## Development

The project uses Go 1.27.5. If you use mise, run `mise install` from the repository root. If your shell already uses the project’s Go version, you can omit `mise exec --` from the commands below.

```sh
mise exec -- go version
make check
.codex/check.sh -race
```

`make check` verifies modules, checks formatting, runs `go vet` and the tests, and builds the API. These checks run without PostgreSQL or SMTP. The race detector requires cgo and a C compiler. See [AGENTS.md](AGENTS.md) for the architecture and Codex workflow.

## Full local environment

Use the dedicated `corego-dev` Compose project for a complete local installation. Stop any stack using the same loopback ports first. The standard `make dev` project keeps its own volumes.

```sh
make setup
make doctor
make dev-full
make seed
```

`make doctor` checks the selected Go toolchain, Docker, Compose, Node.js, npm, Python, OpenSSL, curl and configuration. When the development API is running it also checks that container's configuration and readiness. The API applies migrations to the dedicated `corego_local` database.

| Local service | Address or port |
| --- | --- |
| API, documentation and panel | [Health](http://localhost:4000/livez), [Swagger UI](http://localhost:4000/docs), [Operations](http://localhost:4000/admin) |
| Mailpit | [Inbox](http://localhost:8025), SMTP port 1025 |
| PostgreSQL and Adminer | Port 5433 and [Adminer](http://localhost:8080) |
| Redis | Port 6379 |
| MinIO | [S3 endpoint](http://objects.localhost:9000) and [console](http://localhost:9001) |
| Keycloak | [Local authorization server](http://id.localhost:8180/realms/corego/.well-known/openid-configuration) |

`make seed` adds `admin@example.invalid` and `member@example.invalid` to Demo Studio. Use the generated password in `tmp/dev/password` for the two local accounts. Authenticate with POST `/v1/tokens/authentication` and paste the admin access token into the panel. Rerunning the seed checks the existing admin credentials. It never grants privileges to an existing account. The full stack enables API keys, the dashboard and quotas. Billing is enabled when the sandbox API key is present. Restart with `make dev-full` after editing the environment.

With the sandbox key unset, run `make demo` after `make dev-full` for a separate `owner@example.invalid` using the same generated password. Set `DEMO_ROWS=250` on first use to change the default 100 movies, login records and resources per team (1–1,000). The sample owner has a personal Pro plan, an active Business team and an Enterprise trial. The fixtures include members, invitations, payments, notifications, consent, an export, a private file and audit history. Rerunning the command verifies existing fixture accounts and preserves their data. The development stack enables `GO_API_DEMO_BILLING` for read-only subscription, history and payment lists when the billing feature is off. Use separate accounts for actual sandbox checkouts.

Keep the generated files under `tmp/dev` and `tmp/identity` private. The stack reuses the local MFA encryption key and service credentials across restarts. Use `make stop-dev` to stop services. Run `CONFIRM_RESET=corego-dev make reset-dev` only to discard the dedicated project's containers and volumes. This removes its local database, Keycloak state and uploaded objects. Generated credential files remain on the host.

### Local OAuth and SAML

The local Keycloak server issues OAuth authorization codes using PKCE S256. Its `corego` realm is the OpenID Connect issuer. A second realm named `enterprise` acts as a SAML identity provider. The broker validates signed assertions with the local provider's certificate. CoreGoApi consumes the verified OIDC identity and issues its own API sessions.

Use POST `/v1/tokens/oidc` with `{}` for direct login or `{"provider":"saml"}` to request the preconfigured enterprise broker. Test usernames are `corego` and `enterprise` respectively. Their password is stored in `tmp/identity/password`. Link each identity to an activated API account first, using the account password and a bearer session on the link requests as described below. The local browser callback is `http://localhost:4000/auth/callback`. Open [local login](http://localhost:4000/auth/login) to link a local account and sign in through either provider. During linking the browser holds the access token and state in session storage until the redirect, then clears them. A sign-in session stays in page memory until logout or navigation. The callback checks state and removes the authorization code from the address bar. External clients must implement their own callback. Run `make identity-test` to exercise linking, login and replay rejection with an automated Chromium client.

The development HTTP exception requires the exact local issuer and callback. Use HTTPS elsewhere. For an external SAML provider, configure its metadata and signing trust in your broker and set `OIDC_SAML_ALIAS` to its alias. The alias selects a login route. Organization permissions remain enforced by CoreGoApi. The local Keycloak setup is disposable and intended only for development.

## Run locally

To run PostgreSQL in Docker and the API on your host, start by creating the Compose environment file and starting the database. The example credentials are for local development only.

```sh
test -f .env || cp .env.example .env
docker compose up -d postgres mailpit
docker compose exec postgres pg_isready -h 127.0.0.1 -U postgres -d go_api
```

Repeat the readiness check until PostgreSQL accepts connections. From the repository root, start the API in the same shell.

```sh
export GO_API_HOME="$PWD"
export GO_API_DB_DSN='postgres://postgres:postgres@127.0.0.1:5433/go_api?sslmode=disable'
mise exec -- go run ./cmd/api
```

**By default startup applies all pending migrations** from `$GO_API_HOME/migrations`. Check that the connection string points to a development database.

To run both services in Docker, stop the host API to free port 4000. Once PostgreSQL is ready, run `docker compose up --build api`. Inside Docker, the example environment file uses `postgres:5432` for the database and `/app` for the project root.

### Verify the API

Run these requests in a second terminal.

```sh
curl -i http://localhost:4000/v1/healthcheck
curl -i http://localhost:4000/v1/movies
```

The health check returns HTTP 200 with status `available`. The movies request returns HTTP 401 without a token. Stop the host API with Ctrl+C and run `docker compose down` to stop the containers. The database volume persists.

## Endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/v1/healthcheck` | Check status, environment, and version |
| POST | `/v1/users` | Register an account |
| PUT | `/v1/users/activated`, `/v1/users/password` | Activate an account or reset a password using a token |
| POST | `/v1/tokens/authentication`, `/v1/tokens/activation`, `/v1/tokens/password-reset` | Issue a token for the requested operation |
| GET | `/v1/movies`, `/v1/movies/:id` | List or retrieve movies with `movies:read` |
| POST | `/v1/movies` | Create a movie with `movies:write` |
| PATCH, DELETE | `/v1/movies/:id` | Update or delete a movie with `movies:write` |

Movie endpoints require an activated account and an `Authorization: Bearer <token>` header. New accounts receive only `movies:read`.

Activation and password recovery require an SMTP server. The default address is `localhost:1025`. Compose includes Mailpit. View messages at http://localhost:8025.

## Before production

Rotate any SMTP credentials previously committed to the repository. Configure SMTP_HOST, SMTP_PORT, SMTP_USERNAME, SMTP_PASSWORD and SMTP_SENDER through the environment.

## Local tools

Run `make setup` and `make dev` to start the API with Air, PostgreSQL and Mailpit. Run `make logs` for service logs and `make down` to stop. Compose binds local ports to loopback and overrides the database and email settings for development. Optional services are available with `docker compose --profile tools --profile cache up -d` (Adminer on 8080 and Redis on 6379). The API does not depend on them.

Browser clients can use a comma-separated list of exact origins in `CORS_ORIGINS`. To accept `X-Real-IP`, set `TRUSTED_PROXY_IP` to the immediate reverse proxy address and configure it to overwrite the header. Otherwise the server uses the TCP peer. Recovery and activation requests return the same 202 response for all syntactically valid email addresses.

## Configuration and migrations

The server reads environment variables first, then CLI flags. Map flags to uppercase names with underscores and prefix them with `GO_API_` (for example `GO_API_PORT`, `GO_API_ENV`, `GO_API_DB_MAX_OPEN_CONNS`, `GO_API_LIMITER_RPS`). SMTP settings use the `SMTP_` prefix. Use `go run ./cmd/api -help` for the full flag list. Use PostgreSQL URLs for the DSN.

Set `GO_API_AUTO_MIGRATE=false` to separate schema changes from API startup. Run `make migrate-up` before starting new code. `make migrate-down` reverses one migration and can discard data. Check the target database and backup first.

## Testing

Run `make tools` once to install the pinned linters. Use `make lint vuln` for static analysis and `make coverage` for an HTML report in `tmp/coverage.html`. Both `make test-integration` and `make coverage` use a disposable PostgreSQL 16 container on a random loopback port, apply and reverse migrations, and run the suite with the race detector. Use `make fuzz` for short JSON and email fuzz runs and `make bench` for allocation benchmarks.

## Accounts and sessions

Login returns `authentication_token` (15 minutes), `refresh_token` (30 days) and a numeric `session_id`. Post the refresh token string as `{"refresh_token":"..."}` to `/v1/tokens/refresh` without an Authorization header. Replace both credentials and session ID after every refresh. `DELETE /v1/tokens/authentication` logs out the current session.

Activated users can read and rename their profile at `/v1/me`, list or revoke sessions under `/v1/me/sessions`, change passwords with `PUT /v1/me/password` or permanently remove the account with `DELETE /v1/me`. Sensitive operations require `current_password`. Password and MFA changes revoke all sessions.

Administrators can list users in batches of 50 at `GET /v1/admin/users?after=0` and assign another user's role with `PUT /v1/admin/users/:id/role`. Roles map to read access (`reader`), read/write (`editor`) or read/write and user management (`admin`). Role changes revoke existing sessions. Bootstrap the first administrator by granting `users:manage` and `movies:write` to a verified reader using a database administrator account.

### Optional two-factor login

Provide a stable, randomly generated 32-byte key encoded as standard base64 in `GO_API_MFA_KEY` through a secret store. Back up the key separately from PostgreSQL. Losing it prevents enrolled users from signing in. Enroll with `POST /v1/me/mfa` and import the returned URI into an authenticator. Confirm with PUT, or disable with DELETE. Each request requires `current_password` and confirmation or removal also requires a fresh six-digit `code`. Login accepts the same field. Each time step can be used once. Keep the server clock synchronized. Password resets preserve the second factor. Plan identity verification and manual account recovery before enabling MFA.

## Operations

- Probe `GET /livez` for process liveness and `GET /readyz` for PostgreSQL and, when used for rate limiting, Redis with a shared one-second deadline.
- Set `GO_API_METRICS_TOKEN` to enable Prometheus scraping at `/metrics`. Supply it as a bearer token and restrict access at the network boundary.
- The API emits JSON request and audit logs to stdout with request IDs. Queries over 500 ms are logged without SQL text or arguments.
- PostgreSQL stores mail jobs with a two-minute lease. A worker sends up to five attempts per job, each with up to three SMTP attempts. Delivery is at least once and duplicates are possible. Tokens are generated at delivery time. Superseded jobs are discarded. Monitor logs for exhausted attempts. Expired tokens are removed hourly.
- Shutdown waits up to 20 seconds for HTTP requests and the mail worker. Configure the runtime with a longer grace period.

## API reference

In development open [Swagger UI](http://localhost:4000/docs) or download [the OpenAPI contract](docs/openapi.yaml) from `/openapi.yaml`. The UI loads integrity-pinned Swagger assets from jsDelivr. Both routes are disabled outside development. The specification covers session, MFA, administrator, movie and operational endpoints. Additive fields can appear in v1. Breaking changes require a new URL version.

For example, `GET /v1/movies?title=sunrise&genres=drama&page=1&page_size=20&sort=-year` returns `movies` and pagination `metadata`. Supply the decimal movie version in `X-Expected-Version` on PATCH to detect stale edits. On failure, read the stable `code` field and use `error` for a human-readable message or a field map.

```json
{"code":"validation_failed","error":{"page":"must be greater than zero"}}
```

## Deployment

Build locally with `make docker-build smoke`. See [deployment and recovery](docs/deployment.md) for the production Compose file, separate migration job, TLS termination, backup and restore. No external environment is changed by these checks.

## Performance and regression checks

`make coverage` reports both total internal statement coverage and domain coverage for auth, data, movies, users and validator. CI and tagged releases run `make coverage-target` with PostgreSQL 16, Redis, MinIO, Keycloak and Chromium. It requires 90% overall, 90% for the domain packages and 95% for the combined auth and billing services. The smaller `make coverage-ci` command retains the original local integration thresholds of 65%, 73% and 74%. CI also runs `make load-million` and fails above 500 ms p95 or 1 s p99. Integration tests include concurrent refresh attempts, session ownership, role changes, account deletion, mail retry leases and stale mail suppression. To compare handler overhead locally run the following command with the same Go version and machine before and after a change.

```sh
mise exec -- go test -run '^$' -bench=BenchmarkHealth -benchmem -count=5 ./internal/server
```

This benchmark measures the health handler and response recorder. It excludes network, middleware and database time. Protected routes fetch permissions with the token lookup on every request so revocations do not depend on a cache expiry.
MFA confirmation returns eight one-time recovery codes. Store them offline. A code can replace a login code. Sessions expire after 30 days without rotation and at most 90 days from login. Reusing an old refresh token invalidates its successor.
In production, administrator operations require enrollment in MFA. POST /v1/admin/roles accepts name and permissions. PUT /v1/admin/users/:id/role accepts a roles array or a single role. Assignments replace role membership and the three built-in direct grants.

## Federated login

Configure a trusted HTTPS OpenID Connect broker with Google, GitHub, Microsoft, Apple or WebAuthn passkeys enabled there. Set OIDC_ISSUER, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET and OIDC_REDIRECT_URL (HTTPS frontend callback). POST an empty JSON object to /v1/tokens/oidc to begin login. To link an identity, authenticate both calls with the same account and include password in the first request. Store state in the browser session, open url, verify the returned state before posting state and code to the same endpoint, with mfa for enrolled users. The API verifies PKCE, issuer, audience and nonce. Identity linking never uses email matching.
Set REDIS_URL to enable an additional shared per-IP request budget. The local token bucket remains active. Configured Redis outages return 503. Authorization always reads current database grants.

Run /app/worker with the same DB and SMTP configuration after migrations and set EXTERNAL_WORKER=true on API instances to delegate delivery. Four polling workers use row leases, scheduled due dates, priorities and exponential backoff. Inspect mail_jobs.failed_at for exhausted requests. Administrators can POST /v1/admin/jobs/:id/retry. Retrying invalidates the previous delivery token.
For forward pagination use GET /v1/movies?after=100 with ascending ID and page 1. Use the last returned ID for the next request. Metadata describes remaining matches.

For local Linux monitoring set METRICS_FILE to an absolute path containing the scrape token readable by Prometheus. Run docker compose -f monitoring/compose.yaml up -d. Prometheus listens on loopback port 9091. Grafana, Loki, Tempo and an OpenTelemetry collector are bundled in the LGTM development image. Connect Grafana to the external scraper and configure an Alertmanager receiver before relying on alerts. Restrict access to audit_events and define a retention period.
Run make client to generate the TypeScript contract and typed client in tmp/client. Install openapi-fetch in the consuming application. Movie POST supports per-user Idempotency-Key (128 bytes, one day). GET returns ETag. PATCH accepts If-Match. List responses support gzip. Breaking changes require a new major path, deprecation notice and migration guide before retiring v1.
Run make load PROFILE=smoke on Linux against a local API, or choose load, stress or soak in a dedicated test environment with GO_API_LIMITER_ENABLED=false. Supply ACCESS_TOKEN for movie requests.

POST raw PNG, JPEG or PDF to /v1/files (5 MiB maximum). Files default to private PostgreSQL storage. Use public=true for public reads or temporary=true for 24-hour expiry. GET or DELETE /v1/files/{key} by returned ID. For S3 set S3_ENDPOINT (host:port), S3_BUCKET, S3_ACCESS_KEY and S3_SECRET_KEY on API and worker. Create a private bucket first. Use docker compose --profile storage up -d minio and S3_LOCAL_HTTP=true for local testing only. S3 downloads redirect to a five-minute signed URL. Deletions remove access immediately and objects on the next cleanup cycle.
GET /v1/me/notifications returns recent new-device notices. PUT with email (boolean) and optional push subscription replaces preferences. Device detection uses the user agent. Set locale to sr for Serbian notices. Configure VAPID_CONTACT, VAPID_PUBLIC_KEY and VAPID_PRIVATE_KEY for Web Push. Set NOTIFICATION_WEBHOOK and NOTIFICATION_SECRET for a trusted HTTPS receiver. Deduplicate delivery_id values. Delivery attempts and completion times live in deliveries.

## Organizations

GET or POST /v1/organizations to list memberships or create an organization with a name. Select the organization ID in the URL on each request. Owners PUT settings, POST invitations with email and role (reader or editor) and DELETE members by user ID. Share the organization ID with invitees. They POST /v1/organizations/{id}/accept from an activated account matching the invited email within seven days. GET /v1/organizations/{id}/resources lists up to 100 records, POST with payload requires editor or owner. RLS protects organization resources with transaction-local scope. Use a non-superuser without BYPASSRLS. Legacy movies stay global and files remain account-owned.
Permanent account deletion returns 409 while the account owns organizations. An owner can permanently delete an organization and its resources with `DELETE /v1/organizations/{id}`.

## Generate an account-owned module

Run `make module name=products` from the repository root. Choose an unused lowercase plural name. The generator creates a model, validation test, service, repository, registered HTTP handler, paired migrations and OpenAPI paths. POST a JSON object with a name to `/v1/products`. GET `/v1/products?after=0` lists up to 50 owned records in ID order. GET, PUT and DELETE for a single record use `/v1/products/{id}`. Every operation requires an activated account and uses its ID for ownership.

Run `make test-module` to test the generator in a disposable copy with PostgreSQL 16. Review the generated files before applying migrations. Add domain constraints and integration tests for unauthorized access. Run `make check`, `make coverage` and `make client`. See [Contributing](CONTRIBUTING.md), [data ownership](docs/adr/0001-data-ownership.md), [security reporting](SECURITY.md) and [changes](CHANGELOG.md).

## Cursor performance

Use `GET /v1/movies?cursor=true&page_size=20` and pass `metadata.next_after` as `after` until absent. This mode keeps ID order and skips the count. Omit cursor mode for page numbers and totals.

Run `make load-local` for an isolated PostgreSQL 16 comparison with 100,000 movies, eight concurrent clients and 200 requests per mode. The in-process HTTP test includes authentication and race instrumentation. Use the separate k6 profile for network measurements. Its initial targets are p95 under 500 ms and p99 under one second.

## Request traces

Set `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` to the full OTLP/HTTP traces URL to enable batch export. The API accepts W3C traceparent and correlates request logs by trace ID. Spans carry the HTTP method and response status. Headers, URLs, request bodies and SQL arguments are excluded.

## Worker capacity

With `EXTERNAL_WORKER=true`, run `cmd/worker` separately. Set `GO_API_WORKERS` from 1 to 32 (default 4) per process. Only the first worker in each process performs periodic cleanup. Each polling cycle processes up to 16 notifications and 20 account emails per worker. Watch `corego_pending_deliveries` and `corego_failed_deliveries`. Administrators can retry a failed notification with `POST /v1/admin/deliveries/{id}/retry`.

## Feature rollout

Set `GO_API_FEATURES` to a comma-separated subset of `api-keys,dashboard,billing,quotas` and restart the API. All switches default to off. Unknown entries fail startup. Apply the migrations before enabling features and use consistent settings across replicas.

## Outgoing notification signatures

Set `NOTIFICATION_SIGNING_SECRET` on the worker to enable signing alongside existing bearer authentication. Use an independent random secret. Verify `X-CoreGo-Signature` in constant time against `v1=` followed by lowercase hex HMAC-SHA256 of the ASCII `X-CoreGo-Timestamp` (Unix seconds), a dot and the exact body bytes. Reject timestamps outside a short clock window and deduplicate by delivery ID.

For account-specific new-device notifications, configure `GO_API_USER_WEBHOOKS` on the API and worker as a JSON object keyed by decimal user ID. Each entry has a trusted HTTPS `url` and a distinct `secret` of at least 32 bytes. Keep this configuration in the secret store. PUT `/v1/me/notifications` with `webhook` set to true to opt in. Include the current `email` and `push` settings when replacing preferences. The worker checks the opt-in before delivery and signs each attempt with the account secret. Keep the global webhook separate.

## Paddle Sandbox

All billing requests use Paddle Sandbox. A public webhook URL is optional for local development.

1. Run `make setup` on a fresh checkout. For an existing local environment, copy the ten public price IDs from `.env.example` if using this project's sandbox. Replace them for a different catalog.
2. Enable `billing` in `GO_API_FEATURES`. Add `quotas` for plan enforcement and `dashboard` for the operations panel. Set `PADDLE_SANDBOX_API_KEY` locally. Grant transaction creation and read, subscription read and update, customer read, portal session creation and, for refunds, adjustment read and write access. Configure a default sandbox payment link with Paddle.js.
3. For `GO_API_ENV=development`, leave `PADDLE_SANDBOX_WEBHOOK_SECRET` blank to disable the incoming route. Run `make dev` and keep the API running for reconciliation. The API checks all subscription pages. Transaction scans use a five-minute overlap after the first pass. Each completed pass schedules another after ten minutes. Pending refunds are checked separately, including those with a missing adjustment ID.
4. For signed deliveries, configure the sandbox destination at the public HTTPS path `/v1/webhooks/paddle` and store its secret in `PADDLE_SANDBOX_WEBHOOK_SECRET`. This setting is required outside development when billing is enabled. Subscribe to transaction and subscription events, including trials and failed payments, and to `adjustment.created` and `adjustment.updated`. Keep clocks synchronized. Review [checkout transactions](https://developer.paddle.com/api-reference/transactions/create-transaction/) and [signature verification](https://developer.paddle.com/webhooks/about/signature-verification/).

| Plan | Price ID setting | Sandbox price | Free trial |
| --- | --- | --- | --- |
| monthly | `PADDLE_SANDBOX_PRICE_ID` | USD 10 monthly | None |
| annual | `PADDLE_SANDBOX_ANNUAL_PRICE_ID` | USD 100 annually | None |
| business | `PADDLE_SANDBOX_BUSINESS_PRICE_ID` | USD 20 per member monthly | 14 days |
| enterprise | `PADDLE_SANDBOX_ENTERPRISE_PRICE_ID` | USD 50 per member monthly | 14 days |
| business_annual | `PADDLE_SANDBOX_BUSINESS_ANNUAL_PRICE_ID` | USD 200 per member annually | 14 days |
| enterprise_annual | `PADDLE_SANDBOX_ENTERPRISE_ANNUAL_PRICE_ID` | USD 500 per member annually | 14 days |

Annual team plans cost the equivalent of ten monthly payments per member. For example, three Business seats cost USD 600 per year before tax. The owner can request them with `{"plan":"business_annual","seats":3}`. The subscription response keeps `tier` for capacity checks and includes `plan` for the catalog name when the price is recognized.

The sandbox team prices require a test payment method. Paddle controls the trial and billing dates. As an activated organization owner, POST `/v1/me/checkout?organization=ID` with `{"plan":"business","seats":3}` and open the returned checkout URL. Omitting seats uses current membership, including the owner. An explicit count below current membership or above the plan limit returns 422. The default limits are 250 for Business and 1,000 for Enterprise. To increase capacity, PUT the plan and seat count to `/v1/me/subscription?organization=ID` before adding members. Seat changes use next-period proration. During checkout the reserved seats also limit new memberships. Automatic seat updates are off by default.

Use PUT `/v1/me/subscription/auto-seats?organization=ID` with `{"enabled":true}` to opt in. For an active Business or Enterprise subscription the API then adjusts the quantity to match membership. Paddle applies proration to the next billing period. Disable the option before buying spare seats for future invitations. Trial, paused and overdue subscriptions skip automatic changes.

When a team with automatic updates has no spare seat, POST `/v1/organizations/{id}/accept` can return 202 and `Retry-After: 10`. The invitation stays pending while the API requests capacity. Retry the same invitation after the indicated delay. A 200 response confirms membership once the provider has confirmed the seat. An expired or revoked invitation no longer reserves capacity. Overlapping plan changes can return 409. An immediate seat reduction reserves the lower limit before contacting Paddle.

Include a future RFC 3339 `effective_at` within one year in PUT `/v1/me/subscription` to schedule a plan change. The API stores the request locally and submits it to Paddle when due. GET on the same path shows `scheduled_plan` and `auto_seats`. Replace a queued or rejected change with another dated PUT on the original subscription path. DELETE `/v1/me/subscription/schedule` removes it. Only one replica claims a change. A submission with an uncertain outcome stays pending for verification against provider snapshots. Check the provider before intervening.

GET `/v1/me/subscription/changes?organization=ID` returns the latest 100 plan request events, including automatic adjustments. Send the last ID as `before` for the next page. Migration 58 imports outstanding requests and starts recording subsequent transitions. For personal subscriptions, omit `organization`.

POST `/v1/me/subscription/pause` on an active subscription requests a pause at the next billing period. Keep checking the subscription for confirmation. POST `/v1/me/subscription/uncancel` reverses a scheduled cancellation. POST `/v1/me/subscription/resume` resumes a paused plan immediately and can start a new billed period. DELETE `/v1/me/subscription` cancels paused plans immediately. Otherwise cancellation is scheduled for period end. Pass the organization parameter for team plans and a fresh MFA code when enrolled.

Checkout links are reused for 30 minutes for the same selection. A definitive rejection releases the reservation. Ambiguous results remain reserved for reconciliation. Maintenance clears expired links and removes mappings for confirmed rejections and cancellations after 90 days. It keeps mappings needed for later subscription and payment events.

- An organization can claim one trial. After a trial, checkout returns 409 unless the owner explicitly accepts a paid checkout with `"skip_trial":true`. Configure `PADDLE_SANDBOX_BUSINESS_RENEWAL_PRICE_ID` and `PADDLE_SANDBOX_ENTERPRISE_RENEWAL_PRICE_ID` for monthly prices without a trial. Set `PADDLE_SANDBOX_BUSINESS_ANNUAL_RENEWAL_PRICE_ID` and `PADDLE_SANDBOX_ENTERPRISE_ANNUAL_RENEWAL_PRICE_ID` to the corresponding yearly prices without a trial. Plan changes and previews also use these prices.
- POST `/v1/me/subscription/preview?organization=ID` with the proposed plan and seats to review next-period proration before PUT. GET `/v1/me/subscription/history?organization=ID` returns up to 100 recent snapshots with status, time, tier and seat count. Older records can have missing tier or seat data.
- GET `/v1/me/subscription` with the same organization parameter to check access. An active or trialing subscription needs a recognized price and an unexpired period. A previously active subscription moving to `past_due` retains access for `GO_API_GRACE_DAYS` days from the first overdue event. The default is 3 and the valid range is 0–30. Set 0 to disable the grace period. Repeated overdue events preserve the original deadline.
- The worker checks once per minute for recent failed or overdue payments and for trials ending within 72 hours. A final reminder includes the plan and expiry during the last 24 hours. The two reminders are spaced at least 12 hours apart. It records deduplicated in-app notices and queues deliveries according to preferences. The billing portal remains available to resolve overdue payments.
- Personal payments and invoices omit `organization`. Include `?organization=ID` as the owner for team payments, invoice links and usage. Cursors apply within the same scope. Reconciliation resolves older payments whose organization is ambiguous. They stay hidden from account listings until resolved.
- GET `/v1/me/usage?organization=ID` reports organization usage and seat limits. The paid seat count applies to team membership even when optional quotas are disabled. Existing members and records survive a downgrade.
- Open checkouts, uncanceled subscriptions, pending refunds and owned organizations block account deletion. Both user and administrator deletion paths check these conditions.

Run `make paddle-test` for a local checkout and subscription lifecycle test with provider fixtures and disposable PostgreSQL. It does not use a live key, send payment requests or verify delivery from an external Paddle destination.

### Temporary HTTPS checks

`make paddle-tunnel` starts a disposable PostgreSQL 16 database and a loopback server that accepts only the signed webhook route. It requires a configured ngrok CLI. Create a simulation-only Paddle Sandbox notification destination for `subscription.created` at the printed URL. Write its secret privately to the indicated file and run a simulation within six minutes. The test checks the signature and verifies that processing cleared the saved payload. Delete the destination after the run. The script closes the tunnel and removes the private temporary directory.

For a full trial test, choose a team plan via `COREGO_CHECKOUT_TIER` (default `business`) and set `COREGO_CHECKOUT_PRICE` to its matching Sandbox price with a 14-day trial before starting `make paddle-tunnel`. For example, pair `enterprise_annual` with the annual Enterprise trial price. Use a temporary Sandbox platform destination for `subscription.created`, `subscription.trialing`, `transaction.paid` and `transaction.completed`. Copy the private JSON object from the indicated scope file into the new one-seat transaction's `custom_data`. Provide that transaction ID and a temporary Sandbox client-side token through `PADDLE_TEST_TRANSACTION` and `PADDLE_TEST_CLIENT_TOKEN` in a second terminal. Run `make paddle-checkout`. Chromium uses [Paddle's sandbox test fixture](https://developer.paddle.com/sdks/sandbox/) and the receiver checks the trial and completed payment on the reserved organization. Cancel the test subscription immediately, revoke the temporary client token and delete the notification destination when finished. Never use a live account for this test.

### Personal payments and limits

For personal checkout, omit the organization parameter. Set both `PADDLE_SANDBOX_COUPON` and `PADDLE_SANDBOX_DISCOUNT_ID` to accept one configured code. The Pro example uses `{"plan":"annual","coupon":"COREGO10"}` for 10% off the first payment. POST `/v1/me/portal` opens customer self-service. GET `/v1/me/payments` lists account payments in minor units. Use the last transaction ID as `before` to continue. GET `/v1/me/payments/{id}` returns an invoice link for a completed payment.

The optional `quotas` switch uses the `plan_limits` table. Free and Pro defaults are 3/30 organizations, 100/1,000 resources, 5/50 members and 100 MiB/1 GiB per account. GET `/v1/me/usage` reports usage. Downgrades preserve existing records. To page resources, pass the returned `next_before` as `before`. Owners can manage invitations, define roles, assign membership permissions and review the organization audit history. Resolve open billing commitments before transferring ownership.

## Account security and operations

- GET `/v1/me/security` lists the most recent 100 recorded device, failed login and password change events. Password contents are never included. Five unsuccessful password attempts trigger an alert. Repeated alerts are deduplicated in ten-minute windows.
- For MFA-enrolled accounts, send a new authenticator or unused recovery code in `X-MFA-Code` when issuing or rotating keys, linking identities, adding or deleting passkeys, changing passwords or email, deleting accounts or organizations, transferring ownership, changing or canceling subscriptions, managing coupons or requesting refunds. A missing or invalid code returns 401 with `X-MFA-Required: true`. Browsers on configured origins can read this header and `Retry-After`.
- For a managed API key, store the issued key in a mode 0600 file inside a private mode 0700 directory. Set `COREGO_KEY_FILE` to its absolute path and run `go run ./cmd/rotate-key` with the database environment. Use `COREGO_KEY_WATCH=true` for checks every 12 hours. A valid key within five days of expiry rotates to a fresh 30-day key. A private pending file allows recovery if publication is interrupted. Arrange for the consuming application to reload the file after replacement.

- Set `GO_API_BRAND` consistently on the API and worker to customize the panel, mail templates and issuer for new TOTP registrations. Use up to 60 letters, numbers, spaces, periods, underscores or hyphens, starting with a letter or number. Configure `SMTP_SENDER` separately. The `sr` locale selects Serbian mail.
- To rotate the MFA key, put the old key in `GO_API_PREVIOUS_MFA_KEY` and the new key in `GO_API_MFA_KEY` across the installation. Successful TOTP verification re-encrypts the secret. Keep the previous key available until all enrolled users have migrated or re-enrolled. Inactive accounts and recovery-code logins can still depend on the old key.
- DELETE `/v1/me/sessions` revokes all sessions. GET `/v1/me/consents` lists decisions. POST a `purpose` of `analytics` or `marketing`, a `policy_version` and a boolean `granted` to record or withdraw consent. Apply those decisions in each consuming integration.

- Set `WEBAUTHN_RP_ID` to the relying party domain and `WEBAUTHN_ORIGIN` to the exact HTTPS origin. Begin enrollment with POST `/v1/me/passkeys` and the account password. Begin discoverable login with POST `/v1/tokens/passkey`. Finish on the same path with PUT, sending the ceremony ID, browser credential JSON and any required MFA code.
- POST `/v1/me/devices` with a label and password over HTTPS to recognize a browser for 30 days. Recognition controls login alerts. MFA still applies. List devices with GET and remove one with DELETE `/v1/me/devices/{id}`.
- Set `CLAMD_ADDR` to a private clamd host and port to scan uploads. Scanner failures then block uploads. Set `GO_API_AUDIT_DAYS` to expire account and organization audit records in hourly batches. Zero keeps them indefinitely.
- POST `/v1/me/exports` returns a job ID. Poll GET `/v1/me/exports/{id}` until done and request parts 1 through the reported count using `?part=N`. Each part contains up to 500 logins. Exports expire after 24 hours. Keep a worker running for exports and maintenance.
- With Redis configured, movie list pages are cached for 30 seconds using a database revision changed in the same transaction as each movie write. This prevents stale pages from reappearing after a cache outage. With OTLP enabled, API and worker traces include database and delivery operations without SQL arguments.

## Operations panel

Enable `dashboard` and open `/admin` over HTTPS. The public page contains only the sign-in interface. Use a short-lived access token with `users:manage` and enable MFA in production. The panel supports account search, activation, role changes, organization management, payment totals by currency, latency charts, audit history, feature controls and queue monitoring. Retry buttons requeue individual failures. Locking the panel clears local state without revoking the server session.

The performance view refreshes every 15 seconds while visible. Administrators can inspect endpoint counts, errors, queue state, permission history, subscriptions, plan limits and payment records, revoke individual sessions or keys and replay pending verified events. Successful events retain a deduplication record and clear the stored payload. MRR and ARR are estimates from active subscription prices and quantities in minor units by currency. Churn measures currently canceled subscriptions among those recorded as active 30 days ago.

Use the read-only permissions `admin:reports`, `admin:operations` and `admin:audit` to delegate financial reports, service and queue inspection, or audit and configuration history. Full administration still requires `users:manage`. GET `/v1/admin/console/access` reports the current mode and allowed sections. Production and staging require MFA enrollment for all of these permissions.

The panel supports English and Serbian Latin. Select 1–50 other accounts to lock, unlock or revoke sessions in one transaction. PUT `/v1/admin/console/bulk` accepts `ids` and `action` set to `lock`, `unlock` or `revoke`. Duplicate, missing or deleted targets roll back the entire operation. GET `/v1/admin/console/configuration` shows plan limits, coupons and feature changes with actor and previous values. Audit retention applies to this history. The subscription view includes occupied seats and filters by status, tier and ID. The queue views show attempts, deadlines and failure categories. Service health reports database and Redis availability, SMTP TCP reachability and how recently Paddle synchronization completed. The endpoint view and `corego_route_slow_sql_total` report operations lasting at least 500 ms by normalized route. No SQL parameters or request identifiers appear in metric labels.

The Growth chart shows monthly registrations over the current and previous eleven UTC months. The Monthly payments view charts gross payments separately for each currency. The monthly and subscription views accept inclusive UTC dates in `from` and `to` as `YYYY-MM-DD`. Subscription dates refer to the latest provider event. Each administrator can save up to 20 private filters by label. Reusing a label replaces its settings. GET `/v1/admin/console/filters` lists them. PUT to the same route with `action` set to `save` or `remove` and a `filter` object containing the label. For example, to save a view of active Business subscriptions, send the following body.

```json
{
  "action": "save",
  "filter": {
    "label": "Active Business",
    "section": "subscriptions",
    "state": "active",
    "q": "business"
  }
}
```

Open account details to review roles, active session count, ten recent login times and up to twenty recent audit events. Organization details show resource usage and limits for the selected team. These views require full administrator access. They are also available through GET `/v1/admin/console/account?q=USER_ID` and GET `/v1/admin/console/capacity?q=ORG_ID`.

Monthly payments are grouped by currency and last transaction update month in UTC for the last 12 months. Gross, approved local refunds and net are in minor units. Net excludes processor fees. Approved refunds use the actual adjustment total when provided, with the original requested amount as a fallback. Tax, fees and original provider earnings are reported separately. Missing totals yield null fields and an incomplete count. Treat these as operational estimates.

CSV export follows all pages of the selected filter. A browser worker formats rows and escapes spreadsheet formulas while the panel displays progress. Keep the tab open until the download starts. Cancel the export to discard the pending file. Data can change as pages are retrieved.

Use the Coupons view or PUT `/v1/admin/console/coupons` with `code`, `discount` and `enabled` to map a local code to an existing Paddle Sandbox discount. Codes are case-insensitive. A disabled local mapping overrides a matching environment coupon. Paddle enforces the discount's terms.

A sandbox refund requires a completed payment and a reason. For a partial refund, include the provider transaction item ID as `item` and a positive integer `amount` in minor units in PUT `/v1/admin/console/refunds`. Omit both for a full refund. One request can be pending at a time. A definite provider rejection permits correction. Supply a distinct `Idempotency-Key` header of up to 128 bytes per partial request and reuse it on retries. Further partial refunds after approval require a key. Their combined amount must fit the original payment. Full refunds are blocked after partial approval. Migration 50 refuses to downgrade if multiple refund records exist for one payment. Archive that history before reverting. If a provider response is interrupted, the reconciler looks up the adjustment by ID or by payment and the reference embedded in the reason, following result pages as needed. It never repeats the refund POST. Review unresolved requests in Paddle before taking further action.

GET `/v1/admin/console/review` lists unresolved plan changes, refunds and payments at least 30 minutes old. Page with `after_subscription` using the last row ID. With billing enabled, send the row ID as `name` in PUT `/v1/admin/console/review` with a fresh factor when enrolled. This reads the provider record and reconciles confirmed outcomes. It never repeats a charge, plan change or refund. If the row remains, inspect the transaction in Paddle before deciding how to proceed.

The API retries pending verified Paddle events up to eight times with exponential backoff. Check the alert rules in `monitoring/alerts.yml` for stale synchronization, exhausted events, unresolved changes and failed deliveries. Configure a receiver in Alertmanager for external notifications.

## Developer tools

- Run `make test-all` for local checks, race detection, full coverage, SDK generation, browser tests, Docker smoke tests, the movie and account scale checks, service interruptions and the one-hour load profile. Set `SKIP_SOAK=1` to run the shorter suite when endurance testing is scheduled separately. The identity tests reuse or start the local identity service on port 8180.
- Run `make load-million` for a standalone test with disposable PostgreSQL 16. Both cursor and page reads use eight concurrent workers and 200 requests per mode. The unfiltered page count comes from a transactionally maintained total. Filtered searches keep exact query-specific counts.
- Run `make verify-migrations` to check migration file pairs, upgrade a populated version 56 database, roll it back and upgrade it again. This also restores a backup to a second disposable database, compares schema, data and sequences, then exercises the seat count function and plan history trigger.
- Run `make load-users` to create one million accounts and 250,000 subscriptions on isolated PostgreSQL 16. Eight workers share 200 account page reads and 200 subscription page reads. Results report p95 and p99 of dashboard model reads, excluding HTTP and network overhead to the API.
- Run `make load-accounts` for isolated registration and login traffic on two API replicas with two worker processes, PostgreSQL, Redis and Mailpit. This test uses local subscription fixtures on a network without external access. It stops one API during writes, interrupts Redis and PostgreSQL separately, retries with the same idempotency keys and verifies the final row count.
- Run `make sdk-test` for generated Go, Python, JavaScript and TypeScript clients against a loopback fixture. The suite checks authenticated checkout, previews, immediate and scheduled changes, seat updates, pause, resume, cancellation, plan history, payments and portal access. It requires Python venv support. CI and release builds run this check.
- Run `make sdk` with Docker, Node.js, Python and Go to generate Go, Python, JavaScript, Postman and HTML files in `tmp/sdk` and TypeScript in `tmp/client`. Use the development-only `/docs` playground for interactive requests. API routes use `/v1`. Pull requests check the contract against the base branch. Tagged releases attach SDK archives.
- Run `scripts/corego` for CLI usage. Configure `COREGO_URL` and provide a short-lived `COREGO_TOKEN` through the environment for administrator commands. Use `scripts/corego list queue` to inspect pending work.
- Run `make browser` to exercise the panel and passkey authentication in Chromium. Run `ISOLATED_LOAD=smoke make docker-build smoke` for a temporary API, PostgreSQL, Mailpit, backup restore and authenticated k6 requests. Other profiles are `load`, `stress` and `soak` (one hour). Only the isolated load container disables rate limiting. The manual GitHub workflow runs the same profiles.

## Integration access

With `api-keys` enabled, use an activated reader's bearer token to POST `/v1/me/keys`. Choose `?scope=list`, `?scope=details` or the default `read`. PUT `/v1/me/keys/{id}` rotates the key. Store the returned `api_key.key` immediately. Supply it alone in `X-API-Key` for GET requests to `/v1/movies` and `/v1/movies/{id}`. GET `/v1/me/keys` lists active IDs and expiration dates. DELETE `/v1/me/keys/{id}` revokes an owned key. Up to ten active keys are allowed. Each expires after 30 days or when the user version changes, including name or password changes.

## Direct object storage uploads

Configure a private S3 bucket with a lifecycle rule to expire abandoned objects under `staging/` after one day. Allow browser form POSTs only from your application origin. POST `/v1/me/uploads` with an activated account. Submit all returned `upload.fields` followed by the file as the last multipart field named `file` to `upload.url` within five minutes. Keep the form private. PUT `/v1/me/uploads` with `{"ticket":"..."}` within 15 minutes of upload. The API reads the staged bytes, checks the format and configured scanner, then saves a separate object and applies the quota. Only the final file ID is usable for downloads. The staging limit is 32 MiB with two concurrent finalizations per API process. Configure the scanner and container memory accordingly. Each ticket can be consumed once across replicas. The worker reclaims expired staging objects and abandoned writes tracked since migration 52. Keep the bucket lifecycle policy for older objects and for outages. Request a new form after a failed validation.
