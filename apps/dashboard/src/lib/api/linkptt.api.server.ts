import type {
  RecordingResponse,
  RoomRecordingsResponse,
  OrganizationResponse,
  CreateOrganizationResponse,
  AssignableOrganizationRole,
  OrganizationMemberStatus,
  AccessTokenListResponse,
  CreateAccessTokenInput,
  CreateAccessTokenResponse,
  CreateRoomInput,
  CreateRoomResponse,
  SetRoomPasswordInput,
  SetRoomPasswordResponse,
} from "./linkptt.types";
import { getDashboardAuthContext } from "../auth.server";

const REQUEST_TIMEOUT_MS = 8_000;

type ApiErrorResponse = {
  error?: string;
};

function getApiBaseUrl(): string {
  const value = process.env.LINKPTT_API_BASE_URL?.trim();

  if (!value) {
    throw new Error("LINKPTT_API_BASE_URL não foi configurada.");
  }

  let url: URL;

  try {
    url = new URL(value);
  } catch {
    throw new Error("LINKPTT_API_BASE_URL possui uma URL inválida.");
  }

  if (!["http:", "https:"].includes(url.protocol)) {
    throw new Error("LINKPTT_API_BASE_URL deve utilizar HTTP ou HTTPS.");
  }

  return value.replace(/\/+$/, "");
}

function getApiErrorMessage(status: number, code?: string): string {
  switch (code) {
    case "room_not_joinable":
      return "Não é possível configurar a senha de uma sala fechada ou arquivada.";
    case "administrator_required":
      return "Esta área está disponível somente para administradores do LinkPTT.";
    case "access_token_not_found":
      return "A credencial solicitada não foi encontrada.";
    case "access_token_conflict":
      return "A credencial não pôde ser alterada devido a um conflito.";
    case "access_token_rooms_unavailable":
      return "Uma ou mais salas selecionadas não estão disponíveis.";
    case "room_not_found":
      return "A sala solicitada não foi encontrada.";
    case "room_not_empty":
      return "Não é possível encerrar uma sala que possui participantes.";
    case "invalid_request":
      return "A solicitação enviada para o servidor é inválida.";
    case "request_timeout":
      return "A solicitação expirou no servidor.";
    case "recording_not_found":
      return "A gravação solicitada não foi encontrada.";
    case "recording_audio_not_found":
      return "O arquivo de áudio desta gravação não foi encontrado.";
    case "recording_audio_unavailable":
      return "O áudio desta gravação ainda não está disponível.";
    case "organization_not_found":
      return "A organização solicitada não foi encontrada.";
    case "organization_forbidden":
      return "Você não possui permissão para realizar esta operação.";
    case "organization_member_not_found":
      return "O membro solicitado não foi encontrado.";
    case "organization_member_already_exists":
      return "Este usuário já pertence à organização.";
    case "organization_owner_protected":
      return "O proprietário não pode ser removido, suspenso ou rebaixado.";
    case "organization_member_suspended":
      return "O novo proprietário precisa ter uma associação ativa.";
    case "organization_suspended":
      return "A organização está suspensa e não pode receber novos membros.";
    default:
      return `Erro na API LinkPTT (HTTP ${status}).`;
  }
}

