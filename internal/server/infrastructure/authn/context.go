package authn

import "context"

type principalContextKey struct{}

func WithPrincipal(
	ctx context.Context,
	principal *Principal,
) context.Context {
	return context.WithValue(
		ctx,
		principalContextKey{},
		principal,
	)
}

func PrincipalFromContext(
	ctx context.Context,
) (*Principal, bool) {
	principal, ok := ctx.Value(
		principalContextKey{},
	).(*Principal)

	if !ok || principal == nil {
		return nil, false
	}

	return principal, true
}
