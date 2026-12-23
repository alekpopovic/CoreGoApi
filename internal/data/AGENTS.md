# Persistence changes

- Pass the request context, bound query time and parameterize values. Use the transaction handle throughout a multi-step write.
- Check ownership on reads and mutations. Keep organization scope transaction-local. Preserve optimistic version checks and distinguish missing records from conflicts.
- Add paired numbered migrations. Test both directions and concurrent writes against disposable PostgreSQL 16.
