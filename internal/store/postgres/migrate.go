package postgres

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/TheYoctoJester/mender-control/migrations"
)

// MigrateUp applies all pending migrations against the database at databaseURL.
// It is intended to be called once at API server startup. Workers do not call
// this — only the API server runs migrations, per
// docs/planning/06-database-schema.md §2.
func MigrateUp(databaseURL string) error {
	return migrateUp(databaseURL, migrations.FS)
}

// MigrateUpFS applies migrations from a caller-supplied filesystem. Used by
// tests with a temporary or alternative migration source.
func MigrateUpFS(databaseURL string, src fs.FS) error {
	return migrateUp(databaseURL, src)
}

func migrateUp(databaseURL string, src fs.FS) error {
	srcDriver, err := iofs.New(src, ".")
	if err != nil {
		return fmt.Errorf("opening embedded migrations: %w", err)
	}
	m, err := migrate.NewWithSourceInstance("iofs", srcDriver, "pgx5://"+trimScheme(databaseURL))
	if err != nil {
		return fmt.Errorf("constructing migrator: %w", err)
	}
	defer func() {
		_, _ = m.Close()
	}()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("applying migrations: %w", err)
	}
	return nil
}

// trimScheme rewrites the input URL's scheme to the form golang-migrate
// expects ("pgx5://"). Accepts "postgres://", "postgresql://", or "pgx5://".
func trimScheme(url string) string {
	for _, prefix := range []string{"postgres://", "postgresql://", "pgx5://"} {
		if len(url) >= len(prefix) && url[:len(prefix)] == prefix {
			return url[len(prefix):]
		}
	}
	return url
}
