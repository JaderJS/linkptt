package authn

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type verifierTestClaims struct {
	jwt.RegisteredClaims

	ClientID        string `json:"client_id"`
	AuthorizedParty string `json:"azp,omitempty"`
	SessionID       string `json:"sid,omitempty"`
	Scope           string `json:"scope"`
}

type verifierTestEnvironment struct {
	verifier        *Verifier
	server          *httptest.Server
	issuer          string
	resource        string
	userInfoSubject string
	kid             string
	now             time.Time
	privateKey      ed25519.PrivateKey
}

func newVerifierTestEnvironment(
	t *testing.T,
) *verifierTestEnvironment {
	t.Helper()

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate Ed25519 key: %v", err)
	}

	env := &verifierTestEnvironment{
		resource:        "https://linkptt.fieldlink.net.br",
		kid:             "test-signing-key",
		userInfoSubject: "user-123",
		now:             time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
		privateKey:      privateKey,
	}

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")

			switch r.URL.Path {

			case "/userinfo":
				if !strings.HasPrefix(
					r.Header.Get("Authorization"),
					"Bearer ",
				) {
					http.Error(w, "unauthorized", http.StatusUnauthorized)
					return
				}

				_ = json.NewEncoder(w).Encode(map[string]string{
					"sub":  env.userInfoSubject,
					"name": "Operador de Rádio",
				})

			case "/issuer/.well-known/openid-configuration":
				_ = json.NewEncoder(w).Encode(discoveryDocument{
					Issuer:           env.issuer,
					JWKSURI:          env.server.URL + "/jwks",
					UserInfoEndpoint: env.server.URL + "/userinfo",
				})

			case "/jwks":
				_ = json.NewEncoder(w).Encode(jwksDocument{
					Keys: []jwk{
						{
							Kty: "OKP",
							Crv: "Ed25519",
							Kid: env.kid,
							X: base64.RawURLEncoding.EncodeToString(
								publicKey,
							),
							Use: "sig",
							Alg: "EdDSA",
						},
					},
				})

			default:
				http.NotFound(w, r)
			}
		},
	))

	env.server = server
	env.issuer = server.URL + "/issuer"

	t.Cleanup(server.Close)

	verifier, err := NewVerifier(
		context.Background(),
		Config{
			Issuer:   env.issuer,
			Resource: env.resource,
			CacheTTL: time.Hour,
			Now: func() time.Time {
				return env.now
			},
		},
	)
	if err != nil {
		t.Fatalf("create verifier: %v", err)
	}

	env.verifier = verifier

	return env
}

func (env *verifierTestEnvironment) claims() *verifierTestClaims {
	return &verifierTestClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:   env.issuer,
			Subject:  "user-123",
			Audience: jwt.ClaimStrings{env.resource},
			ExpiresAt: jwt.NewNumericDate(
				env.now.Add(time.Hour),
			),
			IssuedAt: jwt.NewNumericDate(
				env.now.Add(-time.Minute),
			),
			NotBefore: jwt.NewNumericDate(
				env.now.Add(-time.Minute),
			),
		},
		ClientID:        "native-client",
		AuthorizedParty: "native-client",
		SessionID:       "session-123",
		Scope:           "openid profile email linkptt:access",
	}
}

func (env *verifierTestEnvironment) signToken(
	t *testing.T,
	claims *verifierTestClaims,
	privateKey ed25519.PrivateKey,
	kid string,
	typ string,
) string {
	t.Helper()

	token := jwt.NewWithClaims(
		jwt.SigningMethodEdDSA,
		claims,
	)

	if kid != "" {
		token.Header["kid"] = kid
	} else {
		delete(token.Header, "kid")
	}

	if typ != "" {
		token.Header["typ"] = typ
	} else {
		delete(token.Header, "typ")
	}

	signed, err := token.SignedString(privateKey)
	if err != nil {
		t.Fatalf("sign access token: %v", err)
	}

	return signed
}

func TestVerifierVerifyAcceptsValidAccessToken(t *testing.T) {
	env := newVerifierTestEnvironment(t)

	rawToken := env.signToken(
		t,
		env.claims(),
		env.privateKey,
		env.kid,
		"at+jwt",
	)

	principal, err := env.verifier.Verify(
		context.Background(),
		rawToken,
	)
	if err != nil {
		t.Fatalf("verify valid access token: %v", err)
	}

	if principal.Subject != "user-123" {
		t.Errorf(
			"unexpected subject: got %q",
			principal.Subject,
		)
	}

	if principal.ClientID != "native-client" {
		t.Errorf(
			"unexpected client ID: got %q",
			principal.ClientID,
		)
	}

	if principal.SessionID != "session-123" {
		t.Errorf(
			"unexpected session ID: got %q",
			principal.SessionID,
		)
	}

	if principal.ExpiresAt.IsZero() {
		t.Error("expected expiration time")
	}

	if principal.IssuedAt.IsZero() {
		t.Error("expected issued-at time")
	}

	foundScope := false
	for _, scope := range principal.Scopes {
		if scope == requiredScope {
			foundScope = true
			break
		}
	}

	if !foundScope {
		t.Error("expected required LinkPTT scope")
	}
}

