import createClient from "openapi-fetch";
import type { paths } from "./schema";

export function api(baseUrl: string, token?: string) {
  return createClient<paths>({ baseUrl, headers: token ? { Authorization: "Bearer " + token } : {} });
}

// Keep the raw client available for response headers and all generated routes.
export function account(baseUrl: string, token: string) {
  const client = api(baseUrl, token);
  return {
    client,
    checkout(plan: "monthly" | "annual" | "business" | "enterprise" | "business_annual" | "enterprise_annual", coupon?: string, organization?: number, seats?: number, skip_trial?: boolean) {
      return client.POST("/v1/me/checkout", {
        params: { query: { organization } },
        body: { plan, coupon, seats, skip_trial },
      });
    },
    payments(before?: string) {
      return client.GET("/v1/me/payments", { params: { query: { before } } });
    },
    startExport() {
      return client.POST("/v1/me/exports");
    },
    exportPart(id: number, part = 0) {
      return client.GET("/v1/me/exports/{id}", {
        params: { path: { id }, query: { part } },
      });
    },
  };
}
