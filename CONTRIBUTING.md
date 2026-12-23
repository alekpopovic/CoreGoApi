# Contributing

Use Go 1.27.5 through mise and a disposable PostgreSQL 16 database. See [the setup instructions](README.md). Keep credentials outside the repository.

1. Choose the ownership model using [ADR 0001](docs/adr/0001-data-ownership.md).
2. For a new account-owned resource, run `make module name=products` from a clean checkout. Review the route, migration number, generated repository and validation before extending them.
3. Update the OpenAPI contract and add tests for success, invalid input, missing records and access from another account.
4. Run `make check`, `make lint` and `make coverage`. The coverage script starts a temporary container and exercises both migration directions. Use `make docker-build smoke` for image or deployment changes.
5. Describe compatibility, operational setup and rollback risks in the pull request. Document user-visible changes in [the changelog](CHANGELOG.md).

Report sensitive issues through [the private reporting process](SECURITY.md).
