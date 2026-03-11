package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/iassist/lms/internal/auth"
	"github.com/iassist/lms/pkg/response"
)

// ClaimsFromContext retrieves JWT claims from the request context.
// Thin wrapper around auth.ClaimsFromContext kept for backward compatibility
// with all domain handlers that already import middleware.
func ClaimsFromContext(ctx context.Context) *auth.Claims {
	return auth.ClaimsFromContext(ctx)
}

// Authenticate extracts and validates the JWT from either:
//   - Authorization: Bearer <token> header (API clients)
//   - access_token HttpOnly cookie (browser clients)
func Authenticate(jwtSvc *auth.JWTService) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tokenStr := extractToken(r)
			if tokenStr == "" {
				if isAPIRequest(r) {
					response.Error(w, http.StatusUnauthorized, "authentication required")
				} else {
					http.Redirect(w, r, "/login", http.StatusSeeOther)
				}
				return
			}

			claims, err := jwtSvc.ValidateAccessToken(tokenStr)
			if err != nil {
				if isAPIRequest(r) {
					response.Error(w, http.StatusUnauthorized, "invalid or expired token")
				} else {
					http.Redirect(w, r, "/login", http.StatusSeeOther)
				}
				return
			}

			ctx := auth.SetClaims(r.Context(), claims)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RequireRole returns a middleware that enforces one or more roles.
// Roles are plain strings matching auth.RoleAdmin / RoleInstructor / RoleStudent.
func RequireRole(roles ...string) func(next http.Handler) http.Handler {
	allowed := make(map[string]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims := ClaimsFromContext(r.Context())
			if claims == nil {
				response.Error(w, http.StatusUnauthorized, "authentication required")
				return
			}
			if _, ok := allowed[claims.Role]; !ok {
				response.Error(w, http.StatusForbidden, "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAdmin is a convenience wrapper for admin-only routes.
func RequireAdmin(next http.Handler) http.Handler {
	return RequireRole(auth.RoleAdmin)(next)
}

// RequireInstructor allows admins and instructors.
func RequireInstructor(next http.Handler) http.Handler {
	return RequireRole(auth.RoleAdmin, auth.RoleInstructor)(next)
}

// extractToken reads the Bearer token from Authorization header or cookie.
func extractToken(r *http.Request) string {
	// 1. Authorization header (API)
	if bearer := r.Header.Get("Authorization"); strings.HasPrefix(bearer, "Bearer ") {
		return strings.TrimPrefix(bearer, "Bearer ")
	}
	// 2. HttpOnly cookie (browser)
	if cookie, err := r.Cookie("access_token"); err == nil {
		return cookie.Value
	}
	return ""
}

func isAPIRequest(r *http.Request) bool {
	return strings.HasPrefix(r.URL.Path, "/api/")
}
