# Changelog

## Unreleased

- Added refresh replay detection, MFA recovery codes, multiple roles, account settings, verified email changes and broker-based login.
- Added optional Redis rate limits, standalone mail workers, retry controls, audit events and monitoring configuration.
- Added movie cursors, conditional updates, idempotent creation and a TypeScript client generation target.
- Added private files, notification preferences, organization invitations and scoped resources. Permanent account deletion now requires removing owned organizations first.
- Added a module generator, k6 profiles, backup checks and a tagged release workflow.

- Added organization billing, seat limits, sandbox trials, signed event replay, incremental payment reconciliation, refund tracking and recurring revenue estimates.
- Added MFA key rotation, identity rate limits, custom role isolation, consent history, account webhooks and branded English and Serbian mail.
- Added direct S3 uploads, durable movie cache revisions, an operations panel, browser tests, SDK archives and isolated stress and recovery checks.
- Added optional Helm and Terraform deployments, ingress, Grafana panels and local Alloy log collection.

- Added scoped payments and invoices, plan previews, trial and overdue notices, paid return prices, one-time trial claims, grace periods, seat history and partial refund recovery.
- Added step-up MFA, security events, managed API key rotation and a development OAuth server with a signed SAML broker.
- Added monthly financial views, coupon controls, bilingual operations, CSV export, route-level SQL timing and large movie table tests.
- Added an isolated local development stack with repeatable fixtures, guarded reset and full browser integration checks.

Apply migrations through 000048 before deploying the API and worker. Review [deployment instructions](docs/deployment.md) and [optional services](README.md). Rolling back schema changes can discard new records. Back up the database first.
