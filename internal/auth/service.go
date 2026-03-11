package auth

import (
	"context"
	"fmt"

	"golang.org/x/crypto/bcrypt"
	"github.com/google/uuid"
)

// UserRecord is the minimal user representation the auth service needs.
// Populated by the adapter in main.go from the user domain's User struct.
type UserRecord struct {
	ID       uuid.UUID
	Email    string
	Username string
	FullName string
	Password string // bcrypt hash
	Role     string
	IsActive bool
}

// UserLoader is the minimal interface auth.Service needs to authenticate users.
// user.Repository satisfies this via the adapter in main.go.
type UserLoader interface {
	GetByEmail(ctx context.Context, email string) (*UserRecord, error)
	GetByID(ctx context.Context, id uuid.UUID) (*UserRecord, error)
	UpdateLastLogin(ctx context.Context, id uuid.UUID) error
}

// AuthResponse is returned after successful login.
type AuthResponse struct {
	User      UserRecord `json:"user"`
	TokenPair *TokenPair `json:"tokens"`
}

// LoginInput holds credentials for authentication.
type LoginInput struct {
	Email    string `json:"email"    validate:"required,email"`
	Password string `json:"password" validate:"required"`
}

// Service handles authentication business logic.
type Service interface {
	Login(ctx context.Context, input LoginInput) (*AuthResponse, error)
	RefreshToken(ctx context.Context, refreshToken string) (*TokenPair, error)
	Logout(ctx context.Context, userID uuid.UUID, refreshToken string) error
}

type service struct {
	userLoader UserLoader
	jwtService *JWTService
}

// NewService creates a new auth service.
func NewService(userLoader UserLoader, jwtService *JWTService) Service {
	return &service{
		userLoader: userLoader,
		jwtService: jwtService,
	}
}

func (s *service) Login(ctx context.Context, input LoginInput) (*AuthResponse, error) {
	u, err := s.userLoader.GetByEmail(ctx, input.Email)
	if err != nil {
		// Return generic error to avoid email enumeration
		return nil, ErrInvalidCredentials
	}

	if !u.IsActive {
		return nil, ErrAccountInactive
	}

	if err := bcrypt.CompareHashAndPassword([]byte(u.Password), []byte(input.Password)); err != nil {
		return nil, ErrInvalidCredentials
	}

	tokens, err := s.jwtService.GenerateTokenPair(UserSubject{
		ID:       u.ID,
		Email:    u.Email,
		Username: u.Username,
		Role:     u.Role,
	})
	if err != nil {
		return nil, fmt.Errorf("auth.Login: generate tokens: %w", err)
	}

	// Update last login (non-critical — ignore error)
	_ = s.userLoader.UpdateLastLogin(ctx, u.ID)

	return &AuthResponse{User: *u, TokenPair: tokens}, nil
}

func (s *service) RefreshToken(ctx context.Context, refreshToken string) (*TokenPair, error) {
	userID, err := s.jwtService.ValidateRefreshToken(refreshToken)
	if err != nil {
		return nil, err
	}

	u, err := s.userLoader.GetByID(ctx, userID)
	if err != nil {
		return nil, ErrTokenInvalid
	}
	if !u.IsActive {
		return nil, ErrAccountInactive
	}

	return s.jwtService.GenerateTokenPair(UserSubject{
		ID:       u.ID,
		Email:    u.Email,
		Username: u.Username,
		Role:     u.Role,
	})
}

func (s *service) Logout(_ context.Context, _ uuid.UUID, _ string) error {
	// Phase 1: stateless logout (client discards token).
	// Phase 2: persist token to a revocation list / Redis.
	return nil
}
