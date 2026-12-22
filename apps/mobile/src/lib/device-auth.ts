import { env } from "@/env";
import * as SecureStore from "expo-secure-store";

const DEVICE_CODE_GRANT_TYPE = "urn:ietf:params:oauth:grant-type:device_code";

const REQUIRED_SCOPES = [
  "openid",
  "profile",
  "email",
  "offline_access",
  "linkptt:access",
].join(" ");

const ACCESS_TOKEN_KEY = "linkptt_access_token";
const REFRESH_TOKEN_KEY = "linkptt_refresh_token";
const EXPIRES_AT_KEY = "linkptt_access_token_expires_at";

const REFRESH_WINDOW_MS = 60_000;

type JsonObject = Record<string, unknown>;

export type DeviceAuthorizationRequest = {
  deviceCode: string;
  userCode: string;
  verificationUrl: string;
  expiresAt: number;
  intervalSeconds: number;
};

export type StoredAuthSession = {
  accessToken: string;
  refreshToken: string;
  expiresAt: number;
};

export class OAuthRequestError extends Error {
  constructor(
    message: string,
    public readonly code?: string,
  ) {
    super(message);
    this.name = "OAuthRequestError";
  }
}

function isJsonObject(value: unknown): value is JsonObject {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function getConfig() {
  const identityAuthUrl = env.EXPO_PUBLIC_IDENTITY_AUTH_URL?.replace(
    /\/+$/,
    "",
  );

  const clientId = env.EXPO_PUBLIC_IDENTITY_CLIENT_ID?.trim();

  const resource = env.EXPO_PUBLIC_LINKPTT_RESOURCE?.trim();

  if (!identityAuthUrl || !clientId || !resource) {
    throw new Error(
      "Configure EXPO_PUBLIC_IDENTITY_AUTH_URL, " +
        "EXPO_PUBLIC_IDENTITY_CLIENT_ID e " +
        "EXPO_PUBLIC_LINKPTT_RESOURCE no .env.local.",
    );
  }

  const identityUrl = new URL(identityAuthUrl);
  const resourceUrl = new URL(resource);

  if (
    identityUrl.protocol !== "https:" ||
    resourceUrl.protocol !== "https:" ||
    identityUrl.search ||
    identityUrl.hash ||
    resourceUrl.search ||
    resourceUrl.hash
  ) {
    throw new Error("Configuração inválida do Identity ou LinkPTT.");
  }

  return {
    identityAuthUrl,
    clientId,
    resource,
    identityOrigin: identityUrl.origin,
  };
}

async function readResponse(response: Response): Promise<JsonObject> {
  let payload: unknown;

  try {
    payload = await response.json();
  } catch {
    throw new OAuthRequestError(
      `Resposta inválida do Identity (HTTP ${response.status}).`,
    );
  }

  if (!isJsonObject(payload)) {
    throw new OAuthRequestError("O Identity retornou uma resposta inválida.");
  }

  return payload;
}

function createResponseError(
  payload: JsonObject,
  status: number,
): OAuthRequestError {
  const code = typeof payload.error === "string" ? payload.error : undefined;

  const description =
    typeof payload.error_description === "string"
      ? payload.error_description
      : undefined;

  return new OAuthRequestError(
    description ?? `Falha no Identity (HTTP ${status}).`,
    code,
  );
}

function delay(milliseconds: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}

async function saveSession(session: StoredAuthSession): Promise<void> {
  try {
    await SecureStore.setItemAsync(ACCESS_TOKEN_KEY, session.accessToken);

    await SecureStore.setItemAsync(REFRESH_TOKEN_KEY, session.refreshToken);

    await SecureStore.setItemAsync(EXPIRES_AT_KEY, String(session.expiresAt));
  } catch {
    await Promise.allSettled([
      SecureStore.deleteItemAsync(ACCESS_TOKEN_KEY),
      SecureStore.deleteItemAsync(REFRESH_TOKEN_KEY),
      SecureStore.deleteItemAsync(EXPIRES_AT_KEY),
    ]);

    throw new Error("Não foi possível armazenar as credenciais com segurança.");
  }
}

export async function clearStoredSession(): Promise<void> {
  await Promise.all([
    SecureStore.deleteItemAsync(ACCESS_TOKEN_KEY),
    SecureStore.deleteItemAsync(REFRESH_TOKEN_KEY),
    SecureStore.deleteItemAsync(EXPIRES_AT_KEY),
  ]);
}

/**
 * Solicita um novo Device Code ao Fieldlink Identity.
 */
export async function requestDeviceAuthorization(): Promise<DeviceAuthorizationRequest> {
  const config = getConfig();

  const body = new URLSearchParams({
    client_id: config.clientId,
    scope: REQUIRED_SCOPES,
    resource: config.resource,
  });

  const response = await fetch(`${config.identityAuthUrl}/device/code`, {
    method: "POST",
    headers: {
      Accept: "application/json",
      "Content-Type": "application/x-www-form-urlencoded",
    },
    body: body.toString(),
  });

  const payload = await readResponse(response);

  if (!response.ok) {
    throw createResponseError(payload, response.status);
  }

  const deviceCode = payload.device_code;
  const userCode = payload.user_code;

  const verificationUri =
    typeof payload.verification_uri_complete === "string"
      ? payload.verification_uri_complete
      : payload.verification_uri;

  const expiresIn = payload.expires_in;
  const interval = payload.interval;

  if (
    typeof deviceCode !== "string" ||
    !deviceCode ||
    typeof userCode !== "string" ||
    !userCode ||
    typeof verificationUri !== "string" ||
    typeof expiresIn !== "number" ||
    !Number.isFinite(expiresIn) ||
    expiresIn <= 0
  ) {
    throw new Error("O Identity retornou dados incompletos de autorização.");
  }

  const verificationUrl = new URL(verificationUri, `${config.identityOrigin}/`);

  if (verificationUrl.origin !== config.identityOrigin) {
    throw new Error(
      "O Identity retornou uma URL de autorização não confiável.",
    );
  }

  // Nossa página /device aceita user_code pela query string.
  if (!verificationUrl.searchParams.has("user_code")) {
    verificationUrl.searchParams.set("user_code", userCode);
  }

  const intervalSeconds =
    typeof interval === "number" && Number.isFinite(interval) && interval > 0
      ? interval
      : 5;

  return {
    deviceCode,
    userCode,
    verificationUrl: verificationUrl.toString(),
    expiresAt: Date.now() + expiresIn * 1000,
    intervalSeconds,
  };
}

/**
 * Consulta /oauth2/token até a aprovação do usuário.
 *
 * Não utiliza /device/token, pois precisamos de um
 * OAuth Access Token válido para o servidor LinkPTT.
 */
export async function pollDeviceAuthorization(
  request: DeviceAuthorizationRequest,
): Promise<StoredAuthSession> {
  const config = getConfig();

  let intervalSeconds = request.intervalSeconds;

  while (Date.now() < request.expiresAt) {
    const remainingMs = request.expiresAt - Date.now();

    await delay(Math.min(intervalSeconds * 1000, remainingMs));

    if (Date.now() >= request.expiresAt) {
      break;
    }

    const body = new URLSearchParams({
      grant_type: DEVICE_CODE_GRANT_TYPE,
      device_code: request.deviceCode,
      client_id: config.clientId,
    });

    let response: Response;

    try {
      response = await fetch(`${config.identityAuthUrl}/oauth2/token`, {
        method: "POST",
        headers: {
          Accept: "application/json",
          "Content-Type": "application/x-www-form-urlencoded",
        },
        body: body.toString(),
      });
    } catch {
      // Uma falha de rede temporária não encerra a autorização.
      continue;
    }

    const payload = await readResponse(response);

    if (
      response.ok &&
      typeof payload.access_token === "string" &&
      payload.access_token &&
      typeof payload.refresh_token === "string" &&
      payload.refresh_token &&
      typeof payload.expires_in === "number" &&
      Number.isFinite(payload.expires_in) &&
      payload.expires_in > 0
    ) {
      const session: StoredAuthSession = {
        accessToken: payload.access_token,
        refreshToken: payload.refresh_token,
        expiresAt: Date.now() + payload.expires_in * 1000,
      };

      await saveSession(session);

      return session;
    }

    const errorCode =
      typeof payload.error === "string" ? payload.error : undefined;

    switch (errorCode) {
      case "authorization_pending":
        // O usuário ainda não autorizou.
        continue;

      case "slow_down":
        // RFC 8628: aumentar o intervalo em 5 segundos.
        intervalSeconds += 5;
        continue;

      case "server_error":
      case "temporarily_unavailable":
        continue;

      case "access_denied":
        throw new OAuthRequestError(
          "A autorização foi negada pelo usuário.",
          errorCode,
        );

      case "expired_token":
        throw new OAuthRequestError(
          "O código de autorização expirou. Solicite um novo.",
          errorCode,
        );

      default:
        if (!response.ok) {
          throw createResponseError(payload, response.status);
        }

        throw new Error(
          "O Identity retornou uma resposta de token incompleta.",
        );
    }
  }

  throw new OAuthRequestError(
    "O código de autorização expirou. Inicie novamente.",
    "expired_token",
  );
}

/**
 * Renova um Access Token utilizando o Refresh Token.
 */
async function requestRefresh(
  refreshToken: string,
): Promise<StoredAuthSession> {
  const config = getConfig();

  const body = new URLSearchParams({
    grant_type: "refresh_token",
    refresh_token: refreshToken,
    client_id: config.clientId,
    resource: config.resource,
  });

  const response = await fetch(`${config.identityAuthUrl}/oauth2/token`, {
    method: "POST",
    headers: {
      Accept: "application/json",
      "Content-Type": "application/x-www-form-urlencoded",
    },
    body: body.toString(),
  });

  const payload = await readResponse(response);

  if (!response.ok) {
    throw createResponseError(payload, response.status);
  }

  if (
    typeof payload.access_token !== "string" ||
    !payload.access_token ||
    typeof payload.expires_in !== "number" ||
    !Number.isFinite(payload.expires_in) ||
    payload.expires_in <= 0
  ) {
    throw new Error("Resposta de renovação inválida.");
  }

  const session: StoredAuthSession = {
    accessToken: payload.access_token,
    refreshToken:
      typeof payload.refresh_token === "string" && payload.refresh_token
        ? payload.refresh_token
        : refreshToken,
    expiresAt: Date.now() + payload.expires_in * 1000,
  };

  await saveSession(session);

  return session;
}

let refreshInFlight: {
  token: string;
  promise: Promise<StoredAuthSession>;
} | null = null;

async function refreshStoredSession(
  refreshToken: string,
): Promise<StoredAuthSession> {
  if (refreshInFlight?.token === refreshToken) {
    return refreshInFlight.promise;
  }

  const promise = requestRefresh(refreshToken);

  refreshInFlight = {
    token: refreshToken,
    promise,
  };

  try {
    return await promise;
  } finally {
    if (refreshInFlight?.promise === promise) {
      refreshInFlight = null;
    }
  }
}

/**
 * Recupera a sessão persistida e renova o Access Token
 * quando estiver próximo da expiração.
 */
export async function getStoredSession(): Promise<StoredAuthSession | null> {
  const [accessToken, refreshToken, expiresAtValue] = await Promise.all([
    SecureStore.getItemAsync(ACCESS_TOKEN_KEY),
    SecureStore.getItemAsync(REFRESH_TOKEN_KEY),
    SecureStore.getItemAsync(EXPIRES_AT_KEY),
  ]);

  const expiresAt = Number(expiresAtValue);

  if (
    !accessToken ||
    !refreshToken ||
    !expiresAtValue ||
    !Number.isFinite(expiresAt)
  ) {
    await clearStoredSession();
    return null;
  }

  const currentSession: StoredAuthSession = {
    accessToken,
    refreshToken,
    expiresAt,
  };

  if (expiresAt > Date.now() + REFRESH_WINDOW_MS) {
    return currentSession;
  }

  try {
    return await refreshStoredSession(refreshToken);
  } catch (cause) {
    if (cause instanceof OAuthRequestError && cause.code === "invalid_grant") {
      await clearStoredSession();
      return null;
    }

    // Não apagamos credenciais em falhas transitórias.
    throw cause;
  }
}
