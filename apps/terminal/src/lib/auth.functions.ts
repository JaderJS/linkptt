import { createServerFn } from "@tanstack/react-start";

import { getTerminalUser } from "./auth.server";

export const getCurrentTerminalUser = createServerFn({
  method: "GET",
}).handler(async () => {
  return getTerminalUser();
});