async function request<T>(
  path: string,
  init: RequestInit = {},
  requiresAuthentication = true,
): Promise<T> {
  const baseUrl = getApiBaseUrl();
  const url = new URL(path.replace(/^\/+/, ""), `${baseUrl}/`);

  const headers = new Headers(init.headers);
  headers.set("Accept", "application/json");

  if (requiresAuthentication) {
    const auth = await getDashboardAuthContext();

    if (!auth) {
      throw new Error(
        "Sua sessão expirou ou não está autenticada. Entre novamente no Dashboard.",
      );
    }

    headers.set("Authorization", `Bearer ${auth.accessToken}`);
  } else {
    headers.delete("Authorization");
  }

  const hasBody = init.body !== undefined && init.body !== null;

  if (hasBody && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  let response: Response;

  try {
    response = await fetch(url, {
      ...init,
      headers,
      cache: "no-store",
      signal: AbortSignal.timeout(REQUEST_TIMEOUT_MS),
    });
  } catch (error) {
    if (error instanceof Error && error.name === "TimeoutError") {
      throw new Error("Tempo limite excedido ao acessar o servidor LinkPTT.");
    }

    throw new Error(
      `Não foi possível conectar à API LinkPTT em ${baseUrl}. Verifique se o servidor está ativo.`,
    );
  }

  if (response.status === 204) {
    return undefined as T;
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
    const errorPayload = payload as ApiErrorResponse | undefined;

    throw new Error(getApiErrorMessage(response.status, errorPayload?.error));
  }

  return payload as T;
}

export function getHealthFromApi() {
  return request<import("@/lib/api/linkptt.types.ts").HealthResponse>(
    "/health",
    {},
    false,
  );
}

export function getRoomsFromApi() {
  return request<import("@/lib/api/linkptt.types.ts").RoomResponse[]>(
    "/api/v1/rooms",
  );
}

export function createRoomInApi(input: CreateRoomInput) {
  return request<CreateRoomResponse>("/api/v1/rooms", {
    method: "POST",
    body: JSON.stringify({
      name: input.name,
      description: input.description,
    }),
  });
}

export function closeRoomInApi(roomId: string) {
  return request<void>(`/api/v1/rooms/${encodeURIComponent(roomId)}`, {
    method: "DELETE",
  });
}

type ListRoomRecordingsInput = {
  roomId: string;
  limit: number;
  offset: number;
};

export function getRoomRecordingsFromApi({
  roomId,
  limit,
  offset,
}: ListRoomRecordingsInput) {
  const query = new URLSearchParams({
    limit: String(limit),
    offset: String(offset),
  });

  return request<RoomRecordingsResponse>(
    `/api/v1/rooms/${encodeURIComponent(roomId)}/recordings?${query}`,
  );
}

export function getRecordingFromApi(recordingId: string) {
  return request<RecordingResponse>(
    `/api/v1/recordings/${encodeURIComponent(recordingId)}`,
  );
}

function organizationPath(organizationId: string) {
  return `/api/v1/organizations/${encodeURIComponent(organizationId)}`;
}

export function getOrganizationsFromApi() {
  return request<OrganizationResponse[]>("/api/v1/organizations");
}

export function createOrganizationInApi(name: string) {
  return request<CreateOrganizationResponse>("/api/v1/organizations", {
    method: "POST",
    body: JSON.stringify({ name }),
  });
}

export function getOrganizationFromApi(organizationId: string) {
  return request<OrganizationResponse>(organizationPath(organizationId));
}

export function addOrganizationMemberInApi(
  organizationId: string,
  userId: string,
  role: AssignableOrganizationRole,
) {
  return request<void>(`${organizationPath(organizationId)}/members`, {
    method: "POST",
    body: JSON.stringify({
      user_id: userId,
      role,
    }),
  });
}

export function changeOrganizationMemberRoleInApi(
  organizationId: string,
  userId: string,
  role: AssignableOrganizationRole,
) {
  return request<void>(
    `${organizationPath(organizationId)}/members/${encodeURIComponent(userId)}/role`,
    {
      method: "PATCH",
      body: JSON.stringify({ role }),
    },
  );
}

export function setOrganizationMemberStatusInApi(
  organizationId: string,
  userId: string,
  status: OrganizationMemberStatus,
) {
  return request<void>(
    `${organizationPath(organizationId)}/members/${encodeURIComponent(userId)}/status`,
    {
      method: "PATCH",
      body: JSON.stringify({ status }),
    },
  );
}

export function removeOrganizationMemberInApi(
  organizationId: string,
  userId: string,
) {
  return request<void>(
    `${organizationPath(organizationId)}/members/${encodeURIComponent(userId)}`,
    {
      method: "DELETE",
    },
  );
}

export function transferOrganizationOwnershipInApi(
  organizationId: string,
  newOwnerUserId: string,
) {
  return request<void>(
    `${organizationPath(organizationId)}/transfer-ownership`,
    {
      method: "POST",
      body: JSON.stringify({
        new_owner_user_id: newOwnerUserId,
      }),
    },
  );
}

export function suspendOrganizationInApi(organizationId: string) {
  return request<void>(`${organizationPath(organizationId)}/suspend`, {
    method: "POST",
  });
}

export function reactivateOrganizationInApi(organizationId: string) {
  return request<void>(`${organizationPath(organizationId)}/reactivate`, {
    method: "POST",
  });
}

/**
 * Encaminha o áudio do servidor Go sem consumir o stream em memória.
 * Preserva Range/If-Range e os cabeçalhos necessários para reprodução parcial.
 */
export async function proxyRecordingAudioFromApi(
  recordingId: string,
  incomingRequest: Request,
): Promise<Response> {
  const baseUrl = getApiBaseUrl();

  const upstreamUrl = new URL(
    `api/v1/recordings/${encodeURIComponent(recordingId)}/audio`,
    `${baseUrl}/`,
  );

  const requestHeaders = new Headers();

  const auth = await getDashboardAuthContext();

  if (!auth) {
    return Response.json(
      { error: "unauthorized" },
      {
        status: 401,
        headers: {
          "Cache-Control": "private, no-store",
        },
      },
    );
  }

  requestHeaders.set("Authorization", `Bearer ${auth.accessToken}`);

  for (const name of [
    "range",
    "if-range",
    "if-none-match",
    "if-modified-since",
  ]) {
    const value = incomingRequest.headers.get(name);

    if (value) {
      requestHeaders.set(name, value);
    }
  }

  let upstream: Response;

  try {
    upstream = await fetch(upstreamUrl, {
      method: "GET",
      headers: requestHeaders,
      cache: "no-store",
      redirect: "error",
      signal: incomingRequest.signal,
    });
  } catch (error) {
    if (incomingRequest.signal.aborted) {
      throw error;
    }

    return Response.json(
      { error: "recording_audio_upstream_unavailable" },
      {
        status: 502,
        headers: {
          "Cache-Control": "private, no-store",
        },
      },
    );
  }

  const responseHeaders = new Headers();

  for (const name of [
    "accept-ranges",
    "content-disposition",
    "content-length",
    "content-range",
    "content-type",
    "etag",
    "last-modified",
  ]) {
    const value = upstream.headers.get(name);

    if (value) {
      responseHeaders.set(name, value);
    }
  }

  responseHeaders.set("Cache-Control", "private, no-store");
  responseHeaders.set("X-Content-Type-Options", "nosniff");

  return new Response(upstream.body, {
    status: upstream.status,
    headers: responseHeaders,
  });
}

export function getAccessTokensFromApi(userId: string) {
  return request<AccessTokenListResponse>(
    `/api/v1/users/${encodeURIComponent(userId)}/access-tokens`,
  );
}

export function createAccessTokenInApi(input: CreateAccessTokenInput) {
  return request<CreateAccessTokenResponse>("/api/v1/access-tokens", {
    method: "POST",
    body: JSON.stringify({
      user_id: input.userId,
      name: input.name,
      room_ids: input.roomIds,
      expires_at: input.expiresAt ?? null,
    }),
  });
}

export function revokeAccessTokenInApi(tokenId: string) {
  return request<void>(`/api/v1/access-tokens/${encodeURIComponent(tokenId)}`, {
    method: "DELETE",
  });
}

export function setRoomPasswordInApi(input: SetRoomPasswordInput) {
  return request<SetRoomPasswordResponse>(
    `/api/v1/rooms/${encodeURIComponent(input.roomId)}/password`,
    {
      method: "PUT",
      body: JSON.stringify({
        password: input.password,
      }),
    },
  );
}
