package authn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	requiredScope = "linkptt:access"

	defaultHTTPTimeout = 5 * time.Second
	maxDiscoveryBytes  = 1 << 20
)

var ErrInvalidAccessToken = errors.New("invalid access token")

type Config struct {
	Issuer   string
	Resource string

	HTTPClient *http.Client
	CacheTTL   time.Duration
	Now        func() time.Time
}

type Principal struct {
	Subject   string
	ClientID  string
	SessionID string

	Scopes    []string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type discoveryDocument struct {
	Issuer           string `json:"issuer"`
	JWKSURI          string `json:"jwks_uri"`
	UserInfoEndpoint string `json:"userinfo_endpoint"`
}

type accessTokenClaims struct {
	jwt.RegisteredClaims

	ClientID        string `json:"client_id"`
	AuthorizedParty string `json:"azp,omitempty"`
	SessionID       string `json:"sid,omitempty"`
	Scope           string `json:"scope"`
}

type Verifier struct {
	issuer   string
	resource string

	client           *http.Client
	userInfoEndpoint string

	jwks *jwksCache
	now  func() time.Time
}

func NewVerifier(
	ctx context.Context,
	config Config,
) (*Verifier, error) {
	if ctx == nil {
		return nil, errors.New("authentication context is required")
	}

	if strings.TrimSpace(config.Issuer) == "" {
		return nil, errors.New("identity issuer is required")
	}

	if strings.TrimSpace(config.Resource) == "" {
		return nil, errors.New("identity resource is required")
	}

	issuerURL, err := validateEndpointURL(
		config.Issuer,
		"identity issuer",
	)
	if err != nil {
		return nil, err
	}

	resourceURL, err := url.Parse(config.Resource)
	if err != nil ||
		!resourceURL.IsAbs() ||
		resourceURL.Fragment != "" {
		return nil, errors.New("identity resource must be an absolute URI without fragment")
	}

	issuer := strings.TrimRight(issuerURL.String(), "/")
	resource := config.Resource

	now := config.Now
	if now == nil {
		now = time.Now
	}

	client := config.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: defaultHTTPTimeout,
		}
	} else {
		// Não seguimos redirects para Discovery ou JWKS.
		// Evita trocar silenciosamente o destino confiável.
		clone := *client

		if clone.Timeout <= 0 {
			clone.Timeout = defaultHTTPTimeout
		}

		clone.CheckRedirect = func(
			request *http.Request,
			via []*http.Request,
		) error {
			return http.ErrUseLastResponse
		}

		client = &clone
	}

	if client.CheckRedirect == nil {
		clone := *client
		clone.CheckRedirect = func(
			request *http.Request,
			via []*http.Request,
		) error {
			return http.ErrUseLastResponse
		}
		client = &clone
	}

	discoveryURL := issuer +
		"/.well-known/openid-configuration"

	var discovery discoveryDocument

	if err := fetchJSON(
		ctx,
		client,
		discoveryURL,
		&discovery,
	); err != nil {
		return nil, fmt.Errorf(
			"load OIDC discovery: %w",
			err,
		)
	}

	if discovery.Issuer != issuer {
		return nil, fmt.Errorf(
			"OIDC issuer mismatch: expected %q, received %q",
			issuer,
			discovery.Issuer,
		)
	}

	if discovery.JWKSURI == "" {
		return nil, errors.New("OIDC discovery does not contain jwks_uri")
	}

	jwksURL, err := validateEndpointURL(
		discovery.JWKSURI,
		"JWKS URI",
	)
	if err != nil {
		return nil, err
	}

	var userInfoEndpoint string

	if discovery.UserInfoEndpoint != "" {
		userInfoURL, err := validateEndpointURL(
			discovery.UserInfoEndpoint,
			"UserInfo endpoint",
		)
		if err != nil {
			return nil, err
		}

		if issuerURL.Scheme == "https" && userInfoURL.Scheme != "https" {
			return nil, errors.New(
				"UserInfo endpoint must use HTTPS when issuer uses HTTPS",
			)
		}

		userInfoEndpoint = userInfoURL.String()
	}

	// Não aceitamos downgrade HTTPS -> HTTP.
	if issuerURL.Scheme == "https" && jwksURL.Scheme != "https" {
		return nil, errors.New("JWKS URI must use HTTPS when issuer uses HTTPS")
	}

	return &Verifier{
		issuer:           issuer,
		resource:         resource,
		client:           client,
		userInfoEndpoint: userInfoEndpoint,
		now:              now,
		jwks: newJWKSCache(
			jwksURL.String(),
			client,
			config.CacheTTL,
			now,
		),
	}, nil
}

