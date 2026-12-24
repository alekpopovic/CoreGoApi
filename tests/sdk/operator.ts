import {api} from '../../tmp/client/client';

export async function checkConsoleAndSeats(base: string) {
  const client = api(base, "fixture");
  const {data} = await client.GET("/v1/admin/console/{section}", {
    params: {path: {section: "access"}},
  });
  if (data?.administrator !== false || data.sections?.[0] !== "monthly") {
    throw new Error("Unexpected operator access");
  }
  const result = await client.PUT("/v1/me/subscription/auto-seats", {
    params: {query: {organization: 17}, header: {"X-MFA-Code": "fixture"}},
    body: {enabled: false},
  });
  if (result.data?.message !== "updated") throw new Error("Seat update failed");
}
