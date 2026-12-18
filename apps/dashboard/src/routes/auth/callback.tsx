import { createFileRoute } from "@tanstack/react-router";

import { completeAuthorizationResponse } from "#/lib/auth.server";

export const Route = createFileRoute("/auth/callback")({
  server: {
    handlers: {
      GET: async ({ request }) => {
        try {
          await completeAuthorizationResponse(
            new URL(request.url),
          );

          return new Response(null, {
            status: 303,
            headers: {
              Location: "/",
              "Cache-Control": "no-store",
              "Referrer-Policy": "no-referrer",
            },
          });
        } catch (error) {
          console.error(
            "[LinkPTT Auth] OAuth callback failed:",
            error instanceof Error ? error.name : "unknown",
          );

          return new Response(null, {
            status: 303,
            headers: {
              Location: "/login?error=authentication_failed",
              "Cache-Control": "no-store",
              "Referrer-Policy": "no-referrer",
            },
          });
        }
      },
    },
  },
});