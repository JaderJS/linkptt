import { env } from "#/env";
import { authorizationCodeGrant, buildAuthorizationUrl, calculatePKCECodeChallenge, ClientSecretBasic, discovery, randomNonce, randomPKCECodeVerifier, randomState, refreshTokenGrant } from "openid-client"
import { getIronSession } from "iron-session";
import {
  getCookie,
  setCookie,
} from "@tanstack/react-start/server";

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

export type DashboardUser = {
  sub: string;
  name?: string;
  email?: string;
};

type OAuthTransaction = {
  state?: string;
  nonce?: string;
  codeVerifier?: string;
};

type DashboardSession = {
  user?: DashboardUser;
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

const getIdentityConfig = (): IdentityConfig => {
  const issuerURL = new URL(env.LINKPTT_IDENTITY_ISSUER)
  const resourceURL = new URL(env.LINKPTT_IDENTITY_RESOURCE)
  const redirectURL = new URL(env.LINKPTT_IDENTITY_REDIRECT_URI)

  if (
    env.NODE_ENV === "PRODUCTION" &&
    (
      issuerURL.protocol !== "https:" ||
      resourceURL.protocol !== "https:" ||
      redirectURL.protocol !== "https:"
    )
  ) {
    throw new Error(
      "Identity, resource and redirect URI must use HTTPS in production",
    )
  }

  if (
    issuerURL.search ||
    issuerURL.hash ||
    resourceURL.search ||
    resourceURL.hash ||
    redirectURL.search ||
    redirectURL.hash
  ) {
    throw new Error("Invalid OAuth URL configuration");
  }

  return {
    clientId: env.LINKPTT_IDENTITY_CLIENT_ID,
    clientSecret: env.LINKPTT_IDENTITY_CLIENT_SECRET,
    issuer: env.LINKPTT_IDENTITY_ISSUER,
    resource: env.LINKPTT_IDENTITY_RESOURCE,
    redirectURI: env.LINKPTT_IDENTITY_REDIRECT_URI
  }
}

let configPromise: | ReturnType<typeof discovery> | undefined

async function getOIDCConfig() {
  if (!configPromise) {
    const identity = getIdentityConfig()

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
      throw error
    })
  }
  return configPromise
}

function getCookieName(name: string): string {
  const prefix = env.NODE_ENV === "PRODUCTION" ? "__Host-" : ""
  return `${prefix}linkptt-${name}`
}

function getSessionPassword(): string {
  const password = env.LINKPTT_SESSION_ENCRYPTION_KEY
  return password
}

function getSessionCookieOptions() {
  return {
    httpOnly: true,
    secure: process.env.NODE_ENV === "production",
    sameSite: "lax" as const,
    path: "/",
  };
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
      onUnsealError: (reason) => {
        if (reason !== "expired") {
          console.warn(
            "[LinkPTT Auth] OAuth transaction cookie rejected:",
            reason,
          );
        }
      },
    },
  );
}

async function getDashboardSession() {
  return getIronSession<DashboardSession>(
    {
      read: getCookie,
      write: setCookie,
    },
    {
      cookieName: getCookieName("session"),
      password: getSessionPassword(),
      ttl: SESSION_TTL_SECONDS,
      cookieOptions: getSessionCookieOptions(),
      onUnsealError: (reason) => {
        if (reason !== "expired") {
          console.warn(
            "[LinkPTT Auth] Session cookie rejected:",
            reason,
          );
        }
      },
    },
  );
}

export async function getDashboardUser(): Promise<DashboardUser | null> {
  const session = await getDashboardSession();

  if (!session.user?.sub) {
    return null;
  }

  return session.user;
}

/**
 * Inicia Authorization Code Flow com PKCE S256.
 *
 * Cada tentativa recebe state, nonce e code_verifier próprios.
 */
export async function createAuthorizationRequestURL(): Promise<string> {
  const identity = getIdentityConfig();
  const configuration = await getOIDCConfig();

  const transaction = await getOAuthTransactionSession();

  const state = randomState();
  const nonce = randomNonce();
  const codeVerifier = randomPKCECodeVerifier();

  const codeChallenge =
    await calculatePKCECodeChallenge(codeVerifier);

  transaction.state = state;
  transaction.nonce = nonce;
  transaction.codeVerifier = codeVerifier;

  await transaction.save();

  const authorizationURL = buildAuthorizationUrl(
    configuration,
    {
      redirect_uri: identity.redirectURI,
      response_type: "code",
      scope: REQUIRED_SCOPES,
      resource: identity.resource,
      state,
      nonce,
      code_challenge: codeChallenge,
      code_challenge_method: "S256",
    },
  );

  return authorizationURL.href;
}

