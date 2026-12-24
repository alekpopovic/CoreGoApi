import {api} from '../../tmp/client/client';

export async function checkConsoleAndSeats(base: string) {
  const client = api(base, "fixture");
  const {data} = await client.GET("/v1/admin/console/{section}", {
    params: {path: {section: "access"}},
  });
  if (data?.administrator !== false || data.sections?.[0] !== "monthly") {
    throw new Error("Unexpected operator access");
  }
  const query = {organization: 17};
  const params = {query, header: {"X-MFA-Code": "fixture"}};
  const body = {plan: "enterprise_annual", seats: 3} as const;
  const success = ({response}: {response: Response}) => {
    if (!response.ok) throw new Error("Subscription response " + response.status);
  };
  success(await client.POST("/v1/me/checkout", {params: {query}, body}));
  success(await client.POST("/v1/me/subscription/preview", {params: {query}, body}));
  success(await client.PUT("/v1/me/subscription", {params, body}));
  success(await client.GET("/v1/me/subscription/changes", {params: {query}}));
  const scheduled = await client.PUT("/v1/me/subscription", {
    params, body: {...body, effective_at: "2030-06-15T14:30:00Z"},
  });
  if (scheduled.data?.change !== "scheduled") throw new Error("Plan schedule failed");
  success(await client.DELETE("/v1/me/subscription/schedule", {params}));
  success(await client.POST("/v1/me/subscription/pause", {params}));
  success(await client.POST("/v1/me/subscription/resume", {params}));
  success(await client.DELETE("/v1/me/subscription", {params}));
  success(await client.POST("/v1/me/subscription/uncancel", {params}));
  success(await client.GET("/v1/me/subscription/history", {params: {query}}));
  success(await client.GET("/v1/me/payments", {params: {query}}));
  success(await client.POST("/v1/me/portal", {params: {query}}));
  const result = await client.PUT("/v1/me/subscription/auto-seats", {
    params: {query: {organization: 17}, header: {"X-MFA-Code": "fixture"}},
    body: {enabled: false},
  });
  if (result.data?.message !== "updated") throw new Error("Seat update failed");
}
