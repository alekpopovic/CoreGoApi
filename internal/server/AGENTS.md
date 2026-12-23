# HTTP changes

- Register routes in the router or an explicitly mounted module. Keep public routes deliberate and document optional authentication.
- Apply activation, permission and ownership checks before exposing private records. Exercise cross-account access with the integration fixture.
- Use the existing JSON and error helpers. Keep the OpenAPI document, generated client inputs and HTTP tests in sync.
- Never log authorization headers, one-time codes, OAuth callbacks or uploaded content.
