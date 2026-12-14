package authn

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	maxJWKSResponseBytes = 1 << 29
	jwksRefreshCooldown  = 10 * time.Second
)

var ErrUnknownSigningKey = errors.New("unknown JWT signing key")

type jwksDocument struct {
	Keys []jwk `json:"keys"`
}

type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	Kid string `json:"kid"`
	X   string `json:"x"`
	Use string `json:"use"`
	Alg string `json:"alg"`
}

type jwksCache struct {
	endpoint string
	client   *http.Client
	ttl      time.Duration
	now      func() time.Time

	mu            sync.Mutex
	keys          map[string]ed25519.PublicKey
	fetchedAt     time.Time
	lastRefreshAt time.Time
}

func newJWKSCache(
	endpoint string,
	client *http.Client,
	ttl time.Duration,
	now func() time.Time,
) *jwksCache {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}

	if now == nil {
		now = time.Now
	}

	return &jwksCache{
		endpoint: endpoint,
		client:   client,
		ttl:      ttl,
		now:      now,
		keys:     make(map[string]ed25519.PublicKey),
	}
}

func (c *jwksCache) key(
	ctx context.Context,
	kid string,
) (ed25519.PublicKey, error) {
	if kid == "" {
		return nil, errors.New("JWT kid is required")
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()

	key, exists := c.keys[kid]
	cacheFresh := exists && now.Sub(c.fetchedAt) < c.ttl

	if cacheFresh {
		return clonePublicKey(key), nil
	}

	// Evita que tokens com KIDs aleatórios provoquem uma
	// consulta ao Identity a cada requisição.
	if now.Sub(c.lastRefreshAt) < jwksRefreshCooldown {
		if exists {
			return clonePublicKey(key), nil
		}

		return nil, ErrUnknownSigningKey
	}

	if err := c.refresh(ctx); err != nil {
		return nil, fmt.Errorf("refresh JWKS: %w", err)
	}

	key, exists = c.keys[kid]
	if !exists {
		return nil, ErrUnknownSigningKey
	}

	return clonePublicKey(key), nil
}

func (c *jwksCache) refresh(
	ctx context.Context,
) error {
	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		c.endpoint,
		nil,
	)
	if err != nil {
		return err
	}

	request.Header.Set("Accept", "application/json")

	response, err := c.client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return fmt.Errorf(
			"JWKS endpoint returned HTTP %d",
			response.StatusCode,
		)
	}

	body, err := io.ReadAll(
		io.LimitReader(
			response.Body,
			maxJWKSResponseBytes+1,
		),
	)
	if err != nil {
		return err
	}

	if len(body) > maxJWKSResponseBytes {
		return errors.New("JWKS response exceeds size limit")
	}

	var document jwksDocument

	if err := json.Unmarshal(body, &document); err != nil {
		return fmt.Errorf("decode JWKS: %w", err)
	}

	nextKeys := make(map[string]ed25519.PublicKey)

	for _, item := range document.Keys {
		// Nosso Identity está configurado para EdDSA com Ed25519.
		// Outras chaves publicadas são ignoradas.
		if item.Kty != "OKP" || item.Crv != "Ed25519" {
			continue
		}

		if item.Use != "" && item.Use != "sig" {
			continue
		}

		if item.Alg != "" && item.Alg != "EdDSA" {
			continue
		}

		if item.Kid == "" || item.X == "" {
			continue
		}

		publicKeyBytes, err := base64.RawURLEncoding.DecodeString(
			item.X,
		)
		if err != nil {
			return fmt.Errorf(
				"invalid public key encoding for kid %q",
				item.Kid,
			)
		}

		if len(publicKeyBytes) != ed25519.PublicKeySize {
			return fmt.Errorf(
				"invalid Ed25519 public key size for kid %q",
				item.Kid,
			)
		}

		if _, exists := nextKeys[item.Kid]; exists {
			return fmt.Errorf(
				"duplicate JWKS key ID %q",
				item.Kid,
			)
		}

		nextKeys[item.Kid] = ed25519.PublicKey(publicKeyBytes)
	}

	if len(nextKeys) == 0 {
		return errors.New("JWKS contains no supported Ed25519 signing keys")
	}

	c.keys = nextKeys
	c.fetchedAt = c.now()
	c.lastRefreshAt = c.fetchedAt

	return nil
}

func clonePublicKey(
	key ed25519.PublicKey,
) ed25519.PublicKey {
	return append(ed25519.PublicKey(nil), key...)
}