/**
 * Processa o callback do Identity.
 *
 * O openid-client valida state, nonce, PKCE, assinatura,
 * issuer e audience do ID Token.
 */
export async function completeAuthorizationResponse(
  incomingURL: URL,
): Promise<DashboardUser> {
  const identity = getIdentityConfig();
  const configuration = await getOIDCConfig();

  const transaction = await getOAuthTransactionSession();

  const state = transaction.state;
  const nonce = transaction.nonce;
  const codeVerifier = transaction.codeVerifier;

  // A transação é de uso único.
  if (!state || !nonce || !codeVerifier) {
    await transaction.destroy();

    throw new Error("OAuth transaction is missing or expired");
  }

  await transaction.destroy();

  const expectedRedirect = new URL(identity.redirectURI);

  if (incomingURL.pathname !== expectedRedirect.pathname) {
    throw new Error("Unexpected OAuth callback path");
  }

  if (incomingURL.searchParams.has("error")) {
    throw new Error("Identity authorization was not completed");
  }

  // Preserva os parâmetros recebidos, mas utiliza o redirect URI
  // canônico que foi registrado no Identity.
  expectedRedirect.search = incomingURL.search;

  const tokens = await authorizationCodeGrant(
    configuration,
    expectedRedirect,
    {
      pkceCodeVerifier: codeVerifier,
      expectedState: state,
      expectedNonce: nonce,
      idTokenExpected: true,
    },
  );

  const claims = tokens.claims();

  if (!claims || typeof claims.sub !== "string" || !claims.sub) {
    throw new Error("Identity returned an invalid ID Token");
  }

  if (
    !tokens.access_token ||
    !tokens.refresh_token ||
    !Number.isFinite(tokens.expires_in) ||
    !tokens.expires_in
  ) {
    throw new Error("Identity returned an incomplete token response");
  }

  const user: DashboardUser = {
    sub: claims.sub,
    ...(typeof claims.name === "string"
      ? { name: claims.name }
      : {}),
    ...(typeof claims.email === "string"
      ? { email: claims.email }
      : {}),
  };

  const session = await getDashboardSession();

  session.user = user;
  session.accessToken = tokens.access_token;
  session.refreshToken = tokens.refresh_token;
  session.accessTokenExpiresAt =
    Date.now() + tokens.expires_in * 1000;

  await session.save();

  return user;
}

/**
 * Retorna usuário e access token válidos para uso exclusivo
 * em código executado no servidor.
 */
export async function getDashboardAuthContext(): Promise<{
  user: DashboardUser;
  accessToken: string;
} | null> {
  const session = await getDashboardSession();

  if (
    !session.user?.sub ||
    !session.accessToken ||
    !session.refreshToken ||
    !session.accessTokenExpiresAt
  ) {
    return null;
  }

  const expiresSoon =
    session.accessTokenExpiresAt <=
    Date.now() + ACCESS_TOKEN_REFRESH_WINDOW_MS;

  if (expiresSoon) {
    const identity = getIdentityConfig();
    const configuration = await getOIDCConfig();

    const refreshed = await refreshTokenGrant(
      configuration,
      session.refreshToken,
      {
        resource: identity.resource,
      },
    );

    if (
      !refreshed.access_token ||
      !Number.isFinite(refreshed.expires_in) ||
      !refreshed.expires_in
    ) {
      throw new Error("Identity returned an invalid refresh response");
    }

    session.accessToken = refreshed.access_token;

    // O servidor pode ou não rotacionar o refresh token.
    if (refreshed.refresh_token) {
      session.refreshToken = refreshed.refresh_token;
    }

    session.accessTokenExpiresAt =
      Date.now() + refreshed.expires_in * 1000;

    await session.save();
  }

  return {
    user: session.user,
    accessToken: session.accessToken,
  };
}

/**
 * Encerra a sessão local do Dashboard.
 */
export async function destroyDashboardSession(): Promise<void> {
  const session = await getDashboardSession();
  const transaction = await getOAuthTransactionSession();

  await session.destroy();
  await transaction.destroy();
}
