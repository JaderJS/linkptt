import { createFileRoute } from "@tanstack/react-router";

import { createAuthorizationRequestURL } from "#/lib/auth.server";

export const Route = createFileRoute("/auth/login")({
  server: {
    handlers: {
      GET: async () => {
        try {
          const authorizationURL =
            await createAuthorizationRequestURL();

          return new Response(null, {
            status: 302,
            headers: {
              Location: authorizationURL,
              "Cache-Control": "no-store",
              "Referrer-Policy": "no-referrer",
            },
          });
        } catch (error) {
          console.error(
            "[LinkPTT Auth] Login initialization failed:",
            error instanceof Error ? error.name : "unknown",
          );

          return new Response(
            "Não foi possível iniciar a autenticação.",
            {
              status: 503,
              headers: {
                "Cache-Control": "no-store",
              },
            },
          );
        }
      },
    },
  },
});