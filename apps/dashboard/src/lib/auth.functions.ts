import { createServerFn } from "@tanstack/react-start";

import { getDashboardUser } from "./auth.server";

export const getCurrentDashboardUser = createServerFn({
  method: "GET",
}).handler(async () => {
  return getDashboardUser();
});
