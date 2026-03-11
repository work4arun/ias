package auth

import (
	"github.com/iassist/lms/pkg/render"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/iassist/lms/pkg/response"
)

// RegisterInput is the input for user registration.
type RegisterInput struct {
	Email    string `json:"email"`
	Username string `json:"username"`
	FullName string `json:"full_name"`
	Password string `json:"password"`
}

// Registration-specific errors returned by UserRegistrar.
var (
	ErrRegDuplicateEmail    = errors.New("auth: email already registered")
	ErrRegDuplicateUsername = errors.New("auth: username already taken")
)

// UserRegistrar is the minimal interface auth.Handler needs to register users.
// Implemented by the adapter in main.go backed by user.Service.
type UserRegistrar interface {
	Register(ctx context.Context, input RegisterInput) (*UserRecord, error)
}

// Handler handles HTTP requests for authentication endpoints.
type Handler struct {
	authSvc  Service
	registrar UserRegistrar
	tmpl     render.Template
}

// NewHandler creates a new auth HTTP handler.
func NewHandler(authSvc Service, registrar UserRegistrar, tmpl render.Template) *Handler {
	return &Handler{authSvc: authSvc, registrar: registrar, tmpl: tmpl}
}

// --- API Handlers ---

// APILogin handles POST /api/v1/auth/login
func (h *Handler) APILogin(w http.ResponseWriter, r *http.Request) {
	var input LoginInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	resp, err := h.authSvc.Login(r.Context(), input)
	if err != nil {
		switch err {
		case ErrInvalidCredentials:
			response.Error(w, http.StatusUnauthorized, "invalid email or password")
		case ErrAccountInactive:
			response.Error(w, http.StatusForbidden, "account is inactive")
		default:
			response.Error(w, http.StatusInternalServerError, "login failed")
		}
		return
	}

	response.JSON(w, http.StatusOK, resp)
}

// APIRegister handles POST /api/v1/auth/register
func (h *Handler) APIRegister(w http.ResponseWriter, r *http.Request) {
	var input RegisterInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	u, err := h.registrar.Register(r.Context(), input)
	if err != nil {
		switch {
		case errors.Is(err, ErrRegDuplicateEmail):
			response.Error(w, http.StatusConflict, "email already registered")
		case errors.Is(err, ErrRegDuplicateUsername):
			response.Error(w, http.StatusConflict, "username already taken")
		default:
			response.Error(w, http.StatusInternalServerError, "registration failed")
		}
		return
	}

	response.JSON(w, http.StatusCreated, u)
}

// APIRefreshToken handles POST /api/v1/auth/refresh
func (h *Handler) APIRefreshToken(w http.ResponseWriter, r *http.Request) {
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.RefreshToken == "" {
		response.Error(w, http.StatusBadRequest, "refresh_token required")
		return
	}

	tokens, err := h.authSvc.RefreshToken(r.Context(), body.RefreshToken)
	if err != nil {
		response.Error(w, http.StatusUnauthorized, "invalid or expired refresh token")
		return
	}

	response.JSON(w, http.StatusOK, tokens)
}

// APILogout handles POST /api/v1/auth/logout
func (h *Handler) APILogout(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

// --- UI Handlers (HTMX + Go Templates) ---

// ShowLogin renders GET /login
func (h *Handler) ShowLogin(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{
		"Title":    "Sign In — iAssist LMS",
		"PageName": "login",
	}
	if err := h.tmpl.ExecuteTemplate(w, "login.html", data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

// HandleLogin handles POST /login (HTMX form submit)
func (h *Handler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	log.Printf("HandleLogin executed for email: %s", r.FormValue("email"))

	input := LoginInput{
		Email:    r.FormValue("email"),
		Password: r.FormValue("password"),
	}

	resp, err := h.authSvc.Login(r.Context(), input)
	if err != nil {
		log.Printf("HandleLogin error for %s: %v", input.Email, err)
		data := map[string]any{
			"Error": "Invalid email or password. Please try again.",
		}
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Reswap", "innerHTML")
			if tmplErr := h.tmpl.ExecuteTemplate(w, "partials/auth_error.html", data); tmplErr != nil {
				http.Error(w, "template error", http.StatusInternalServerError)
			}
		} else {
			data["Title"] = "Sign In — iAssist LMS"
			data["PageName"] = "login"
			if tmplErr := h.tmpl.ExecuteTemplate(w, "login.html", data); tmplErr != nil {
				http.Error(w, "template error", http.StatusInternalServerError)
			}
		}
		return
	}

	// Set JWT in HttpOnly cookie
	http.SetCookie(w, &http.Cookie{
		Name:     "access_token",
		Value:    resp.TokenPair.AccessToken,
		HttpOnly: true,
		Secure:   false, // set true in production
		SameSite: http.SameSiteLaxMode,
		Path:     "/",
		Expires:  resp.TokenPair.ExpiresAt,
	})
	http.SetCookie(w, &http.Cookie{
		Name:     "refresh_token",
		Value:    resp.TokenPair.RefreshToken,
		HttpOnly: true,
		Secure:   false,
		SameSite: http.SameSiteLaxMode,
		Path:     "/",
	})

	// Redirect to dashboard
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/dashboard")
		w.WriteHeader(http.StatusOK)
	} else {
		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
	}
}

// ShowRegister renders GET /register
func (h *Handler) ShowRegister(w http.ResponseWriter, r *http.Request) {
	data := map[string]any{
		"Title":    "Create Account — iAssist LMS",
		"PageName": "register",
	}
	if err := h.tmpl.ExecuteTemplate(w, "register.html", data); err != nil {
		http.Error(w, "template error", http.StatusInternalServerError)
	}
}

// HandleRegister handles POST /register (HTMX form submit)
func (h *Handler) HandleRegister(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}

	input := RegisterInput{
		Email:    r.FormValue("email"),
		Username: r.FormValue("username"),
		FullName: r.FormValue("full_name"),
		Password: r.FormValue("password"),
	}

	_, err := h.registrar.Register(r.Context(), input)
	if err != nil {
		log.Printf("HandleRegister error for %s: %v", input.Email, err)
		errMsg := "Registration failed. Please try again."
		if errors.Is(err, ErrRegDuplicateEmail) {
			errMsg = "This email is already registered."
		} else if errors.Is(err, ErrRegDuplicateUsername) {
			errMsg = "This username is already taken."
		}
		data := map[string]any{"Error": errMsg}
		
		if r.Header.Get("HX-Request") == "true" {
			w.Header().Set("HX-Reswap", "innerHTML")
			if tmplErr := h.tmpl.ExecuteTemplate(w, "partials/auth_error.html", data); tmplErr != nil {
				http.Error(w, "template error", http.StatusInternalServerError)
			}
		} else {
			data["Title"] = "Create Account — iAssist LMS"
			data["PageName"] = "register"
			if tmplErr := h.tmpl.ExecuteTemplate(w, "register.html", data); tmplErr != nil {
				http.Error(w, "template error", http.StatusInternalServerError)
			}
		}
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login?registered=1")
		w.WriteHeader(http.StatusOK)
	} else {
		http.Redirect(w, r, "/login?registered=1", http.StatusSeeOther)
	}
}

// HandleLogout handles POST /logout
func (h *Handler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "access_token", MaxAge: -1, Path: "/"})
	http.SetCookie(w, &http.Cookie{Name: "refresh_token", MaxAge: -1, Path: "/"})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
