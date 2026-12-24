# Deployment and recovery

## Release

Apply migrations through 000048. Migration 000046 takes a movie table write lock while initializing the exact total and installs ordered indexes. Estimate lock duration on a copy of the target database before a large rollout. Check for oversized legacy titles before building the title index. Do not run concurrent imports during this migration.

Migration 000043 separates payment ownership and schedules a transaction rescan. Leave the reconciler running until the transaction and subscription scans complete. Review any payments that still lack an organization scope before exposing financial reports. Keep a backup from before the migration. Rolling back the lifecycle tables discards trial claims, local coupons and refund correlation metadata.


1. Run `make check`, `make coverage-target` and `make docker-build smoke`. The smoke test creates a private Docker network, checks an actual registration in Mailpit, and restores a PostgreSQL dump into an empty database.
2. Tag the tested image with its Git commit. Use that immutable reference or digest for `API_IMAGE` on the target host. The runtime is a read-only scratch image with a numeric user, CA certificates, migration files and statically linked binaries.
3. Use a separate PostgreSQL 16 instance. Set `GO_API_DB_DSN` to the runtime connection URL. For a remote database use TLS with certificate verification. Set `MIGRATION_DSN` for a separate schema owner able to create citext. Grant the application role access to the application tables and sequences. Back up the database before migrating.
4. Inject the database URLs, SMTP settings and stable MFA key from the deployment secret store. Supply `SMTP_HOST`, `SMTP_PORT`, `SMTP_SENDER` and any required credentials. Verify mail delivery with the provider. Restrict Docker daemon access. Avoid printing resolved Compose configuration.
5. On a dedicated host run the commands below. The one-off migration must succeed before the API starts. For incompatible schema changes, drain traffic and stop the previous release first.

```sh
docker compose -f deploy.yaml config -q
docker compose -f deploy.yaml run --rm migrate
docker compose -f deploy.yaml up -d --wait api
curl -fsS http://127.0.0.1:4000/readyz
```

Place a TLS reverse proxy in front of the loopback listener. Restrict metrics to the monitoring network. Configure trusted forwarding and allowed browser origins explicitly. Keep this deployment at one replica when relying on in-process rate limits. Use a shared gateway limit before scaling. Allow 25 seconds to stop. Ensure the previous image and an independently stored backup remain available.

## Backup and restore

Use the PostgreSQL 16 client tools against the intended instance with `PGHOST`, `PGUSER`, `PGDATABASE` and a protected password file. Restrict permissions, encrypt archives at rest and copy them off-host. Retain the application MFA key separately.

```sh
umask 077
mkdir -p backups
archive="backups/corego-$(date -u +%Y%m%dT%H%M%SZ).dump"
pg_dump --format=custom --file="$archive"
pg_restore --list "$archive" >/dev/null
createdb corego_restore_check
pg_restore --exit-on-error --no-owner --no-privileges --dbname=corego_restore_check "$archive"
psql --dbname=corego_restore_check -c 'TABLE schema_migrations'
```

Use a fresh, isolated database for every restore drill. Verify the migration version, row counts and permissions. Keep SMTP disabled during verification. Before resuming service on a restored copy, reconcile queued emails and invalidate restored sessions and recovery tokens. Review any factor or account changes since the snapshot.

For an application rollback, redeploy the previous image only if the schema is compatible. A rollback of migration 8 requires zero enabled authenticators. Check this before running any rollback. PostgreSQL migrations can remove data. Prefer a forward fix or a verified restore when rollback would lose data. Recheck readiness and run authenticated smoke tests before switching traffic.

Schedule scripts/backup.sh daily with protected libpq credentials. Copy successful archives off-host. A logical dump alone cannot provide point-in-time recovery. Enable continuous WAL archiving and periodic physical base backups via the database operator. Restore to an isolated host and verify the desired recovery timestamp before failover. Set GO_API_DB_MAX_OPEN_CONNS so all replicas and workers together leave a reserve for migrations and administration. Run scripts/plans.sql on representative staging data.

The release workflow runs on protected vMAJOR.MINOR.PATCH tags only. Before tagging, configure environment approvals for production and dedicated trusted runners labeled corego-staging and corego-production with GHCR pull access, authenticated gh, Docker Compose and /etc/corego/runtime.env. Publish only backward-compatible migrations through this path. Rollback switches the image and leaves the database intact. GitHub attestations sign the image provenance. Grant packages and attestation permissions on the repository.

### Automated restore drill

Run `scripts/backup.sh` using the source libpq environment. Schedule it with a restricted service account on the backup host. Use a separate PostgreSQL 16 recovery instance with the target libpq environment and run `scripts/restore.sh /secure/path/backup.dump corego_recovery`. Use a trusted archive. The script creates a fresh database, restores in one transaction and checks the users table. Existing databases are refused. A failure may leave the new database empty for inspection. Reapply grants and verify counts before any traffic switch. Test independently stored object files and the MFA key separately.

## Optional Kubernetes rollout

Use a separate Terraform state, Kubernetes context and database per environment. Create the namespace `corego-staging` or `corego-production` and provision two secrets there before installing. Put the runtime environment and restricted database credentials in `corego-runtime`. Put the migration database credential in `corego-migration`. Both use the variable name `GO_API_DB_DSN`. Configure shared Redis for rate limiting across replicas. Set the same application secrets on all pods. The chart exposes only a ClusterIP service. Terminate HTTPS at your ingress.

Set Terraform variables `environment`, `image`, `kubeconfig` and `context`. Use a verified image digest. Review `terraform -chdir=infra plan` before applying. The release runs migrations first, then rolls API and worker deployments independently. An unsuccessful Helm upgrade rolls back workloads. Database migrations remain applied, so schema changes must work with both application versions during rollout. Configure replica counts with Helm values `apiReplicas` and `workerReplicas`. Ensure connection limits accommodate the extra rolling-update replicas.

### Custom API domains

Ingress is disabled by default. For a dedicated host, set the Helm values or Terraform object `ingress` with `host`, `tlsSecret` and optionally `className`. Point the exact DNS name at the ingress controller, provision its TLS secret in the application namespace and enforce HTTPS on the controller. The chart forwards only `/v1` and `/admin`. Keep probes and metrics internal. Set the WebAuthn relying party, callback URL and CORS origins for that deployment. A domain alone does not isolate account data. Use separate deployments and databases for independent installations.

## Local telemetry

Import `monitoring/dashboard.json` in Grafana and select the Prometheus instance scraping the API. The dashboard uses normalized route names and the count of database operations taking at least 500 ms. Review `monitoring/alerts.yml` and configure a receiver in Alertmanager.

To collect local logs, direct the JSON standard output of the API and worker to `api.log` and `worker.log` in a dedicated, access-restricted directory. Set `COREGO_LOG_DIR` to its absolute path and set `METRICS_FILE` as described in the README. Start the stack with `docker compose -f monitoring/compose.yaml --profile logs up -d`. The Alloy collector mounts the directory read-only and writes selected fields to the bundled Loki service. Search for `{service_name=~"corego-api|corego-worker"}` and filter by trace ID. Keep request paths, untrusted messages and credentials out of the message field. Rotate the source files and configure storage retention separately.
