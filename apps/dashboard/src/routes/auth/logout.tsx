import { createFileRoute } from "@tanstack/react-router";

import { destroyDashboardSession } from "#/lib/auth.server";

export const Route = createFileRoute("/auth/logout")({
  server: {
    handlers: {
      POST: async ({ request }) => {
        const redirectURI =
          process.env.LINKPTT_IDENTITY_REDIRECT_URI;

        if (!redirectURI) {
          return new Response(null, { status: 500 });
        }

        const expectedOrigin = new URL(redirectURI).origin;
        const requestOrigin = request.headers.get("origin");

        if (requestOrigin !== expectedOrigin) {
          return new Response("Forbidden", {
            status: 403,
            headers: {
              "Cache-Control": "no-store",
            },
          });
        }

        await destroyDashboardSession();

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