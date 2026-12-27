package xdb

import (
	"context"
	"fmt"
	"io/fs"
	"net/url"
	"path/filepath"
	"sort"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// MigrateOptions customizes a migration run.
type MigrateOptions struct {
	// Table overrides the migrations bookkeeping table name (the driver
	// default is schema_migrations). This lets each bounded context track its
	// migrations independently. Passed to the driver via the
	// x-migrations-table DSN parameter.
	Table string
}

// MigrateUp runs all pending up migrations from the given embedded filesystem.
//
// The caller must blank-import the appropriate golang-migrate database driver
// matching the DB's dialect:
//
//	import _ "github.com/golang-migrate/migrate/v4/database/postgres"
//	import _ "github.com/golang-migrate/migrate/v4/database/sqlite3"
//	import _ "github.com/golang-migrate/migrate/v4/database/mysql"
//
// Migration files follow golang-migrate's naming convention:
//
//	000001_create_users.up.sql
//	000001_create_users.down.sql
//
// Returns nil when already up-to-date (migrate.ErrNoChange is suppressed).
// Returns an error if DSN is not available (Wrap'd DB).
func (d *DB) MigrateUp(fsys fs.FS, path string) error {
	return d.MigrateUpOpts(fsys, path, MigrateOptions{})
}

// MigrateUpOpts is MigrateUp with a MigrateOptions.
func (d *DB) MigrateUpOpts(fsys fs.FS, path string, opts MigrateOptions) error {
	return d.migrate(fsys, path, opts, func(m *migrate.Migrate) error {
		if err := m.Up(); err != nil && err != migrate.ErrNoChange {
			return err
		}
		return nil
	})
}

// MigrateDown rolls back all down migrations.
func (d *DB) MigrateDown(fsys fs.FS, path string) error {
	return d.MigrateDownOpts(fsys, path, MigrateOptions{})
}

// MigrateDownOpts is MigrateDown with a MigrateOptions.
func (d *DB) MigrateDownOpts(fsys fs.FS, path string, opts MigrateOptions) error {
	return d.migrate(fsys, path, opts, func(m *migrate.Migrate) error {
		if err := m.Down(); err != nil && err != migrate.ErrNoChange {
			return err
		}
		return nil
	})
}

// MigrateTo migrates to a specific version (version 0 = initial state).
func (d *DB) MigrateTo(fsys fs.FS, path string, version uint) error {
	return d.MigrateToOpts(fsys, path, version, MigrateOptions{})
}

// MigrateToOpts is MigrateTo with a MigrateOptions.
func (d *DB) MigrateToOpts(fsys fs.FS, path string, version uint, opts MigrateOptions) error {
	return d.migrate(fsys, path, opts, func(m *migrate.Migrate) error {
		if err := m.Migrate(version); err != nil && err != migrate.ErrNoChange {
			return err
		}
		return nil
	})
}

// MigrateStep applies n migrations (positive = up, negative = down).
func (d *DB) MigrateStep(fsys fs.FS, path string, n int) error {
	return d.MigrateStepOpts(fsys, path, n, MigrateOptions{})
}

// MigrateStepOpts is MigrateStep with a MigrateOptions.
func (d *DB) MigrateStepOpts(fsys fs.FS, path string, n int, opts MigrateOptions) error {
	return d.migrate(fsys, path, opts, func(m *migrate.Migrate) error {
		if err := m.Steps(n); err != nil && err != migrate.ErrNoChange {
			return err
		}
		return nil
	})
}

func (d *DB) migrate(fsys fs.FS, path string, opts MigrateOptions, fn func(*migrate.Migrate) error) error {
	if d.dsn == "" {
		return fmt.Errorf("xdb.Migrate: DSN not available (DB was created via Wrap, not New)")
	}

	src, err := iofs.New(fsys, path)
	if err != nil {
		return fmt.Errorf("xdb.Migrate: source: %w", err)
	}

	m, err := migrate.NewWithSourceInstance("iofs", src, d.migrationURL(opts))
	if err != nil {
		return fmt.Errorf("xdb.Migrate: %w", err)
	}
	defer m.Close()

	if err := fn(m); err != nil {
		return fmt.Errorf("xdb.Migrate: %w", err)
	}
	return nil
}

func (d *DB) migrationURL(opts MigrateOptions) string {
	var raw string
	switch d.dialect.DriverName() {
	case "sqlite3":
		abs, _ := filepath.Abs(d.dsn)
		if abs == "" {
			abs = d.dsn
		}
		raw = "sqlite3:///" + abs
	case "mysql":
		// go-sql-driver DSNs have no scheme; golang-migrate needs mysql://
		// to resolve the driver.
		raw = "mysql://" + d.dsn
	default:
		raw = d.dsn
	}

	if opts.Table == "" {
		return raw
	}

	// Append/replace the x-migrations-table query param on the raw URL.
	if strings.Contains(raw, "?") {
		return raw + "&x-migrations-table=" + url.QueryEscape(opts.Table)
	}
	return raw + "?x-migrations-table=" + url.QueryEscape(opts.Table)
}

// Migration is a Go-defined schema or data migration run by Migrator.
// Name determines ordering; use timestamp-prefixed names so lexical order
// matches creation order. Run is required; Down is optional and used by
// Migrator.Rollback.
type Migration struct {
	Name string
	Run  func(ctx context.Context, db *DB) error
	Down func(ctx context.Context, db *DB) error
}

// Migrator applies Go-defined migrations and records them in a bookkeeping
// table. It is separate from the golang-migrate SQL-file helpers.
type Migrator struct {
	DB         *DB
	Migrations []Migration
	Table      string
}

func (m Migrator) table() (string, error) {
	table := m.Table
	if table == "" {
		table = "xdb_migrations"
	}
	if !validIdentifier(table) {
		return "", fmt.Errorf("xdb.Migrator: invalid table name %q", table)
	}
	return table, nil
}

func validIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		return false
	}
	return true
}

