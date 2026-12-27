package xdb

import (
	"context"
	"fmt"
	"sort"
)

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
