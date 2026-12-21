import { env } from "#/env";

import {
  authorizationCodeGrant,
  buildAuthorizationUrl,
  calculatePKCECodeChallenge,
  ClientSecretBasic,
  discovery,
  randomNonce,
  randomPKCECodeVerifier,
  randomState,
  refreshTokenGrant,
  ResponseBodyError,
} from "openid-client";

import { createRefreshTokenCoordinator } from "./refresh-token-coordinator";

import { getIronSession } from "iron-session";

import { getCookie, setCookie } from "@tanstack/react-start/server";

const TRANSACTION_TTL_SECONDS = 10 * 60;
const SESSION_TTL_SECONDS = 14 * 24 * 60 * 60;
const ACCESS_TOKEN_REFRESH_WINDOW_MS = 60_000;

const REQUIRED_SCOPES = [
  "openid",
  "profile",
  "email",
  "offline_access",
  "linkptt:access",
].join(" ");

export type TerminalUser = {
  sub: string;
  name?: string;
  email?: string;
};

type OAuthTransaction = {
  state?: string;
  nonce?: string;
  codeVerifier?: string;
};

type TerminalSession = {
  user?: TerminalUser;
  accessToken?: string;
  refreshToken?: string;
  accessTokenExpiresAt?: number;
};

type IdentityConfig = {
  issuer: string;
  resource: string;
  clientId: string;
  clientSecret: string;
  redirectURI: string;
};

function getIdentityConfig(): IdentityConfig {
  const issuerURL = new URL(env.LINKPTT_IDENTITY_ISSUER);
  const resourceURL = new URL(env.LINKPTT_IDENTITY_RESOURCE);
  const redirectURL = new URL(env.LINKPTT_TERMINAL_IDENTITY_REDIRECT_URI);

  if (env.NODE_ENV === "PRODUCTION") {
    if (
      issuerURL.protocol !== "https:" ||
      resourceURL.protocol !== "https:" ||
      redirectURL.protocol !== "https:"
    ) {
      throw new Error(
        "Identity, resource and redirect URI must use HTTPS in production.",
      );
    }
  }

  if (
    issuerURL.search ||
    issuerURL.hash ||
    resourceURL.search ||
    resourceURL.hash ||
    redirectURL.search ||
    redirectURL.hash
  ) {
    throw new Error("Invalid OAuth URL configuration.");
  }

  return {
    issuer: env.LINKPTT_IDENTITY_ISSUER,
    resource: env.LINKPTT_IDENTITY_RESOURCE,
    clientId: env.LINKPTT_TERMINAL_IDENTITY_CLIENT_ID,
    clientSecret: env.LINKPTT_TERMINAL_IDENTITY_CLIENT_SECRET,
    redirectURI: env.LINKPTT_TERMINAL_IDENTITY_REDIRECT_URI,
  };
}

let configPromise: ReturnType<typeof discovery> | undefined;

async function getOIDCConfig() {
  if (!configPromise) {
    const identity = getIdentityConfig();

    configPromise = discovery(
      new URL(identity.issuer),
      identity.clientId,
      {
        redirect_uris: [identity.redirectURI],
        response_types: ["code"],
        token_endpoint_auth_method: "client_secret_basic",
      },
      ClientSecretBasic(identity.clientSecret),
    ).catch((error) => {
      configPromise = undefined;
      throw error;
    });
  }

  return configPromise;
}

function getCookieName(name: string): string {
  const prefix = env.NODE_ENV === "PRODUCTION" ? "__Host-" : "";

  return `${prefix}linkptt-terminal-${name}`;
}

function getSessionCookieOptions() {
  return {
    httpOnly: true,
    secure: env.NODE_ENV === "PRODUCTION",
    sameSite: "lax" as const,
    path: "/",
  };
}

function getSessionPassword(): string {
  return env.LINKPTT_SESSION_ENCRYPTION_KEY;
}

async function getOAuthTransactionSession() {
  return getIronSession<OAuthTransaction>(
    {
      read: getCookie,
      write: setCookie,
    },
    {
      cookieName: getCookieName("oauth-txn"),
      password: getSessionPassword(),
      ttl: TRANSACTION_TTL_SECONDS,
      cookieOptions: getSessionCookieOptions(),
    },
  );
}

async function getTerminalSession() {
  return getIronSession<TerminalSession>(
    {
      read: getCookie,
      write: setCookie,
    },
    {
      cookieName: getCookieName("session"),
      password: getSessionPassword(),
      ttl: SESSION_TTL_SECONDS,
      cookieOptions: getSessionCookieOptions(),
    },
  );
}

type RefreshedTerminalTokens = {
  accessToken: string;
  refreshToken?: string;
  expiresIn: number;
};

const refreshTerminalTokens =
  createRefreshTokenCoordinator<RefreshedTerminalTokens>(
    async (refreshToken) => {
      const identity = getIdentityConfig();
      const configuration = await getOIDCConfig();

      const tokens = await refreshTokenGrant(configuration, refreshToken, {
        resource: identity.resource,
      });

      if (
        typeof tokens.access_token !== "string" ||
        !tokens.access_token ||
        typeof tokens.expires_in !== "number" ||
        !Number.isFinite(tokens.expires_in) ||
        tokens.expires_in <= 0
      ) {
        throw new Error("Identity returned an invalid refresh response.");
      }

      return {
        accessToken: tokens.access_token,
        ...(tokens.refresh_token ? { refreshToken: tokens.refresh_token } : {}),
        expiresIn: tokens.expires_in,
      };
    },
    30_000,
  );

/**
 * Retorna apenas os dados públicos do usuário.
 * Os tokens nunca são enviados ao navegador.
 */
