package auth

import "context"

// contextKey is an unexported type for context keys in the auth package.
type contextKey int

const claimsContextKey contextKey = 0

// SetClaims stores JWT claims in the request context.
func SetClaims(ctx context.Context, c *Claims) context.Context {
	return context.WithValue(ctx, claimsContextKey, c)
}

// ClaimsFromContext retrieves JWT claims from the context.
// Returns nil if no claims are present (unauthenticated request).
func ClaimsFromContext(ctx context.Context) *Claims {
	c, _ := ctx.Value(claimsContextKey).(*Claims)
	return c
}
