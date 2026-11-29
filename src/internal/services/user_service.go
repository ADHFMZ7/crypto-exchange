package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/ADHFMZ7/crypto-exchange/internal/auth"
	"github.com/ADHFMZ7/crypto-exchange/internal/models"
	"github.com/ADHFMZ7/crypto-exchange/internal/stores"
)

type UserService struct {
	store *stores.UserStore
}

func NewUserService(userStore *stores.UserStore) *UserService {
	return &UserService{store: userStore}
}

// What every new account starts with: 10,000.00 USD, in cents.
const (
	startingCurrency = "USD"
	startingBalance  = 1_000_000
)

// ErrInvalidSignup wraps every reason a registration is refused before it
// reaches the database.
var ErrInvalidSignup = errors.New("invalid signup")

func (s *UserService) RegisterUser(ctx context.Context, email, fullname, password string) (*models.User, error) {
	switch {
	case !strings.Contains(email, "@"):
		return nil, fmt.Errorf("%w: email must be an email address", ErrInvalidSignup)
	case strings.TrimSpace(fullname) == "":
		return nil, fmt.Errorf("%w: full name is required", ErrInvalidSignup)
	case len(password) < 8 || len(password) > 72: // 72 bytes is bcrypt's limit
		return nil, fmt.Errorf("%w: password must be 8 to 72 bytes", ErrInvalidSignup)
	}

	hashed_password, err := auth.HashPassword(password)
	if err != nil {
		return nil, err
	}

	return s.store.CreateUser(ctx, fullname, email, hashed_password, startingCurrency, startingBalance)
}

func (s *UserService) GetUserByID(ctx context.Context, id int64) (*models.User, error) {
	return s.store.GetByID(ctx, id)
}

func (s *UserService) GetUserByEmail(ctx context.Context, email string) (*models.UserAuth, error) {
	return s.store.GetByEmail(ctx, email)
}
