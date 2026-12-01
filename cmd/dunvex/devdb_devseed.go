//go:build devseed

package main

// The dev demo (go run -tags devseed ./cmd/dunvex) needs no PostgreSQL of its
// own: without DUNVEX_DB it runs an embedded PostgreSQL 17 whose data stays in
// <home>/pgdata between runs (binaries cached in ~/.embedded-postgres-go). It
// keeps running after the demo stops and is used again by the next run.

import (
	"database/sql"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"time"

	embeddedpostgres "github.com/fergusstrange/embedded-postgres"
)

const devPort = 54329

func init() {
	devDatabase = func(home string) (string, error) {
		dsn := func(db string) string {
			return fmt.Sprintf("postgres://postgres:postgres@127.0.0.1:%d/%s?sslmode=disable", devPort, db)
		}
		if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", devPort), time.Second); err == nil {
			c.Close() // still running from an earlier run
		} else {
			fmt.Fprintln(os.Stderr, "dev: starting an embedded PostgreSQL 17 in", filepath.Join(home, "pgdata"))
			pg := embeddedpostgres.NewDatabase(embeddedpostgres.DefaultConfig().Version(embeddedpostgres.V17).Port(devPort).
				DataPath(filepath.Join(home, "pgdata")).RuntimePath(filepath.Join(home, "pgrun")).BinariesPath(filepath.Join(home, "pgbin")).
				Username("postgres").Password("postgres").Encoding("UTF8").Logger(io.Discard).StartTimeout(2 * time.Minute))
			if err := pg.Start(); err != nil {
				return "", err
			}
		}
		admin, err := sql.Open("pgx", dsn("postgres"))
		if err != nil {
			return "", err
		}
		defer admin.Close()
		var ok bool
		admin.QueryRow(`SELECT EXISTS(SELECT FROM pg_database WHERE datname = 'dunvex')`).Scan(&ok)
		if !ok {
			if _, err := admin.Exec(`CREATE DATABASE dunvex TEMPLATE template0 ENCODING 'UTF8'`); err != nil {
				return "", err
			}
		}
		return dsn("dunvex"), nil
	}
}