func TestVerifierVerifyRejectsInvalidAccessTokens(t *testing.T) {
	tests := []struct {
		name    string
		prepare func(
			t *testing.T,
			env *verifierTestEnvironment,
			claims *verifierTestClaims,
		) (ed25519.PrivateKey, string, string)
	}{
		{
			name: "invalid signature",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				_, privateKey, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatalf("generate invalid signing key: %v", err)
				}

				return privateKey, env.kid, "at+jwt"
			},
		},
		{
			name: "wrong issuer",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				claims.Issuer = "https://untrusted.example"
				return env.privateKey, env.kid, "at+jwt"
			},
		},
		{
			name: "wrong audience",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				claims.Audience = jwt.ClaimStrings{
					"https://another-resource.example",
				}
				return env.privateKey, env.kid, "at+jwt"
			},
		},
		{
			name: "missing required scope",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				claims.Scope = "openid profile email"
				return env.privateKey, env.kid, "at+jwt"
			},
		},
		{
			name: "expired token",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				claims.ExpiresAt = jwt.NewNumericDate(
					env.now.Add(-time.Minute),
				)
				return env.privateKey, env.kid, "at+jwt"
			},
		},
		{
			name: "wrong token type",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				return env.privateKey, env.kid, "JWT"
			},
		},
		{
			name: "missing key ID",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				return env.privateKey, "", "at+jwt"
			},
		},
		{
			name: "unknown key ID",
			prepare: func(
				t *testing.T,
				env *verifierTestEnvironment,
				claims *verifierTestClaims,
			) (ed25519.PrivateKey, string, string) {
				return env.privateKey, "unknown-key", "at+jwt"
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newVerifierTestEnvironment(t)
			claims := env.claims()

			privateKey, kid, typ := tt.prepare(
				t,
				env,
				claims,
			)

			rawToken := env.signToken(
				t,
				claims,
				privateKey,
				kid,
				typ,
			)

			_, err := env.verifier.Verify(
				context.Background(),
				rawToken,
			)

			if err == nil {
				t.Fatal("expected token to be rejected")
			}
		})
	}
}

func TestVerifierVerifyRejectsMismatchedAuthorizedParty(
	t *testing.T,
) {
	env := newVerifierTestEnvironment(t)
	claims := env.claims()

	claims.AuthorizedParty = "another-client"

	rawToken := env.signToken(
		t,
		claims,
		env.privateKey,
		env.kid,
		"at+jwt",
	)

	_, err := env.verifier.Verify(
		context.Background(),
		rawToken,
	)

	if err == nil {
		t.Fatal("expected mismatched azp to be rejected")
	}
}

func TestVerifierVerifyRejectsMissingRequiredClaims(
	t *testing.T,
) {
	tests := []struct {
		name   string
		mutate func(*verifierTestClaims)
	}{
		{
			name: "missing subject",
			mutate: func(claims *verifierTestClaims) {
				claims.Subject = ""
			},
		},
		{
			name: "missing client ID",
			mutate: func(claims *verifierTestClaims) {
				claims.ClientID = ""
			},
		},
		{
			name: "missing issued-at",
			mutate: func(claims *verifierTestClaims) {
				claims.IssuedAt = nil
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newVerifierTestEnvironment(t)
			claims := env.claims()

			tt.mutate(claims)

			rawToken := env.signToken(
				t,
				claims,
				env.privateKey,
				env.kid,
				"at+jwt",
			)

			_, err := env.verifier.Verify(
				context.Background(),
				rawToken,
			)

			if err == nil {
				t.Fatal("expected token to be rejected")
			}
		})
	}
}

func TestVerifierVerifyWrapsInvalidJWTError(t *testing.T) {
	env := newVerifierTestEnvironment(t)

	_, err := env.verifier.Verify(
		context.Background(),
		"not-a-valid-jwt",
	)

	if !errors.Is(err, ErrInvalidAccessToken) {
		t.Fatalf(
			"expected ErrInvalidAccessToken, got %v",
			err,
		)
	}
}

func TestVerifierResolveDisplayName(t *testing.T) {
	env := newVerifierTestEnvironment(t)

	name, err := env.verifier.ResolveDisplayName(
		context.Background(),
		"test-access-token",
		"user-123",
	)

	if err != nil {
		t.Fatalf("ResolveDisplayName() error = %v", err)
	}

	if name != "Operador de Rádio" {
		t.Fatalf("name = %q, want Operador de Rádio", name)
	}
}

func TestVerifierResolveDisplayNameRejectsSubjectMismatch(t *testing.T) {
	env := newVerifierTestEnvironment(t)
	env.userInfoSubject = "another-user"

	_, err := env.verifier.ResolveDisplayName(
		context.Background(),
		"test-access-token",
		"user-123",
	)

	if err == nil {
		t.Fatal("expected subject mismatch error")
	}
}
