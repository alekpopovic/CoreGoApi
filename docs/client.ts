import createClient from "openapi-fetch";
import type { paths } from "./schema";

export function api(baseUrl: string, token?: string) {
  return createClient<paths>({ baseUrl, headers: token ? { Authorization: "Bearer " + token } : {} });
}
