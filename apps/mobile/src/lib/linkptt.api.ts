import { getStoredSession } from "./device-auth";

type ApiRoom = {
  id: string;
  name: string;
  description: string;
  status: string;
  participants: string[];
};

type ApiRoomMembership = {
  room_id: string;
  joined_at: string;
};

type JsonObject = Record<string, unknown>;

export type LinkPTTRoom = {
  id: string;
  name: string;
  description: string;
  status: string;
  joinedAt: string;
  participants: string[];
};

export type WebSocketTicket = {
  ticket: string;
  expiresAt: string;
};

function getApiBaseUrl(): URL {
  const value = process.env.EXPO_PUBLIC_LINKPTT_RESOURCE?.trim();

  if (!value) {
    throw new Error("EXPO_PUBLIC_LINKPTT_RESOURCE não está configurado.");
  }

  const url = new URL(value);

  if (
    url.protocol !== "https:" ||
    url.username ||
    url.password ||
    url.search ||
    url.hash
  ) {
    throw new Error("URL inválida para a API do LinkPTT.");
  }

  return url;
}

function isObject(value: unknown): value is JsonObject {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

async function readResponse(response: Response): Promise<unknown> {
  try {
    return await response.json();
  } catch {
    throw new Error(
      `Resposta inválida da API do LinkPTT (HTTP ${response.status}).`,
    );
  }
}

function apiError(payload: unknown, status: number): Error {
  const code =
    isObject(payload) && typeof payload.error === "string"
      ? payload.error
      : undefined;

  if (status === 401 || code === "unauthorized") {
    return new Error(
      "O LinkPTT rejeitou o Access Token. Verifique a sessão ou autentique novamente.",
    );
  }

  if (status === 403) {
    return new Error(
      "A identidade não possui permissão para acessar este recurso.",
    );
  }

  return new Error(
    code
      ? `Erro da API do LinkPTT: ${code} (HTTP ${status}).`
      : `Falha na API do LinkPTT (HTTP ${status}).`,
  );
}

async function authenticatedRequest(
  path: string,
  accessToken: string,
  method: "GET" | "POST" = "GET",
): Promise<unknown> {
  let response: Response;

  try {
    response = await fetch(new URL(path, getApiBaseUrl()), {
      method,
      headers: {
        Accept: "application/json",
        Authorization: `Bearer ${accessToken}`,
      },
      cache: "no-store",
    });
  } catch {
    throw new Error("Não foi possível conectar ao servidor LinkPTT.");
  }

  const payload = await readResponse(response);

  if (!response.ok) {
    throw apiError(payload, response.status);
  }

  return payload;
}

function parseRooms(value: unknown): ApiRoom[] {
  if (!Array.isArray(value)) {
    throw new Error("Resposta inválida ao consultar as salas.");
  }

  return value.map((item): ApiRoom => {
    if (
      !isObject(item) ||
      typeof item.id !== "string" ||
      typeof item.name !== "string" ||
      typeof item.description !== "string" ||
      typeof item.status !== "string" ||
      !Array.isArray(item.participants) ||
      !item.participants.every((participant) => typeof participant === "string")
    ) {
      throw new Error("O servidor retornou uma sala inválida.");
    }

    return {
      id: item.id,
      name: item.name,
      description: item.description,
      status: item.status,
      participants: item.participants,
    };
  });
}

function parseMemberships(value: unknown): ApiRoomMembership[] {
  if (!Array.isArray(value)) {
    throw new Error("Resposta inválida ao consultar as memberships.");
  }

  return value.map((item): ApiRoomMembership => {
    if (
      !isObject(item) ||
      typeof item.room_id !== "string" ||
      typeof item.joined_at !== "string"
    ) {
      throw new Error("O servidor retornou uma membership inválida.");
    }

    return {
      room_id: item.room_id,
      joined_at: item.joined_at,
    };
  });
}

/**
 * Retorna somente as salas às quais o usuário autenticado
 * possui uma membership ativa.
 */
export async function getMyRooms(): Promise<LinkPTTRoom[]> {
  const session = await getStoredSession();

  if (!session) {
    throw new Error("É necessário autenticar novamente.");
  }

  const [roomsPayload, membershipsPayload] = await Promise.all([
    authenticatedRequest("/api/v1/rooms", session.accessToken),
    authenticatedRequest("/api/v1/me/room-memberships", session.accessToken),
  ]);

  const rooms = parseRooms(roomsPayload);
  const memberships = parseMemberships(membershipsPayload);

  const membershipsByRoom = new Map(
    memberships.map((membership) => [membership.room_id, membership.joined_at]),
  );

  return rooms
    .filter((room) => membershipsByRoom.has(room.id))
    .map((room) => ({
      ...room,
      joinedAt: membershipsByRoom.get(room.id) ?? "",
    }))
    .sort((a, b) => a.name.localeCompare(b.name));
}

/**
 * Solicita um ticket temporário e de uso único.
 * O ticket deve ser utilizado imediatamente na conexão WebSocket.
 */
export async function requestWebSocketTicket(): Promise<WebSocketTicket> {
  const session = await getStoredSession();

  if (!session) {
    throw new Error("É necessário autenticar novamente.");
  }

  const payload = await authenticatedRequest(
    "/api/v1/websocket-tickets",
    session.accessToken,
    "POST",
  );

  if (
    !isObject(payload) ||
    typeof payload.ticket !== "string" ||
    !/^[A-Za-z0-9_-]{43}$/.test(payload.ticket) ||
    typeof payload.expires_at !== "string"
  ) {
    throw new Error("O servidor retornou um ticket WebSocket inválido.");
  }

  const expiresAt = new Date(payload.expires_at);

  if (Number.isNaN(expiresAt.getTime()) || expiresAt.getTime() <= Date.now()) {
    throw new Error("O servidor retornou um ticket expirado.");
  }

  return {
    ticket: payload.ticket,
    expiresAt: expiresAt.toISOString(),
  };
}

/**
 * Verifica o acesso HTTP e a emissão do ticket.
 * Não persiste nem expõe o ticket na interface.
 */
export async function validateLinkPTTAccess(): Promise<{
  rooms: LinkPTTRoom[];
  ticketExpiresAt: string;
}> {
  const rooms = await getMyRooms();
  const ticket = await requestWebSocketTicket();

  return {
    rooms,
    ticketExpiresAt: ticket.expiresAt,
  };
}