func (m Migrator) ensureTable(ctx context.Context, table string) error {
	var ddl string
	switch m.DB.dialect.DriverName() {
	case "mysql":
		ddl = "CREATE TABLE IF NOT EXISTS " + table + " (name VARCHAR(255) PRIMARY KEY, batch INT NOT NULL, applied_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP) ENGINE=InnoDB"
	case "sqlite3":
		ddl = "CREATE TABLE IF NOT EXISTS " + table + " (name TEXT PRIMARY KEY, batch INTEGER NOT NULL, applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP)"
	default:
		ddl = "CREATE TABLE IF NOT EXISTS " + table + " (name TEXT PRIMARY KEY, batch INTEGER NOT NULL, applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP)"
	}
	_, err := m.DB.RawExec(ctx, ddl)
	return err
}

func (m Migrator) names(ctx context.Context, table string) (map[string]bool, error) {
	var names []string
	if err := m.DB.Select("name").From(table).OrderBy("name", ASC).All(ctx, &names); err != nil {
		return nil, err
	}
	applied := make(map[string]bool, len(names))
	for _, name := range names {
		applied[name] = true
	}
	return applied, nil
}

// Migrate runs every pending migration in ascending Name order, returning the
// number applied. All migrations applied in one call share a batch number.
// Each Run receives the DB directly; wrap work in db.Tx inside Run if a
// migration should be transactional.
func (m Migrator) Migrate(ctx context.Context) (int, error) {
	if m.DB == nil {
		return 0, fmt.Errorf("xdb.Migrator: DB is required")
	}
	table, err := m.table()
	if err != nil {
		return 0, err
	}
	seen := make(map[string]bool, len(m.Migrations))
	migrations := make([]Migration, len(m.Migrations))
	copy(migrations, m.Migrations)
	for _, mig := range migrations {
		if mig.Name == "" {
			return 0, fmt.Errorf("xdb.Migrator: migration name is required")
		}
		if seen[mig.Name] {
			return 0, fmt.Errorf("xdb.Migrator: duplicate migration %q", mig.Name)
		}
		seen[mig.Name] = true
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Name < migrations[j].Name })

	if err := m.ensureTable(ctx, table); err != nil {
		return 0, err
	}
	applied, err := m.names(ctx, table)
	if err != nil {
		return 0, err
	}
	batch, err := Value[int](ctx, m.DB.Select().From(table), "COALESCE(MAX(batch), 0)")
	if err != nil {
		return 0, err
	}
	batch++

	appliedCount := 0
	for _, mig := range migrations {
		if applied[mig.Name] {
			continue
		}
		if mig.Run == nil {
			return appliedCount, fmt.Errorf("xdb.Migrator: migration %q has nil Run", mig.Name)
		}
		if err := mig.Run(ctx, m.DB); err != nil {
			return appliedCount, fmt.Errorf("xdb.Migrator: %s: %w", mig.Name, err)
		}
		if _, err := m.DB.Insert(table).Columns("name", "batch").Values(mig.Name, batch).Exec(ctx); err != nil {
			return appliedCount, fmt.Errorf("xdb.Migrator: record %s: %w", mig.Name, err)
		}
		appliedCount++
	}
	return appliedCount, nil
}

