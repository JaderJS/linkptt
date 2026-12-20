import { createServerFn } from "@tanstack/react-start";

import { env } from "#/env";
import { getTerminalAuthContext } from "#/lib/auth.server";

const REQUEST_TIMEOUT_MS = 8_000;

export type TerminalRoom = {
  id: string;
  name: string;
  description: string;
  status: "open" | "closed" | "archived";
  participants: string[];
};

export type TerminalRoomMembership = {
  room_id: string;
  joined_at: string;
};

export type JoinTerminalRoomResponse = {
  room_id: string;
  joined_at: string;
  created: boolean;
};

type ApiErrorResponse = {
  error?: string;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function getApiErrorMessage(status: number, code?: string): string {
  switch (code) {
    case "unauthorized":
      return "Sua sessão expirou. Entre novamente no Terminal.";

    case "session_required":
      return "A sessão do Identity não possui o identificador necessário.";

    case "invalid_room_password":
      return "Senha incorreta. Confira a senha da sala e tente novamente.";

    case "room_membership_kicked":
      return "Seu acesso a esta sala foi revogado nesta sessão.";

    case "room_not_found":
      return "A sala selecionada não foi encontrada.";

    case "room_not_joinable":
      return "Esta sala está fechada ou arquivada.";

    case "request_timeout":
      return "A solicitação expirou no servidor.";

    default:
      return `Erro na API LinkPTT (HTTP ${status}).`;
  }
}

async function requestLinkPTT<T>(
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const auth = await getTerminalAuthContext();

  if (!auth) {
    throw new Error("Sessão não autenticada ou expirada.");
  }

  const endpoint = new URL(path, env.LINKPTT_IDENTITY_RESOURCE);

  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");
  headers.set("Authorization", `Bearer ${auth.accessToken}`);

  if (init.body !== undefined && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  let response: Response;

  try {
    response = await fetch(endpoint, {
      ...init,
      headers,
      cache: "no-store",
      redirect: "error",
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });
  } catch (error) {
    if (error instanceof Error && error.name === "TimeoutError") {
      throw new Error("Tempo limite excedido ao acessar o servidor LinkPTT.");
    }

    throw new Error("Não foi possível conectar à API LinkPTT.");
  }

  const responseText = await response.text();

  let payload: unknown;

  if (responseText) {
    try {
      payload = JSON.parse(responseText);
    } catch {
      throw new Error(
        `A API LinkPTT retornou uma resposta inválida (HTTP ${response.status}).`,
      );
    }
  }

  if (!response.ok) {
    const errorPayload = isRecord(payload)
      ? (payload as ApiErrorResponse)
      : undefined;

    throw new Error(getApiErrorMessage(response.status, errorPayload?.error));
  }

  return payload as T;
}

function parseTerminalRooms(payload: unknown): TerminalRoom[] {
  if (!Array.isArray(payload)) {
    throw new Error("A API retornou uma lista de salas inválida.");
  }

  return payload.map((item, index) => {
    if (
      !isRecord(item) ||
      typeof item.id !== "string" ||
      typeof item.name !== "string" ||
      typeof item.description !== "string" ||
      !["open", "closed", "archived"].includes(String(item.status)) ||
      !Array.isArray(item.participants) ||
      !item.participants.every((participant) => typeof participant === "string")
    ) {
      throw new Error(`Dados inválidos na sala de índice ${index}.`);
    }

    return {
      id: item.id,
      name: item.name,
      description: item.description,
      status: item.status as TerminalRoom["status"],
      participants: item.participants,
    };
  });
}

function parseRoomMemberships(payload: unknown): TerminalRoomMembership[] {
  if (!Array.isArray(payload)) {
    throw new Error("A API retornou uma lista de vínculos inválida.");
  }

  return payload.map((item, index) => {
    if (
      !isRecord(item) ||
      typeof item.room_id !== "string" ||
      !item.room_id.trim() ||
      typeof item.joined_at !== "string" ||
      !Number.isFinite(Date.parse(item.joined_at))
    ) {
      throw new Error(`Vínculo inválido no índice ${index}.`);
    }

    return {
      room_id: item.room_id,
      joined_at: item.joined_at,
    };
  });
}

export const getTerminalRooms = createServerFn({
  method: "GET",
}).handler(async () => {
  const payload = await requestLinkPTT<unknown>("/api/v1/rooms");

  return parseTerminalRooms(payload);
});

export const getTerminalRoomMemberships = createServerFn({
  method: "GET",
}).handler(async () => {
  const payload = await requestLinkPTT<unknown>("/api/v1/me/room-memberships");

  return parseRoomMemberships(payload);
});

export const joinTerminalRoom = createServerFn({
  method: "POST",
})
  .validator((data: { roomId: string; password: string }) => {
    const roomId = data.roomId.trim();
    const password = data.password;

    if (!roomId || roomId.length > 128) {
      throw new Error("Identificador da sala inválido.");
    }

    if (typeof password !== "string") {
      throw new Error("Senha inválida.");
    }

    if (new TextEncoder().encode(password).byteLength > 1024) {
      throw new Error("A senha ultrapassa o limite de 1024 bytes.");
    }

    return { roomId, password };
  })
  .handler(async ({ data }) => {
    const payload = await requestLinkPTT<unknown>(
      `/api/v1/rooms/${encodeURIComponent(data.roomId)}/join`,
      {
        method: "POST",
        body: JSON.stringify({
          password: data.password,
        }),
      },
    );

    if (
      !isRecord(payload) ||
      payload.room_id !== data.roomId ||
      typeof payload.joined_at !== "string" ||
      !Number.isFinite(Date.parse(payload.joined_at)) ||
      typeof payload.created !== "boolean"
    ) {
      throw new Error("A API retornou uma resposta de entrada inválida.");
    }

    return payload as JoinTerminalRoomResponse;
  });
