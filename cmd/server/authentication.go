package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

func newAccessTokenVerifier() (*authn.Verifier, error) {
	issuer := strings.TrimSpace(
		os.Getenv("LINKPTT_IDENTITY_ISSUER"),
	)

	resource := strings.TrimSpace(
		os.Getenv("LINKPTT_IDENTITY_RESOURCE"),
	)

	if issuer == "" {
		return nil, fmt.Errorf(
			"LINKPTT_IDENTITY_ISSUER não foi configurada",
		)
	}

	if resource == "" {
		return nil, fmt.Errorf(
			"LINKPTT_IDENTITY_RESOURCE não foi configurada",
		)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	verifier, err := authn.NewVerifier(
		ctx,
		authn.Config{
			Issuer:   issuer,
			Resource: resource,
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"initialize identity verifier: %w",
			err,
		)
	}

	return verifier, nil
}