// Fresh drops every table and view, then runs all migrations from scratch.
func (m Migrator) Fresh(ctx context.Context) (int, error) {
	if m.DB == nil {
		return 0, fmt.Errorf("xdb.Migrator: DB is required")
	}
	if err := m.DB.Schema().DropAllTables(ctx); err != nil {
		return 0, err
	}
	return m.Migrate(ctx)
}

// Rollback runs Down for the migrations in the latest batch in descending Name
// order, removing each migration's record after its Down succeeds. Migrations
// with nil Down are recorded as rolled back without calling a callback. It
// returns the number of migrations rolled back.
func (m Migrator) Rollback(ctx context.Context) (int, error) {
	if m.DB == nil {
		return 0, fmt.Errorf("xdb.Migrator: DB is required")
	}
	table, err := m.table()
	if err != nil {
		return 0, err
	}
	if err := m.ensureTable(ctx, table); err != nil {
		return 0, err
	}
	batch, err := Value[int](ctx, m.DB.Select().From(table), "COALESCE(MAX(batch), 0)")
	if err != nil {
		return 0, err
	}
	if batch == 0 {
		return 0, nil
	}
	var names []string
	if err := m.DB.Select("name").From(table).
		Where(Cond.Eq("batch", batch)).
		OrderBy("name", DESC).
		All(ctx, &names); err != nil {
		return 0, err
	}
	byName := make(map[string]Migration, len(m.Migrations))
	for _, mig := range m.Migrations {
		byName[mig.Name] = mig
	}
	rolledBack := 0
	for _, name := range names {
		mig, ok := byName[name]
		if !ok {
			return rolledBack, fmt.Errorf("xdb.Migrator: migration %q is recorded but not defined", name)
		}
		if mig.Down != nil {
			if err := mig.Down(ctx, m.DB); err != nil {
				return rolledBack, fmt.Errorf("xdb.Migrator: down %s: %w", name, err)
			}
		}
		if _, err := m.DB.Delete(table).Where(Cond.Eq("name", name)).Exec(ctx); err != nil {
			return rolledBack, fmt.Errorf("xdb.Migrator: unrecord %s: %w", name, err)
		}
		rolledBack++
	}
	return rolledBack, nil
}

// Applied returns the names of applied migrations in ascending order.
func (m Migrator) Applied(ctx context.Context) ([]string, error) {
	if m.DB == nil {
		return nil, fmt.Errorf("xdb.Migrator: DB is required")
	}
	table, err := m.table()
	if err != nil {
		return nil, err
	}
	if err := m.ensureTable(ctx, table); err != nil {
		return nil, err
	}
	var names []string
	if err := m.DB.Select("name").From(table).OrderBy("name", ASC).All(ctx, &names); err != nil {
		return nil, err
	}
	return names, nil
}