func (v *Verifier) Verify(
	ctx context.Context,
	rawToken string,
) (*Principal, error) {
	if v == nil || v.jwks == nil {
		return nil, errors.New("access token verifier unavailable")
	}

	if ctx == nil {
		return nil, errors.New("authentication context is required")
	}

	rawToken = strings.TrimSpace(rawToken)

	if rawToken == "" || len(rawToken) > 16*1024 {
		return nil, ErrInvalidAccessToken
	}

	if strings.Count(rawToken, ".") != 2 {
		return nil, ErrInvalidAccessToken
	}

	claims := &accessTokenClaims{}

	token, err := jwt.ParseWithClaims(
		rawToken,
		claims,
		func(token *jwt.Token) (any, error) {
			// Nunca confiar no algoritmo anunciado pelo próprio token.
			if token.Method.Alg() != jwt.SigningMethodEdDSA.Alg() {
				return nil, errors.New("unexpected JWT signing algorithm")
			}

			// O Identity emite Access Tokens RFC 9068 com typ=at+jwt.
			if token.Header["typ"] != "at+jwt" {
				return nil, errors.New("unexpected JWT type")
			}

			kid, ok := token.Header["kid"].(string)
			if !ok || kid == "" {
				return nil, errors.New("JWT kid is missing")
			}

			return v.jwks.key(ctx, kid)
		},
		jwt.WithValidMethods([]string{
			jwt.SigningMethodEdDSA.Alg(),
		}),
		jwt.WithIssuer(v.issuer),
		jwt.WithAudience(v.resource),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithLeeway(30*time.Second),
		jwt.WithTimeFunc(v.now),
		jwt.WithStrictDecoding(),
	)
	if err != nil {
		return nil, fmt.Errorf(
			"%w: %v",
			ErrInvalidAccessToken,
			err,
		)
	}

	if token == nil || !token.Valid {
		return nil, ErrInvalidAccessToken
	}

	if claims.Subject == "" {
		return nil, errors.New("access token subject is missing")
	}

	if claims.ClientID == "" {
		return nil, errors.New("access token client_id is missing")
	}

	if claims.IssuedAt == nil {
		return nil, errors.New("access token iat is missing")
	}

	if claims.ExpiresAt == nil {
		return nil, errors.New("access token exp is missing")
	}

	// Se azp estiver presente, ele precisa corresponder ao cliente.
	if claims.AuthorizedParty != "" &&
		claims.AuthorizedParty != claims.ClientID {
		return nil, errors.New("access token azp does not match client_id")
	}

	// Exigimos a permissão específica para o LinkPTT.
	scopes := strings.Fields(claims.Scope)

	if !containsScope(scopes, requiredScope) {
		return nil, errors.New("access token lacks required scope")
	}

	// A biblioteca já validou WithAudience.
	// Mantemos a conferência explícita para deixar a política clara.

	return &Principal{
		Subject:   claims.Subject,
		ClientID:  claims.ClientID,
		SessionID: claims.SessionID,
		Scopes:    scopes,
		IssuedAt:  claims.IssuedAt.Time,
		ExpiresAt: claims.ExpiresAt.Time,
	}, nil
}

func containsScope(
	scopes []string,
	expected string,
) bool {
	for _, scope := range scopes {
		if scope == expected {
			return true
		}
	}

	return false
}

func fetchJSON(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	destination any,
) error {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		endpoint,
		nil,
	)
	if err != nil {
		return err
	}

	request.Header.Set("Accept", "application/json")

	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf(
			"endpoint returned HTTP %d",
			response.StatusCode,
		)
	}

	body, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxDiscoveryBytes+1,
		),
	)
	if err != nil {
		return err
	}

	if len(body) > maxDiscoveryBytes {
		return errors.New("discovery response exceeds size limit")
	}

	if err := json.Unmarshal(body, destination); err != nil {
		return fmt.Errorf("decode discovery response: %w", err)
	}

	return nil
}

func validateEndpointURL(
	raw string,
	name string,
) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("%s is invalid: %w", name, err)
	}

	if !parsed.IsAbs() ||
		parsed.Host == "" ||
		parsed.User != nil ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return nil, fmt.Errorf("%s must be an absolute HTTP(S) URL without credentials, query or fragment", name)
	}

	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, fmt.Errorf("%s must use HTTP or HTTPS", name)
	}

	if parsed.Scheme == "http" && !isLoopbackHost(parsed.Hostname()) {
		return nil, fmt.Errorf("%s must use HTTPS outside localhost", name)
	}

	return parsed, nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}

	ip := net.ParseIP(host)

	return ip != nil && ip.IsLoopback()
}

func (v *Verifier) ResolveDisplayName(
	ctx context.Context,
	accessToken string,
	expectedSubject string,
) (string, error) {
	if v == nil || v.client == nil || v.userInfoEndpoint == "" {
		return "", errors.New("OIDC UserInfo endpoint unavailable")
	}

	if ctx == nil {
		return "", errors.New("authentication context is required")
	}

	accessToken = strings.TrimSpace(accessToken)
	expectedSubject = strings.TrimSpace(expectedSubject)

	if accessToken == "" ||
		strings.ContainsAny(accessToken, "\r\n\t ") ||
		expectedSubject == "" {
		return "", errors.New("invalid UserInfo request parameters")
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		v.userInfoEndpoint,
		nil,
	)
	if err != nil {
		return "", err
	}

	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+accessToken)

	response, err := v.client.Do(request)
	if err != nil {
		return "", fmt.Errorf("request OIDC UserInfo: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf(
			"OIDC UserInfo returned HTTP %d",
			response.StatusCode,
		)
	}

	body, err := io.ReadAll(
		io.LimitReader(response.Body, maxDiscoveryBytes+1),
	)
	if err != nil {
		return "", err
	}

	if len(body) > maxDiscoveryBytes {
		return "", errors.New("OIDC UserInfo response exceeds size limit")
	}

	var userInfo struct {
		Subject string `json:"sub"`
		Name    string `json:"name"`
	}

	if err := json.Unmarshal(body, &userInfo); err != nil {
		return "", fmt.Errorf("decode OIDC UserInfo: %w", err)
	}

	if strings.TrimSpace(userInfo.Subject) != expectedSubject {
		return "", errors.New("OIDC UserInfo subject mismatch")
	}

	return strings.TrimSpace(userInfo.Name), nil
}
