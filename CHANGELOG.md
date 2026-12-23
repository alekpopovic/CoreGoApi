# Changelog

## Unreleased

- Added refresh replay detection, MFA recovery codes, multiple roles, account settings, verified email changes and broker-based login.
- Added optional Redis rate limits, standalone mail workers, retry controls, audit events and monitoring configuration.
- Added movie cursors, conditional updates, idempotent creation and a TypeScript client generation target.
- Added private files, notification preferences, organization invitations and scoped resources. Permanent account deletion now requires removing owned organizations first.
- Added a module generator, k6 profiles, backup checks and a tagged release workflow.

Apply migrations through 000020 before deploying the API and worker. Review [deployment instructions](docs/deployment.md) and [optional services](README.md). Rolling back schema changes can discard new records. Back up the database first.
