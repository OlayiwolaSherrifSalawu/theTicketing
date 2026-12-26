// Package postgres stores accounts in PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/lib/pq"
)

const (
	queryTimeout    = 3 * time.Second
	uniqueViolation = "23505"
	selectUser      = "SELECT id, username, email_address, created_at, password, COALESCE(google_id, '') FROM users "
)

// Users implements accounts.Users.
type Users struct {
	DB *sql.DB
	// BeforeDelete lets another area remove what a member owns there, in the
	// transaction that deletes the account. May be nil.
	BeforeDelete func(ctx context.Context, tx *sql.Tx, userID string) error
}

var _ accounts.Users = (*Users)(nil)

func (s *Users) Add(ctx context.Context, u *accounts.User) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	_, err := s.DB.ExecContext(ctx, "INSERT INTO users(id, username, email_address, created_at, password, google_id) VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))",
		u.ID, u.UserName, u.EmailAddress, u.CreatedAt, u.PasswordHash, u.GoogleID)
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == uniqueViolation {
		switch pqErr.Constraint {
		case "users_email_address_key":
			return accounts.ErrEmailTaken
		case "users_username_key":
			return accounts.ErrUserNameTaken
		}
	}
	return err
}

func (s *Users) ByID(ctx context.Context, id string) (*accounts.User, error) {
	return s.one(ctx, selectUser+"WHERE id = $1", id)
}

func (s *Users) ByEmail(ctx context.Context, email string) (*accounts.User, error) {
	return s.one(ctx, selectUser+"WHERE lower(email_address) = lower($1)", email)
}

func (s *Users) ByGoogleID(ctx context.Context, googleID string) (*accounts.User, error) {
	return s.one(ctx, selectUser+"WHERE google_id = $1", googleID)
}

func (s *Users) SetGoogleID(ctx context.Context, id, googleID string) error {
	return s.change(ctx, "UPDATE users SET google_id = $2 WHERE id = $1", id, googleID)
}

func (s *Users) ChangePassword(ctx context.Context, id, oldHash, newHash string) error {
	return s.change(ctx, "UPDATE users SET password = $3 WHERE id = $1 AND password = $2", id, oldHash, newHash)
}

// change runs an update of one account, or returns ErrNotFound.
func (s *Users) change(ctx context.Context, query string, args ...any) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	res, err := s.DB.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return accounts.ErrNotFound
	}
	return nil
}

// Delete removes an account. Shared links and reports go with it through
// their foreign keys (ON DELETE CASCADE).
func (s *Users) Delete(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// The lock keeps the member from booking or publishing until this is done.
	err = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE id = $1 FOR UPDATE", id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return accounts.ErrNotFound
	}
	if err != nil {
		return err
	}
	if s.BeforeDelete != nil {
		if err := s.BeforeDelete(ctx, tx, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id = $1", id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Users) one(ctx context.Context, query, arg string) (*accounts.User, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	u := &accounts.User{}
	err := s.DB.QueryRowContext(ctx, query, arg).Scan(&u.ID, &u.UserName, &u.EmailAddress, &u.CreatedAt, &u.PasswordHash, &u.GoogleID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, accounts.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}
