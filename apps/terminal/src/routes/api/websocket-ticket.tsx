import { env } from "#/env";
import { getTerminalAuthContext } from "#/lib/auth.server";
import { createFileRoute } from "@tanstack/react-router";

function jsonResponse(body: Record<string, unknown>, status: number): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: {
      "Content-Type": "application/json; charset=utf-8",
      "Cache-Control": "no-store",
      Pragma: "no-cache",
    },
  });
}

export const Route = createFileRoute("/api/websocket-ticket")({
  server: {
    handlers: {
      POST: async ({ request }) => {
        const expectedOrigin = new URL(
          env.LINKPTT_TERMINAL_IDENTITY_REDIRECT_URI,
        ).origin;

        const requestOrigin = request.headers.get("origin");

        if (requestOrigin !== expectedOrigin) {
          return jsonResponse({ error: "forbidden" }, 403);
        }

        try {
          const auth = await getTerminalAuthContext();
          if (!auth) {
            return jsonResponse({ error: "authentication_required" }, 401);
          }
          const endpoint = new URL(
            "/api/v1/websocket-tickets",
            env.LINKPTT_IDENTITY_RESOURCE,
          );

          const upstream = await fetch(endpoint, {
            method: "POST",
            headers: {
              Authorization: `Bearer ${auth.accessToken}`,
              Accept: "application/json",
            },
            cache: "no-store",
            redirect: "error",
          });

          const result: unknown = await upstream.json();

          if (
            typeof result !== "object" ||
            result === null ||
            !("ticket" in result) ||
            typeof result.ticket !== "string" ||
            !("expires_at" in result) ||
            typeof result.expires_at !== "string"
          ) {
            throw new Error("Invalid WebSocket ticket response.");
          }

          return jsonResponse(
            {
              ticket: result.ticket,
              expires_at: result.expires_at,
            },
            201,
          );
        } catch (error) {
          console.error(
            "[LinkPTT Auth] WebSocket ticket request failed:",
            error instanceof Error
              ? {
                  name: error.name,
                  message: error.message,
                }
              : { type: typeof error },
          );

          return jsonResponse({ error: "websocket_ticket_unavailable" }, 503);
        }
      },
    },
  },
});
