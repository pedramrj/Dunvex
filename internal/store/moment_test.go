package store

import (
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

// A panel without an owner asks for a new one: whoever opens it first gets it.
func TestHasOwner(t *testing.T) {
	st := openTest(t)
	if err := st.HasOwner(); !errors.Is(err, ErrNoOwner) {
		t.Errorf("nobody: %v", err)
	}
	st.UpsertAdmin("boss", "hash")
	for role, want := range map[string]bool{RoleOwner: true, "": true, RoleReseller: false} {
		if _, err := st.DB.Exec(`UPDATE admins SET role=?`, role); err != nil {
			t.Fatal(err)
		}
		if err := st.HasOwner(); errors.Is(err, ErrNoOwner) == want || err != nil && !errors.Is(err, ErrNoOwner) {
			t.Errorf("role %q: %v", role, err)
		}
	}
	st.DB.Exec(`ALTER TABLE admins RENAME TO gone`)
	if err := st.HasOwner(); err == nil || errors.Is(err, ErrNoOwner) {
		t.Errorf("a table that cannot be read says nothing about the owner: %v", err)
	}
}

// What only holds for now says nothing about the database: a disk that is full, a server that starts.
func TestPassing(t *testing.T) {
	for code, want := range map[string]bool{
		"53100": true, "53300": true, "57P01": true, "57P02": true, "57P03": true, "57014": true, "08006": true, "55P03": true, "40P01": true,
		"3D000": false, "28P01": false, "42501": false, "42703": false, "42P01": false, "55000": false, "XX001": false, "58P01": false,
	} {
		if err := fmt.Errorf("%w: %w", ErrMigrate, &pgconn.PgError{Code: code}); Passing(err) != want {
			t.Errorf("%s: passing %v", code, !want)
		}
	}
	if !Passing(io.ErrUnexpectedEOF) {
		t.Error("no answer at all")
	}
}
