//go:build realdb

package xdb_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mobentum/xdb"
)

// These tests run only when XDB_TEST_DRIVER=mysql (see requireMySQL).
// Spin up the MySQL service with: docker compose -f tests/docker-compose.yml up -d
// then: XDB_TEST_DRIVER=mysql make test-realdb

// ── ON DUPLICATE KEY ─────────────────────────────────────────

func TestMySQL_OnDuplicateKey_Upsert(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name", "email").
		Values("u1", "Alice", "alice@example.com").
		Exec(ctx)
	require.NoError(t, err)

	_, err = db.Insert("users").Columns("id", "name", "email").
		Values("u1", "Alice Updated", "alice@example.com").
		OnConflict("UPDATE name = VALUES(name)").
		Exec(ctx)
	require.NoError(t, err)

	var name string
	err = db.Select("name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice Updated", name)
}

func TestMySQL_DuplicateKey_ErrDuplicateKey(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.NoError(t, err)

	_, err = db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.Error(t, err)
	assert.ErrorIs(t, err, xdb.ErrDuplicateKey)
}

// ── Case-insensitive search ──────────────────────────────────

func TestMySQL_DialectILike(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	db.Insert("users").Columns("id", "name").Values("u2", "Bob").Exec(ctx)

	count, err := db.Select("1").From("users").
		Where(db.ILike("name", "%ALI%")).
		Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestMySQL_CondILike_Rendered(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)

	// Cond.ILike is rewritten to LOWER(col) LIKE LOWER(?) by the mysql render step.
	count, err := db.Select("1").From("users").
		Where(xdb.Cond.ILike("name", "%ALI%")).
		Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

// ── Window functions (COUNT(*) OVER()) ───────────────────────

func TestMySQL_PaginateWithCount(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()

	for i := range 5 {
		id := string([]rune{'p', rune('0') + rune(i)})
		db.Insert("users").Columns("id", "name").Values(id, "User "+id).Exec(ctx)
	}

	result, err := xdb.PaginateWithCount[struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}](ctx,
		db.Select("id", "name").From("users").OrderBy("id", xdb.ASC),
		xdb.Page{Number: 1, Size: 3},
	)
	require.NoError(t, err)
	assert.Len(t, result.Items, 3)
	assert.Equal(t, 5, result.Total)
	assert.Equal(t, 2, result.TotalPages)
}

// ── CTE ──────────────────────────────────────────────────────

func TestMySQL_CTE(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	db.Insert("users").Columns("id", "name").Values("u2", "Bob").Exec(ctx)

	var users []struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err := db.CTE().
		WithCTE("recent", "SELECT id, name FROM users WHERE id = ?", "u1").
		Select("id", "name").
		From("recent").
		All(ctx, &users)
	require.NoError(t, err)
	assert.Len(t, users, 1)
	assert.Equal(t, "Alice", users[0].Name)
}

// ── Migrations ───────────────────────────────────────────────

func TestMySQL_MigrateUpAndDown(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "000001_create_mig.up.sql"), []byte("CREATE TABLE migration_test (id VARCHAR(255) PRIMARY KEY);"), 0644)
	os.WriteFile(filepath.Join(dir, "000001_create_mig.down.sql"), []byte("DROP TABLE IF EXISTS migration_test;"), 0644)

	err := db.MigrateUp(os.DirFS(dir), ".")
	require.NoError(t, err)

	var n int
	err = db.RawOne(ctx, &n, "SELECT COUNT(*) FROM migration_test")
	require.NoError(t, err)
	assert.Equal(t, 0, n)

	err = db.MigrateDown(os.DirFS(dir), ".")
	require.NoError(t, err)

	err = db.RawOne(ctx, &n, "SELECT COUNT(*) FROM migration_test")
	assert.Error(t, err)
}

func TestMySQL_DeleteReturningUnsupported(t *testing.T) {
	requireMySQL(t)
	db := testDB(t)
	ctx := context.Background()
	_, err := db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.NoError(t, err)

	var id string
	err = db.Delete("users").Where(xdb.Cond.Eq("id", "u1")).Returning("id").One(ctx, &id)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not support RETURNING")
}
