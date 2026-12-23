# ADR 0001 — Data ownership

Accepted

The original movie catalog uses shared read and write permissions. Existing rows have no tenant identifier. Assigning them to the first organization would expose records to arbitrary members.

Keep movies shared. Files and generated records belong to a user. Scope every private lookup and mutation to the authenticated account. File owners can explicitly publish downloads.

Organization resources use an independent namespace. Verify membership in the same transaction that sets the PostgreSQL organization identifier. Keep the explicit organization predicate alongside row-level security. Run the application with a role without superuser or BYPASSRLS privileges. A missing membership returns 404. Insufficient privileges within a membership return 403.

An owner must explicitly delete an organization before permanently closing their account. The database protects ownership even if a concurrent request creates an organization during account deletion.

Moving a shared or account-owned module into this namespace requires a migration plan for ownership, access tests across organizations and a compatibility decision for existing URLs.