export async function getTerminalUser(): Promise<TerminalUser | null> {
  const auth = await getTerminalAuthContext();

  return auth?.user ?? null;
}

/**
 * Inicia Authorization Code Flow + PKCE S256.
 */
export async function createAuthorizationRequestURL(): Promise<string> {
  const identity = getIdentityConfig();
  const configuration = await getOIDCConfig();

  const transaction = await getOAuthTransactionSession();

  const state = randomState();
  const nonce = randomNonce();
  const codeVerifier = randomPKCECodeVerifier();

  const codeChallenge = await calculatePKCECodeChallenge(codeVerifier);

  transaction.state = state;
  transaction.nonce = nonce;
  transaction.codeVerifier = codeVerifier;

  await transaction.save();

  const authorizationURL = buildAuthorizationUrl(configuration, {
    redirect_uri: identity.redirectURI,
    response_type: "code",
    scope: REQUIRED_SCOPES,
    resource: identity.resource,
    state,
    nonce,
    code_challenge: codeChallenge,
    code_challenge_method: "S256",
  });

  return authorizationURL.href;
}

/**
 * Processa o callback OIDC e cria a sessão local.
 */
export async function completeAuthorizationResponse(
  incomingURL: URL,
): Promise<TerminalUser> {
  const identity = getIdentityConfig();
  const configuration = await getOIDCConfig();

  const transaction = await getOAuthTransactionSession();

  const state = transaction.state;
  const nonce = transaction.nonce;
  const codeVerifier = transaction.codeVerifier;

  // Transação OAuth de uso único.
  if (!state || !nonce || !codeVerifier) {
    await transaction.destroy();

    throw new Error("OAuth transaction is missing or expired.");
  }

  await transaction.destroy();

  const expectedRedirect = new URL(identity.redirectURI);

  if (
    incomingURL.host !== expectedRedirect.host ||
    incomingURL.pathname !== expectedRedirect.pathname
  ) {
    throw new Error("Unexpected OAuth callback URL.");
  }

  const authorizationError = incomingURL.searchParams.get("error");

  if (authorizationError) {
    const description = incomingURL.searchParams.get("error_description");

    throw new Error(
      `Identity authorization failed: ${authorizationError}${
        description ? ` - ${description}` : ""
      }`,
    );
  }

  expectedRedirect.search = incomingURL.search;

  const tokens = await authorizationCodeGrant(configuration, expectedRedirect, {
    pkceCodeVerifier: codeVerifier,
    expectedState: state,
    expectedNonce: nonce,
    idTokenExpected: true,
  });

  const claims = tokens.claims();

  if (!claims || typeof claims.sub !== "string" || !claims.sub) {
    throw new Error("Identity returned an invalid ID Token.");
  }

  if (
    !tokens.access_token ||
    !tokens.refresh_token ||
    !Number.isFinite(tokens.expires_in) ||
    !tokens.expires_in
  ) {
    throw new Error("Identity returned an incomplete token response.");
  }

  const user: TerminalUser = {
    sub: claims.sub,
    ...(typeof claims.name === "string" ? { name: claims.name } : {}),
    ...(typeof claims.email === "string" ? { email: claims.email } : {}),
  };

  const session = await getTerminalSession();

  session.user = user;
  session.accessToken = tokens.access_token;
  session.refreshToken = tokens.refresh_token;
  session.accessTokenExpiresAt = Date.now() + tokens.expires_in * 1000;

  await session.save();

  return user;
}

/**
 * Retorna access token válido para uso exclusivo no servidor.
 * Atualiza automaticamente o token quando estiver próximo da expiração.
 */
export async function getTerminalAuthContext(): Promise<{
  user: TerminalUser;
  accessToken: string;
} | null> {
  const session = await getTerminalSession();

  if (!session.user?.sub) {
    return null;
  }

  // Uma sessão incompleta não pode ser utilizada.
  if (
    !session.accessToken ||
    !session.refreshToken ||
    typeof session.accessTokenExpiresAt !== "number" ||
    !Number.isFinite(session.accessTokenExpiresAt)
  ) {
    await session.destroy();
    return null;
  }

  const expiresSoon =
    session?.accessTokenExpiresAt <=
    Date.now() + ACCESS_TOKEN_REFRESH_WINDOW_MS;

  if (expiresSoon) {
    let refreshed: RefreshedTerminalTokens;

    try {
      refreshed = await refreshTerminalTokens(session.refreshToken);
    } catch (cause) {
      if (
        cause instanceof ResponseBodyError &&
        cause.error === "invalid_grant"
      ) {
        console.warn(
          "[LinkPTT Auth] Refresh token rejected. Clearing terminal session.",
          {
            error: cause.error,
            status: cause.status,
          },
        );

        await session.destroy();

        return null;
      }

      // Falhas transitórias ou problemas de configuração
      // não devem destruir uma sessão potencialmente válida.
      throw cause;
    }

    session.accessToken = refreshed.accessToken;

    // Alguns provedores podem não devolver um novo Refresh Token.
    // Nesse caso, preservamos o anterior.
    session.refreshToken = refreshed.refreshToken ?? session.refreshToken;

    session.accessTokenExpiresAt = Date.now() + refreshed.expiresIn * 1000;

    await session.save();
  }

  return {
    user: session.user,
    accessToken: session.accessToken,
  };
}

/**
 * Encerra a sessão local do terminal.
 */
export async function destroyTerminalSession(): Promise<void> {
  const session = await getTerminalSession();
  const transaction = await getOAuthTransactionSession();

  await session.destroy();
  await transaction.destroy();
}
