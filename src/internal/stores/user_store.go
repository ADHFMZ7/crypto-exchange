package stores

import (
	"context"
	"errors"

	"github.com/ADHFMZ7/crypto-exchange/internal/models"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrEmailTaken is returned when an account already uses the address.
var ErrEmailTaken = errors.New("email already registered")

type UserStore struct {
	db *pgxpool.Pool
}

// CreateUser inserts the account and its starting balance in one statement,
// so there is never an account without the money it was promised.
func (store *UserStore) CreateUser(ctx context.Context, fullname, email, hashed_password string,
	currency string, startingBalance int64) (*models.User, error) {

	var user models.User

	err := store.db.QueryRow(ctx, `
		WITH created AS (
			INSERT INTO users (fullname, email, hashed_password)
			VALUES ($1, $2, $3)
			RETURNING id, fullname, email
		), funded AS (
			INSERT INTO balances (user_id, currency, available)
			SELECT id, $4, $5 FROM created
		)
		SELECT id, fullname, email FROM created
	`, fullname, email, hashed_password, currency, startingBalance,
	).Scan(&user.ID, &user.Fullname, &user.Email)

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrEmailTaken
	}
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (store *UserStore) GetByID(ctx context.Context, id int64) (*models.User, error) {

	var user models.User

	err := store.db.QueryRow(ctx,
		"SELECT id, fullname, email FROM users WHERE id = ($1)",
		id).Scan(&user.ID, &user.Fullname, &user.Email)
	if err != nil {
		return nil, err
	}

	return &user, nil
}

func (store *UserStore) GetByEmail(ctx context.Context, email string) (*models.UserAuth, error) {

	var user models.UserAuth

	err := store.db.QueryRow(ctx,
		"SELECT id, fullname, email, hashed_password FROM users WHERE email = ($1)",
		email).Scan(&user.ID, &user.Fullname, &user.Email, &user.Password)
	if err != nil {
		return nil, err
	}

	return &user, nil
}
