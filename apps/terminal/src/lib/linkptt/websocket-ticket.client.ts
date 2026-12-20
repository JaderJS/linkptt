interface WebSocketTicketResponse {
  ticket: string;
  expires_at: string;
}

export async function requestWebSocketTicket(): Promise<string> {
  const response = await fetch("/api/websocket-ticket", {
    method: "POST",
    credentials: "same-origin",
    cache: "no-store",
    headers: {
      Accept: "application/json",
    },
  });

  if (!response.ok) {
    if (response.status === 401) {
      throw new Error("Sessão não autenticada ou expirada.");
    }

    throw new Error(
      `Falha ao solicitar ticket WebSocket (HTTP ${response.status}).`,
    );
  }

  const result: unknown = await response.json();

  if (
    typeof result !== "object" ||
    result === null ||
    !("ticket" in result) ||
    typeof result.ticket !== "string" ||
    !("expires_at" in result) ||
    typeof result.expires_at !== "string"
  ) {
    throw new Error("Resposta inválida ao solicitar ticket WebSocket.");
  }

  const ticketResponse = result as WebSocketTicketResponse;

  // O servidor Go gera tickets base64url de 32 bytes.
  if (!/^[A-Za-z0-9_-]{43}$/.test(ticketResponse.ticket)) {
    throw new Error("Formato de ticket WebSocket inválido.");
  }

  return ticketResponse.ticket;
}
