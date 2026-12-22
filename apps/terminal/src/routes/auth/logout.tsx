import { createFileRoute } from "@tanstack/react-router";

import { env } from "#/env";
import { destroyTerminalSession } from "#/lib/auth.server";

export const Route = createFileRoute("/auth/logout")({
  server: {
    handlers: {
      POST: async ({ request }) => {
        const expectedOrigin = new URL(
          env.LINKPTT_TERMINAL_IDENTITY_REDIRECT_URI,
        ).origin;

        const requestOrigin = request.headers.get("origin");

        if (requestOrigin !== expectedOrigin) {
          return new Response("Forbidden", {
            status: 403,
            headers: {
              "Cache-Control": "no-store",
            },
          });
        }

        await destroyTerminalSession();

        return new Response(null, {
          status: 303,
          headers: {
            Location: "/login?loggedOut=1",
            "Cache-Control": "no-store",
          },
        });
      },
    },
  },
});
