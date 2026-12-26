package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/database"
	"github.com/google/uuid"
)

func TestUsers(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db, "../../../database"); err != nil {
		t.Fatal(err)
	}
	users := &postgres.Users{DB: db}
	ctx := context.Background()

	id := uuid.NewString()
	u := &accounts.User{ID: id, UserName: "a-" + id[:8], EmailAddress: id + "@example.com", CreatedAt: time.Now(), PasswordHash: accounts.LockedPassword}
	if err := users.Add(ctx, u); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM users WHERE id = $1", id) })

	if got, err := users.ByID(ctx, id); err != nil || got.UserName != u.UserName || got.PasswordHash != u.PasswordHash {
		t.Errorf("ByID = %+v, %v", got, err)
	}
	if got, err := users.ByEmail(ctx, strings.ToUpper(u.EmailAddress)); err != nil || got.ID != id {
		t.Errorf("ByEmail in capitals = %+v, %v", got, err)
	}

	dupEmail := *u
	dupEmail.ID, dupEmail.UserName = uuid.NewString(), "other-"+id[:8]
	if err := users.Add(ctx, &dupEmail); !errors.Is(err, accounts.ErrEmailTaken) {
		t.Errorf("duplicate email: %v", err)
	}
	dupName := *u
	dupName.ID, dupName.EmailAddress = uuid.NewString(), "other-"+u.EmailAddress
	if err := users.Add(ctx, &dupName); !errors.Is(err, accounts.ErrUserNameTaken) {
		t.Errorf("duplicate username: %v", err)
	}
	if _, err := users.ByGoogleID(ctx, ""); !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("an empty Google ID found someone: %v", err)
	}
	if err := users.SetGoogleID(ctx, id, "g-"+id); err != nil {
		t.Fatal(err)
	}
	if got, err := users.ByGoogleID(ctx, "g-"+id); err != nil || got.ID != id || got.GoogleID != "g-"+id {
		t.Errorf("ByGoogleID = %+v, %v", got, err)
	}
	dupGoogle := *u
	dupGoogle.ID, dupGoogle.EmailAddress, dupGoogle.UserName, dupGoogle.GoogleID = uuid.NewString(), "g-"+u.EmailAddress, "g-"+id[:8], "g-"+id
	if err := users.Add(ctx, &dupGoogle); err == nil {
		users.Delete(ctx, dupGoogle.ID)
		t.Error("two accounts share a Google ID")
	}
	if _, err := users.ByID(ctx, uuid.NewString()); !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("ByID missing: %v", err)
	}
	if _, err := users.ByEmail(ctx, "nobody-"+u.EmailAddress); !errors.Is(err, accounts.ErrNotFound) {
		t.Errorf("ByEmail missing: %v", err)
	}
}
