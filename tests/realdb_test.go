//go:build realdb

package xdb_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mobentum/xdb"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/golang-migrate/migrate/v4/database/mysql"
	_ "github.com/golang-migrate/migrate/v4/database/sqlite3"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
)

func testDB(tb testing.TB) *xdb.DB {
	tb.Helper()

	driver := os.Getenv("XDB_TEST_DRIVER")
	if driver == "" {
		driver = "sqlite3"
	}

	dsn := os.Getenv("XDB_TEST_DSN")
	if dsn == "" {
		switch driver {
		case "postgres":
			dsn = pgDefaultDSN()
		case "mysql", "mariadb":
			dsn = mysqlDefaultDSN()
		default:
			dsn = ":memory:"
		}
	}

	db, err := xdb.New(xdb.DBConfig{
		Driver:     driver,
		DSN:        dsn,
		LogQueries: false,
	})
	require.NoError(tb, err)
	tb.Cleanup(func() { db.Close() })

	resetTestSchema(tb, db)
	return db
}

func pgDefaultDSN() string {
	host := lookupEnv("PGHOST", "localhost")
	port := lookupEnv("PGPORT", "5432")
	user := lookupEnv("PGUSER", "xdb")
	password := lookupEnv("PGPASSWORD", "xdb")
	dbname := lookupEnv("PGDATABASE", "xdb_test")
	return "postgres://" + user + ":" + password + "@" + host + ":" + port + "/" + dbname + "?sslmode=disable"
}

// mysqlDefaultDSN builds a MySQL DSN matching the docker-compose service.
// multiStatements=true is required by the golang-migrate MySQL driver.
func mysqlDefaultDSN() string {
	host := lookupEnv("MYSQL_HOST", "127.0.0.1")
	port := lookupEnv("MYSQL_PORT", "3306")
	user := lookupEnv("MYSQL_USER", "xdb")
	password := lookupEnv("MYSQL_PASSWORD", "xdb")
	dbname := lookupEnv("MYSQL_DATABASE", "xdb_test")
	return user + ":" + password + "@tcp(" + host + ":" + port + ")/" + dbname + "?parseTime=true&multiStatements=true"
}

// requireMySQL skips the test unless running against a MySQL driver.
func requireMySQL(tb testing.TB) {
	tb.Helper()
	driver := os.Getenv("XDB_TEST_DRIVER")
	if driver != "mysql" && driver != "mariadb" {
		tb.Skip("requires XDB_TEST_DRIVER=mysql or mariadb")
	}
}

func lookupEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func resetTestSchema(tb testing.TB, db *xdb.DB) {
	tb.Helper()
	ctx := context.Background()

	db.RawExec(ctx, `DROP TABLE IF EXISTS users`)
	_, err := db.RawExec(ctx, usersTableSQL(db.Dialect().DriverName()))
	require.NoError(tb, err)
}

// usersTableSQL returns a CREATE TABLE statement for the users test table
// that is valid for the given driver. MySQL cannot use TEXT as a primary key,
// so it uses VARCHAR with the InnoDB engine.
func usersTableSQL(driver string) string {
	switch driver {
	case "mysql", "mariadb":
		return `CREATE TABLE users (
			id    VARCHAR(255) PRIMARY KEY,
			name  VARCHAR(255) NOT NULL,
			email VARCHAR(255),
			score INT NOT NULL DEFAULT 0
		) ENGINE=InnoDB`
	default:
		return `CREATE TABLE users (
			id    TEXT PRIMARY KEY,
			name  TEXT NOT NULL,
			email TEXT,
			score INTEGER NOT NULL DEFAULT 0
		)`
	}
}

// ── CRUD ────────────────────────────────────────────────

func TestRealDB_InsertAndSelectOne(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	n, err := db.Insert("users").Columns("id", "name", "email").
		Values("u1", "Alice", "alice@example.com").
		Exec(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	var user struct {
		ID    string `db:"id"`
		Name  string `db:"name"`
		Email string `db:"email"`
	}
	err = db.Select("id", "name", "email").From("users").
		Where(xdb.Cond.Eq("id", "u1")).
		One(ctx, &user)
	require.NoError(t, err)
	assert.Equal(t, "Alice", user.Name)
	assert.Equal(t, "alice@example.com", user.Email)
}

func TestRealDB_SelectOne_NotFound(t *testing.T) {
	db := testDB(t)

	var u struct {
		ID string `db:"id"`
	}
	err := db.Select("id").From("users").
		Where(xdb.Cond.Eq("id", "missing")).
		One(context.Background(), &u)
	assert.ErrorIs(t, err, xdb.ErrNotFound)
}

func TestRealDB_SelectAll(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	db.Insert("users").Columns("id", "name").Values("u2", "Bob").Exec(ctx)

	var users []struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err := db.Select("id", "name").From("users").OrderBy("name", xdb.ASC).All(ctx, &users)
	require.NoError(t, err)
	assert.Len(t, users, 2)
	assert.Equal(t, "Alice", users[0].Name)
	assert.Equal(t, "Bob", users[1].Name)
}

func TestRealDB_Update(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)

	n, err := db.Update("users").Set("name", "Alice Updated").
		Where(xdb.Cond.Eq("id", "u1")).
		Exec(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	var name string
	err = db.Select("name").From("users").
		Where(xdb.Cond.Eq("id", "u1")).
		One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice Updated", name)
}

func TestRealDB_Update_ExecMustAffect(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	err := db.Update("users").Set("name", "x").
		Where(xdb.Cond.Eq("id", "nonexistent")).
		ExecMustAffect(ctx)
	assert.ErrorIs(t, err, xdb.ErrNoRows)
}

func TestRealDB_Delete(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)

	n, err := db.Delete("users").Where(xdb.Cond.Eq("id", "u1")).Exec(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	err = db.Select("id").From("users").Where(xdb.Cond.Eq("id", "u1")).
		One(ctx, &struct {
			ID string `db:"id"`
		}{})
	assert.ErrorIs(t, err, xdb.ErrNotFound)
}

// ── Query features ──────────────────────────────────────

func TestRealDB_Exists(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)

	exists, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "u1")).Exists(ctx)
	require.NoError(t, err)
	assert.True(t, exists)

	exists, err = db.Select("1").From("users").Where(xdb.Cond.Eq("id", "missing")).Exists(ctx)
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestRealDB_Count(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	db.Insert("users").Columns("id", "name").Values("u2", "Bob").Exec(ctx)

	count, err := db.Select("*").From("users").Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count)
}

// ── Transactions ─────────────────────────────────────────

func TestRealDB_Transaction_Commit(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	err := db.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("users").Columns("id", "name").Values("t1", "TxUser").Exec(ctx)
		require.NoError(t, err)
		return nil
	})
	require.NoError(t, err)

	var name string
	err = db.Select("name").From("users").
		Where(xdb.Cond.Eq("id", "t1")).
		One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "TxUser", name)
}

func TestRealDB_Transaction_Rollback(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	err := db.Tx(ctx, func(tx *xdb.TxDB) error {
		tx.Insert("users").Columns("id", "name").Values("rb1", "RollbackUser").Exec(ctx)
		return assert.AnError
	})
	assert.Error(t, err)

	count, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "rb1")).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, count)
}

// ── Pagination ───────────────────────────────────────────

func TestRealDB_Paginate(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	for i := range 5 {
		id := rune('0') + rune(i)
		db.Insert("users").Columns("id", "name").Values(string([]rune{'p', id}), "User "+string([]rune{'p', id})).Exec(ctx)
	}

	result, err := xdb.Paginate[struct {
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

// ── Streaming ────────────────────────────────────────────

func TestRealDB_Each(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	db.Insert("users").Columns("id", "name").Values("u2", "Bob").Exec(ctx)

	var names []string
	err := db.Select("id", "name").From("users").OrderBy("id", xdb.ASC).
		Each(ctx, func(r *sqlx.Rows) error {
			var u struct {
				ID   string `db:"id"`
				Name string `db:"name"`
			}
			if err := r.StructScan(&u); err != nil {
				return err
			}
			names = append(names, u.Name)
			return nil
		})
	require.NoError(t, err)
	assert.Equal(t, []string{"Alice", "Bob"}, names)
}

// ── Raw SQL helpers ──────────────────────────────────────

func TestRealDB_RawOperations(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name").Values("r1", "Raw").Exec(ctx)

	var n int
	err := db.RawOne(ctx, &n, "SELECT COUNT(*) FROM users")
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	var all []struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err = db.RawAll(ctx, &all, "SELECT id, name FROM users ORDER BY id")
	require.NoError(t, err)
	assert.Len(t, all, 1)

	affected, err := db.RawExec(ctx, "UPDATE users SET name = 'RawUpdated' WHERE id = 'r1'")
	require.NoError(t, err)
	assert.Equal(t, int64(1), affected)
}

// ── WHERE conditions ─────────────────────────────────────

// ── Migrations ──────────────────────────────────────────

func newSQLiteFileDB(tb testing.TB) (*xdb.DB, string) {
	tb.Helper()
	f := filepath.Join(tb.TempDir(), "xdb_test.db")
	db, err := xdb.New(xdb.DBConfig{
		Driver: "sqlite3",
		DSN:    f,
	})
	require.NoError(tb, err)
	tb.Cleanup(func() { db.Close() })
	return db, f
}

func TestRealDB_MigrateUpAndDown(t *testing.T) {
	db, _ := newSQLiteFileDB(t)
	ctx := context.Background()

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "000001_create_test.up.sql"), []byte("CREATE TABLE migration_test (id TEXT PRIMARY KEY);"), 0644)
	os.WriteFile(filepath.Join(dir, "000001_create_test.down.sql"), []byte("DROP TABLE IF EXISTS migration_test;"), 0644)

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

func TestRealDB_MigrateUp_Idempotent(t *testing.T) {
	db, _ := newSQLiteFileDB(t)

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "000001_create.up.sql"), []byte("CREATE TABLE mig2 (id TEXT PRIMARY KEY);"), 0644)
	os.WriteFile(filepath.Join(dir, "000001_create.down.sql"), []byte("DROP TABLE IF EXISTS mig2;"), 0644)

	err := db.MigrateUp(os.DirFS(dir), ".")
	require.NoError(t, err)

	err = db.MigrateUp(os.DirFS(dir), ".")
	require.NoError(t, err)
}

func TestRealDB_Migrate_NoDSN(t *testing.T) {
	db := xdb.Wrap(nil)
	err := db.MigrateUp(nil, "")
	assert.ErrorContains(t, err, "DSN not available")
}

func TestRealDB_WhereConditions(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	db.Insert("users").Columns("id", "name", "email").Values("w1", "Alice", "alice@x.com").Exec(ctx)
	db.Insert("users").Columns("id", "name", "email").Values("w2", "Bob", "bob@x.com").Exec(ctx)
	db.Insert("users").Columns("id", "name", "email").Values("w3", "Charlie", nil).Exec(ctx)

	t.Run("IsNull", func(t *testing.T) {
		count, err := db.Select("1").From("users").
			Where(xdb.Cond.IsNull("email")).
			Count(ctx)
		require.NoError(t, err)
		assert.Equal(t, 1, count)
	})

	t.Run("And", func(t *testing.T) {
		var name string
		err := db.Select("name").From("users").
			Where(xdb.Cond.And(
				xdb.Cond.Eq("email", "bob@x.com"),
				xdb.Cond.Eq("name", "Bob"),
			)).
			One(ctx, &name)
		require.NoError(t, err)
		assert.Equal(t, "Bob", name)
	})
}

// ── New query-builder helpers ───────────────────────────

func resetItemsTable(tb testing.TB, db *xdb.DB) {
	tb.Helper()
	ctx := context.Background()
	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS items`)
	var ddl string
	switch db.Dialect().DriverName() {
	case "mysql":
		ddl = `CREATE TABLE items (id BIGINT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(255))`
	case "postgres":
		ddl = `CREATE TABLE items (id BIGSERIAL PRIMARY KEY, name TEXT)`
	default:
		ddl = `CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT)`
	}
	_, err := db.RawExec(ctx, ddl)
	require.NoError(tb, err)
}

func TestRealDB_InsertGetID(t *testing.T) {
	db := testDB(t)
	resetItemsTable(t, db)
	ctx := context.Background()

	id, err := db.Insert("items").Columns("name").Values("widget").InsertGetID(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), id)

	id, err = db.Insert("items").Columns("name").Values("gadget").InsertGetID(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(2), id)
}

func TestRealDB_OnConflictDoUpdate(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.NoError(t, err)

	_, err = db.Insert("users").Columns("id", "name").Values("u1", "Alice Updated").
		OnConflictDoUpdate([]string{"id"}, "name").
		Exec(ctx)
	require.NoError(t, err)

	var name string
	err = db.Select("name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice Updated", name)
}

func TestRealDB_OnConflictDoNothing(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.NoError(t, err)

	_, err = db.Insert("users").Columns("id", "name").Values("u1", "Ignored").
		OnConflictDoNothing("id").
		Exec(ctx)
	require.NoError(t, err)

	count, err := db.Select("1").From("users").Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	var name string
	err = db.Select("name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)
}

func TestRealDB_UpdateOrInsert(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	attrs := map[string]any{"email": "u1@x.com"}

	err := db.UpdateOrInsert(ctx, "users", attrs, map[string]any{"id": "u1", "name": "Alice"})
	require.NoError(t, err)

	var name string
	err = db.Select("name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	err = db.UpdateOrInsert(ctx, "users", attrs, map[string]any{"name": "Alice Updated"})
	require.NoError(t, err)

	err = db.Select("name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice Updated", name)
}

func TestRealDB_IncrementDecrement(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.NoError(t, err)

	_, err = db.Update("users").Increment("score", 5).Where(xdb.Cond.Eq("id", "u1")).Exec(ctx)
	require.NoError(t, err)
	_, err = db.Update("users").Decrement("score", 2).Where(xdb.Cond.Eq("id", "u1")).Exec(ctx)
	require.NoError(t, err)

	score, err := xdb.Value[int](ctx, db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")), "score")
	require.NoError(t, err)
	assert.Equal(t, 3, score)
}

func TestRealDB_ValuePluckAggregates(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name", "email", "score").Values("u1", "Alice", "a@x.com", 10).Exec(ctx)
	require.NoError(t, err)
	_, err = db.Insert("users").Columns("id", "name", "email", "score").Values("u2", "Bob", "a@x.com", 20).Exec(ctx)
	require.NoError(t, err)
	_, err = db.Insert("users").Columns("id", "name", "email", "score").Values("u3", "Cara", "b@x.com", 30).Exec(ctx)
	require.NoError(t, err)

	name, err := xdb.Value[string](ctx, db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")), "name")
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	names, err := xdb.Pluck[string](ctx, db.Select().From("users").OrderBy("id", xdb.ASC), "name")
	require.NoError(t, err)
	assert.Equal(t, []string{"Alice", "Bob", "Cara"}, names)

	total, err := xdb.Sum[int](ctx, db.Select().From("users"), "score")
	require.NoError(t, err)
	assert.Equal(t, 60, total)

	avg, err := xdb.Avg[float64](ctx, db.Select().From("users"), "score")
	require.NoError(t, err)
	assert.InDelta(t, 20.0, avg, 0.001)

	low, err := xdb.Min[int](ctx, db.Select().From("users"), "score")
	require.NoError(t, err)
	assert.Equal(t, 10, low)

	high, err := xdb.Max[int](ctx, db.Select().From("users"), "score")
	require.NoError(t, err)
	assert.Equal(t, 30, high)

	unique, err := db.Select().From("users").CountDistinct(ctx, "email")
	require.NoError(t, err)
	assert.Equal(t, 2, unique)
}

func TestRealDB_ChunkAndLazy(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	for _, id := range []string{"u1", "u2", "u3", "u4", "u5"} {
		_, err := db.Insert("users").Columns("id", "name").Values(id, "User "+id).Exec(ctx)
		require.NoError(t, err)
	}

	type user struct {
		ID string `db:"id"`
	}
	base := func() xdb.SelectBuilder {
		return db.Select("id").From("users").OrderBy("id", xdb.ASC)
	}

	var chunked []string
	for rows, err := range xdb.Chunk[user](ctx, base(), 2) {
		require.NoError(t, err)
		for _, u := range rows {
			chunked = append(chunked, u.ID)
		}
	}
	assert.Equal(t, []string{"u1", "u2", "u3", "u4", "u5"}, chunked)

	var lazy []string
	for u, err := range xdb.Lazy[user](ctx, base(), 2) {
		require.NoError(t, err)
		lazy = append(lazy, u.ID)
	}
	assert.Equal(t, []string{"u1", "u2", "u3", "u4", "u5"}, lazy)
}

func TestRealDB_TypedJoinsAndSubqueries(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.NoError(t, err)
	_, err = db.Insert("users").Columns("id", "name").Values("u2", "Bob").Exec(ctx)
	require.NoError(t, err)

	var name string
	err = db.Select("u1.name").From("users u1").
		JoinOn("users u2", "u1.id", "=", "u2.id").
		Where(xdb.Cond.Eq("u1.id", "u1")).
		One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	sub := db.Select("id").From("users").Where(xdb.Cond.Eq("id", "u1"))
	err = db.Select("u.name").From("users u").
		JoinSub(sub, "s", "s.id", "=", "u.id").
		One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	var names []string
	err = db.Select("name").From("users").
		Where(xdb.Cond.InSubquery("id", sub)).
		OrderBy("id", xdb.ASC).
		All(ctx, &names)
	require.NoError(t, err)
	assert.Equal(t, []string{"Alice"}, names)

	exists, err := db.Select("1").From("users").Where(xdb.Cond.Exists(sub)).Exists(ctx)
	require.NoError(t, err)
	assert.True(t, exists)
}

func TestRealDB_NegatedPredicates(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	_, err := db.Insert("users").Columns("id", "name", "email", "score").Values("u1", "Alice", "a@x.com", 10).Exec(ctx)
	require.NoError(t, err)
	_, err = db.Insert("users").Columns("id", "name", "email", "score").Values("u2", "Bob", "b@x.com", 20).Exec(ctx)
	require.NoError(t, err)
	_, err = db.Insert("users").Columns("id", "name", "email", "score").Values("u3", "Cara", "c@x.com", 30).Exec(ctx)
	require.NoError(t, err)

	count, err := db.Select("1").From("users").Where(xdb.Cond.NotIn("id", "u1", "u2")).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	count, err = db.Select("1").From("users").Where(xdb.Cond.NotLike("name", "%B%")).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	count, err = db.Select("1").From("users").Where(xdb.Cond.NotBetween("score", 15, 25)).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	count, err = db.Select("1").From("users").Where(xdb.Cond.Column("score", ">=", "score")).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, count)
}

func TestRealDB_ChunkByIDAndLazyByID(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	for _, id := range []string{"u1", "u2", "u3", "u4", "u5"} {
		_, err := db.Insert("users").Columns("id", "name").Values(id, "User "+id).Exec(ctx)
		require.NoError(t, err)
	}

	type user struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	var ids []string
	for rows, err := range xdb.ChunkByID[user](ctx,
		db.Select("id", "name").From("users").OrderBy("id", xdb.DESC), 2, "id") {
		require.NoError(t, err)
		for _, u := range rows {
			ids = append(ids, u.ID)
		}
	}
	assert.Equal(t, []string{"u1", "u2", "u3", "u4", "u5"}, ids)

	var scalarIDs []string
	for rows, err := range xdb.ChunkByID[string](ctx, db.Select("id").From("users"), 2, "id") {
		require.NoError(t, err)
		scalarIDs = append(scalarIDs, rows...)
	}
	assert.Equal(t, []string{"u1", "u2", "u3", "u4", "u5"}, scalarIDs)

	var lazy []string
	for u, err := range xdb.LazyByID[user](ctx, db.Select("id", "name").From("users"), 2, "id") {
		require.NoError(t, err)
		lazy = append(lazy, u.ID)
	}
	assert.Equal(t, []string{"u1", "u2", "u3", "u4", "u5"}, lazy)
}

func TestRealDB_NestedTransaction(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	err := db.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("users").Columns("id", "name").Values("n1", "Outer").Exec(ctx)
		if err != nil {
			return err
		}
		return tx.Tx(ctx, func(inner *xdb.TxDB) error {
			_, err := inner.Insert("users").Columns("id", "name").Values("n2", "Inner").Exec(ctx)
			return err
		})
	})
	require.NoError(t, err)

	for _, id := range []string{"n1", "n2"} {
		exists, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", id)).Exists(ctx)
		require.NoError(t, err)
		assert.True(t, exists, id)
	}

	err = db.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("users").Columns("id", "name").Values("n3", "Outer Kept").Exec(ctx)
		if err != nil {
			return err
		}
		innerErr := tx.Tx(ctx, func(inner *xdb.TxDB) error {
			_, err := inner.Insert("users").Columns("id", "name").Values("n4", "Inner Rolled Back").Exec(ctx)
			if err != nil {
				return err
			}
			return assert.AnError
		})
		require.Error(t, innerErr)
		_, err = tx.Insert("users").Columns("id", "name").Values("n5", "Outer After").Exec(ctx)
		return err
	})
	require.NoError(t, err)

	exists, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "n3")).Exists(ctx)
	require.NoError(t, err)
	assert.True(t, exists)
	exists, err = db.Select("1").From("users").Where(xdb.Cond.Eq("id", "n4")).Exists(ctx)
	require.NoError(t, err)
	assert.False(t, exists)
	exists, err = db.Select("1").From("users").Where(xdb.Cond.Eq("id", "n5")).Exists(ctx)
	require.NoError(t, err)
	assert.True(t, exists)
}

func TestRealDB_FirstSoleFind(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	type user struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	_, err := db.Insert("users").Columns("id", "name", "email").Values("u1", "Alice", "a@x.com").Exec(ctx)
	require.NoError(t, err)
	_, err = db.Insert("users").Columns("id", "name", "email").Values("u2", "Bob", "b@x.com").Exec(ctx)
	require.NoError(t, err)

	first, err := xdb.First[user](ctx, db.Select("id", "name").From("users").OrderBy("id", xdb.ASC))
	require.NoError(t, err)
	assert.Equal(t, "Alice", first.Name)

	sole, err := xdb.Sole[user](ctx, db.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", "u1")))
	require.NoError(t, err)
	assert.Equal(t, "Alice", sole.Name)

	_, err = xdb.Sole[user](ctx, db.Select("id", "name").From("users"))
	assert.ErrorIs(t, err, xdb.ErrMultipleRows)

	found, err := xdb.Find[user](ctx, db.Select("id", "name").From("users"), "u2")
	require.NoError(t, err)
	assert.Equal(t, "Bob", found.Name)

	found, err = xdb.FindBy[user](ctx, db.Select("id", "name").From("users"), "email", "a@x.com")
	require.NoError(t, err)
	assert.Equal(t, "Alice", found.Name)

	_, err = xdb.Find[user](ctx, db.Select("id", "name").From("users"), "missing")
	assert.ErrorIs(t, err, xdb.ErrNotFound)
}

func TestRealDB_TxRetry(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	err := db.TxRetry(ctx, 2, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("users").Columns("id", "name").Values("r1", "Retry").Exec(ctx)
		return err
	})
	require.NoError(t, err)

	exists, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "r1")).Exists(ctx)
	require.NoError(t, err)
	assert.True(t, exists)
}

func TestRealDB_SnakeCaseColumns(t *testing.T) {
	db := testDB(t).WithSnakeCase(true)
	ctx := context.Background()

	type user struct {
		ID    string
		Name  string
		Email *string
	}
	email := "alice@x.com"
	_, err := db.Insert("users").Struct(user{ID: "u1", Name: "Alice", Email: &email}).Exec(ctx)
	require.NoError(t, err)

	var got user
	err = db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &got)
	require.NoError(t, err)
	assert.Equal(t, "u1", got.ID)
	assert.Equal(t, "Alice", got.Name)
	require.NotNil(t, got.Email)
	assert.Equal(t, "alice@x.com", *got.Email)

	_, err = db.Update("users").Struct(user{ID: "u1", Name: "Alice Updated"}).Where(xdb.Cond.Eq("id", "u1")).Exec(ctx)
	require.NoError(t, err)
	err = db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &got)
	require.NoError(t, err)
	assert.Equal(t, "Alice Updated", got.Name)
}

func TestRealDB_OrderByRaw(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	for _, id := range []string{"u1", "u2", "u3"} {
		_, err := db.Insert("users").Columns("id", "name").Values(id, "User "+id).Exec(ctx)
		require.NoError(t, err)
	}

	var ids []string
	err := db.Select("id").From("users").
		OrderByRaw("CASE WHEN id = ? THEN 0 ELSE 1 END, id ASC", "u2").
		All(ctx, &ids)
	require.NoError(t, err)
	assert.Equal(t, []string{"u2", "u1", "u3"}, ids)
}

func TestRealDB_GoMigrator(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS go_mig_test`)
	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS go_mig_migrations`)
	t.Cleanup(func() {
		_, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS go_mig_test`)
		_, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS go_mig_migrations`)
	})

	m := xdb.Migrator{
		DB:    db,
		Table: "go_mig_migrations",
		Migrations: []xdb.Migration{
			{
				Name: "001_create",
				Run: func(ctx context.Context, db *xdb.DB) error {
					_, err := db.RawExec(ctx, `CREATE TABLE go_mig_test (id VARCHAR(255) PRIMARY KEY, name VARCHAR(255))`)
					return err
				},
				Down: func(ctx context.Context, db *xdb.DB) error {
					_, err := db.RawExec(ctx, `DROP TABLE IF EXISTS go_mig_test`)
					return err
				},
			},
			{
				Name: "002_seed",
				Run: func(ctx context.Context, db *xdb.DB) error {
					_, err := db.Insert("go_mig_test").Columns("id", "name").Values("g1", "Go").Exec(ctx)
					return err
				},
				Down: func(ctx context.Context, db *xdb.DB) error {
					_, err := db.Delete("go_mig_test").Where(xdb.Cond.Eq("id", "g1")).Exec(ctx)
					return err
				},
			},
		},
	}

	n, err := m.Migrate(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	n, err = m.Migrate(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, n)

	applied, err := m.Applied(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"001_create", "002_seed"}, applied)

	count, err := db.Select("1").From("go_mig_test").Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	n, err = m.Rollback(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, n)

	applied, err = m.Applied(ctx)
	require.NoError(t, err)
	assert.Empty(t, applied)

	_, err = db.Select("1").From("go_mig_test").Count(ctx)
	assert.Error(t, err)
}

func TestRealDB_Truncate(t *testing.T) {
	db := testDB(t)
	resetItemsTable(t, db)
	ctx := context.Background()

	if _, err := db.Insert("items").Columns("name").Values("one").InsertGetID(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert("items").Columns("name").Values("two").InsertGetID(ctx); err != nil {
		t.Fatal(err)
	}

	require.NoError(t, db.Truncate(ctx, "items"))

	count, err := db.Select("1").From("items").Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, count)

	id, err := db.Insert("items").Columns("name").Values("three").InsertGetID(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), id)
}

func TestRealDB_ReturningHelpers(t *testing.T) {
	db := testDB(t)
	if db.Dialect().DriverName() == "mysql" {
		t.Skip("MySQL does not support RETURNING")
	}
	ctx := context.Background()

	type user struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	var inserted []user
	err := db.Insert("users").Columns("id", "name").
		Values("u1", "Alice").Values("u2", "Bob").
		Returning("id", "name").
		All(ctx, &inserted)
	require.NoError(t, err)
	require.Len(t, inserted, 2)
	assert.Equal(t, "Alice", inserted[0].Name)

	var updatedName string
	err = db.Update("users").Set("name", "Alice Updated").
		Where(xdb.Cond.Eq("id", "u1")).
		Returning("name").
		One(ctx, &updatedName)
	require.NoError(t, err)
	assert.Equal(t, "Alice Updated", updatedName)

	var updatedIDs []string
	err = db.Update("users").Set("name", "Everyone").
		Returning("id").
		All(ctx, &updatedIDs)
	require.NoError(t, err)
	assert.Len(t, updatedIDs, 2)

	var deletedID string
	err = db.Delete("users").Where(xdb.Cond.Eq("id", "u1")).
		Returning("id").
		One(ctx, &deletedID)
	require.NoError(t, err)
	assert.Equal(t, "u1", deletedID)

	err = db.Delete("users").Where(xdb.Cond.Eq("id", "missing")).
		Returning("id").
		One(ctx, &deletedID)
	assert.ErrorIs(t, err, xdb.ErrNotFound)

	var deletedIDs []string
	err = db.Delete("users").Where(xdb.Cond.Eq("id", "u2")).
		Returning("id").
		All(ctx, &deletedIDs)
	require.NoError(t, err)
	assert.Equal(t, []string{"u2"}, deletedIDs)
}

func TestRealDB_SchemaBuilder(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	schema := db.Schema()

	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS schema_items_v2`)
	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS schema_items`)
	t.Cleanup(func() {
		_, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS schema_items_v2`)
		_, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS schema_items`)
	})

	ok, err := schema.HasTable(ctx, "schema_items")
	require.NoError(t, err)
	assert.False(t, ok)

	err = schema.Create(ctx, "schema_items", func(b *xdb.Blueprint) {
		b.ID()
		b.String("name").Unique()
		b.Boolean("active").Default(true)
		b.Integer("score").Default(0)
		b.Timestamps()
		b.Index("score")
	})
	require.NoError(t, err)

	ok, err = schema.HasTable(ctx, "schema_items")
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = schema.HasColumn(ctx, "schema_items", "name")
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = schema.HasColumn(ctx, "schema_items", "missing")
	require.NoError(t, err)
	assert.False(t, ok)

	ok, err = schema.HasColumns(ctx, "schema_items", "name", "score")
	require.NoError(t, err)
	assert.True(t, ok)

	_, err = db.Insert("schema_items").Columns("name").Values("widget").Exec(ctx)
	require.NoError(t, err)

	type item struct {
		ID     int    `db:"id"`
		Name   string `db:"name"`
		Active bool   `db:"active"`
		Score  int    `db:"score"`
	}
	var got item
	err = db.Select("id", "name", "active", "score").From("schema_items").
		Where(xdb.Cond.Eq("name", "widget")).
		One(ctx, &got)
	require.NoError(t, err)
	assert.Equal(t, "widget", got.Name)
	assert.True(t, got.Active)
	assert.Equal(t, 0, got.Score)

	require.NoError(t, schema.Rename(ctx, "schema_items", "schema_items_v2"))
	ok, err = schema.HasTable(ctx, "schema_items")
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = schema.HasTable(ctx, "schema_items_v2")
	require.NoError(t, err)
	assert.True(t, ok)

	require.NoError(t, schema.Drop(ctx, "schema_items_v2"))
	ok, err = schema.HasTable(ctx, "schema_items_v2")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestRealDB_SimpleAndCursorPagination(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()

	for _, id := range []string{"u1", "u2", "u3", "u4", "u5"} {
		_, err := db.Insert("users").Columns("id", "name").Values(id, "User "+id).Exec(ctx)
		require.NoError(t, err)
	}

	type user struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	base := func() xdb.SelectBuilder {
		return db.Select("id", "name").From("users")
	}

	simple, err := xdb.SimplePaginate[user](ctx, base().OrderBy("id", xdb.ASC), xdb.Page{Number: 1, Size: 2})
	require.NoError(t, err)
	assert.Len(t, simple.Items, 2)
	assert.True(t, simple.HasMore)

	simple, err = xdb.SimplePaginate[user](ctx, base().OrderBy("id", xdb.ASC), xdb.Page{Number: 3, Size: 2})
	require.NoError(t, err)
	assert.Len(t, simple.Items, 1)
	assert.False(t, simple.HasMore)

	var cursor string
	var asc []string
	for {
		page, err := xdb.CursorPaginate[user](ctx, base(), xdb.CursorOrder{Column: "id"}, 2, cursor)
		require.NoError(t, err)
		for _, u := range page.Items {
			asc = append(asc, u.ID)
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	assert.Equal(t, []string{"u1", "u2", "u3", "u4", "u5"}, asc)

	cursor = ""
	var desc []string
	for {
		page, err := xdb.CursorPaginate[user](ctx, base(), xdb.CursorOrder{Column: "id", Dir: xdb.DESC}, 2, cursor)
		require.NoError(t, err)
		for _, u := range page.Items {
			desc = append(desc, u.ID)
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	assert.Equal(t, []string{"u5", "u4", "u3", "u2", "u1"}, desc)

	var scalar []string
	cursor = ""
	for {
		page, err := xdb.CursorPaginate[string](ctx, db.Select("id").From("users"), xdb.CursorOrder{Column: "id"}, 2, cursor)
		require.NoError(t, err)
		scalar = append(scalar, page.Items...)
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}
	assert.Equal(t, []string{"u1", "u2", "u3", "u4", "u5"}, scalar)
}

func TestRealDB_SchemaIntrospectionAndAlter(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	schema := db.Schema()

	cleanup := func() {
		_, _ = db.RawExec(context.Background(), `DROP VIEW IF EXISTS schema_children_view`)
		_, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS schema_children_v2`)
		_, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS schema_children`)
		_, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS schema_parents`)
	}
	cleanup()
	t.Cleanup(cleanup)

	require.NoError(t, schema.Create(ctx, "schema_parents", func(b *xdb.Blueprint) {
		b.ID()
		b.String("name")
	}))
	require.NoError(t, schema.Create(ctx, "schema_children", func(b *xdb.Blueprint) {
		b.ID()
		b.ForeignID("parent_id").Constrained().References("schema_parents", "id").OnDelete("CASCADE")
		b.String("email").Unique()
		b.String("label").Index()
		b.Boolean("active").Default(true)
		b.Integer("score").Default(0)
		b.Timestamps()
	}))
	_, err := db.RawExec(ctx, `CREATE VIEW schema_children_view AS SELECT id, email FROM schema_children`)
	require.NoError(t, err)

	tables, err := schema.Tables(ctx)
	require.NoError(t, err)
	names := make([]string, len(tables))
	for i, tbl := range tables {
		names[i] = tbl.Name
	}
	assert.Contains(t, names, "schema_parents")
	assert.Contains(t, names, "schema_children")

	views, err := schema.Views(ctx)
	require.NoError(t, err)
	var viewFound bool
	for _, v := range views {
		if v.Name == "schema_children_view" {
			viewFound = true
			assert.NotEmpty(t, v.Definition)
		}
	}
	assert.True(t, viewFound)
	ok, err := schema.HasView(ctx, "schema_children_view")
	require.NoError(t, err)
	assert.True(t, ok)

	cols, err := schema.Columns(ctx, "schema_children")
	require.NoError(t, err)
	colByName := map[string]xdb.ColumnInfo{}
	for _, c := range cols {
		colByName[c.Name] = c
	}
	idCol, ok := colByName["id"]
	require.True(t, ok)
	assert.True(t, idCol.AutoIncrement)
	if db.Dialect().DriverName() != "sqlite3" {
		assert.False(t, idCol.Nullable)
	}
	require.Contains(t, colByName, "parent_id")
	assert.False(t, colByName["active"].Nullable)

	ok, err = schema.HasIndex(ctx, "schema_children", "label")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = schema.HasUnique(ctx, "schema_children", "email")
	require.NoError(t, err)
	assert.True(t, ok)

	fks, err := schema.ForeignKeys(ctx, "schema_children")
	require.NoError(t, err)
	require.Len(t, fks, 1)
	assert.Equal(t, []string{"parent_id"}, fks[0].Columns)
	assert.Equal(t, "schema_parents", fks[0].ForeignTable)
	assert.Equal(t, []string{"id"}, fks[0].ForeignColumns)
	assert.Equal(t, "cascade", fks[0].OnDelete)

	require.NoError(t, schema.Alter(ctx, "schema_children", func(b *xdb.Blueprint) {
		b.String("note").Nullable()
		b.Integer("rank").Default(0)
		b.RenameColumn("note", "notes")
		b.DropColumn("rank")
		b.Index("notes")
	}))
	ok, err = schema.HasColumn(ctx, "schema_children", "notes")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = schema.HasColumn(ctx, "schema_children", "rank")
	require.NoError(t, err)
	assert.False(t, ok)
	ok, err = schema.HasIndex(ctx, "schema_children", "notes")
	require.NoError(t, err)
	assert.True(t, ok)

	require.NoError(t, schema.Alter(ctx, "schema_children", func(b *xdb.Blueprint) {
		b.DropIndex("schema_children_notes_index")
	}))
	ok, err = schema.HasIndex(ctx, "schema_children", "notes")
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, schema.Rename(ctx, "schema_children", "schema_children_v2"))
	ok, err = schema.HasTable(ctx, "schema_children_v2")
	require.NoError(t, err)
	assert.True(t, ok)
}

func TestRealDB_MigratorFresh(t *testing.T) {
	db, _ := newSQLiteFileDB(t)
	ctx := context.Background()

	m := xdb.Migrator{
		DB: db,
		Migrations: []xdb.Migration{{
			Name: "001_create",
			Run: func(ctx context.Context, db *xdb.DB) error {
				_, err := db.RawExec(ctx, `CREATE TABLE fresh_test (id INTEGER PRIMARY KEY)`)
				return err
			},
			Down: func(ctx context.Context, db *xdb.DB) error {
				_, err := db.RawExec(ctx, `DROP TABLE IF EXISTS fresh_test`)
				return err
			},
		}},
	}
	n, err := m.Fresh(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	ok, err := db.Schema().HasTable(ctx, "fresh_test")
	require.NoError(t, err)
	assert.True(t, ok)

	n, err = m.Fresh(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

func TestRealDB_SchemaDumpLoad(t *testing.T) {
	db, _ := newSQLiteFileDB(t)
	ctx := context.Background()
	schema := db.Schema()

	require.NoError(t, schema.Create(ctx, "dump_parents", func(b *xdb.Blueprint) {
		b.ID()
		b.String("name")
	}))
	require.NoError(t, schema.Create(ctx, "dump_children", func(b *xdb.Blueprint) {
		b.ID()
		b.ForeignID("parent_id").Constrained().References("dump_parents", "id").OnDelete("CASCADE")
		b.String("email").Unique()
		b.String("label").Index()
		b.Boolean("active").Default(true)
		b.Integer("score").Default(0)
		b.Timestamps()
	}))
	_, err := db.RawExec(ctx, `CREATE VIEW dump_children_view AS SELECT id, email FROM dump_children`)
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "schema.sql")
	require.NoError(t, db.DumpSchema(ctx, path, true))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "CREATE TABLE")
	assert.Contains(t, string(raw), "dump_children_view")

	require.NoError(t, schema.DropAllTables(ctx))
	ok, err := schema.HasTable(ctx, "dump_parents")
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, db.LoadSchema(ctx, path))

	ok, err = schema.HasTable(ctx, "dump_parents")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = schema.HasTable(ctx, "dump_children")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = schema.HasView(ctx, "dump_children_view")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = schema.HasColumn(ctx, "dump_children", "label")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = schema.HasIndex(ctx, "dump_children", "label")
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = schema.HasUnique(ctx, "dump_children", "email")
	require.NoError(t, err)
	assert.True(t, ok)
	fks, err := schema.ForeignKeys(ctx, "dump_children")
	require.NoError(t, err)
	require.Len(t, fks, 1)
	assert.Equal(t, "dump_parents", fks[0].ForeignTable)
}

func TestRealDB_JSONPath(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	schema := db.Schema()
	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS json_test`)
	t.Cleanup(func() { _, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS json_test`) })

	require.NoError(t, schema.Create(ctx, "json_test", func(b *xdb.Blueprint) {
		b.ID()
		b.JSONB("data")
	}))

	_, err := db.Insert("json_test").Columns("data").
		Values(`{"user":{"name":"Alice"},"meta":{"tags":"golang"},"items":[{"name":"x"}]}`).
		Values(`{"user":{"name":"Bob"},"meta":{"tags":"rust"}}`).
		Exec(ctx)
	require.NoError(t, err)

	count, err := db.Select("1").From("json_test").
		Where(xdb.Cond.JsonPath("data", "user.name").Eq("Alice")).
		Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	count, err = db.Select("1").From("json_test").
		Where(xdb.Cond.JsonPath("data", "$.items[0].name").Eq("x")).
		Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	count, err = db.Select("1").From("json_test").
		Where(xdb.Cond.JsonPath("data", "meta.tags").Like("go%")).
		Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	count, err = db.Select("1").From("json_test").
		Where(xdb.Cond.JsonPath("data", "meta.missing").IsNull()).
		Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	var name string
	err = db.Select(xdb.JSONText("data", "user.name")+" AS name").From("json_test").
		Where(xdb.Cond.JsonPath("data", "user.name").Eq("Bob")).
		One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Bob", name)
}

func TestRealDB_ReadReplicaRouting(t *testing.T) {
	driver := os.Getenv("XDB_TEST_DRIVER")
	if driver == "" {
		driver = "sqlite3"
	}
	if driver != "sqlite3" {
		t.Skip("read replica routing smoke test uses sqlite file")
	}
	f := filepath.Join(t.TempDir(), "replica.db")
	db, err := xdb.New(xdb.DBConfig{
		Driver:   "sqlite3",
		DSN:      f,
		ReadDSNs: []string{f},
	})
	require.NoError(t, err)
	defer db.Close()
	ctx := context.Background()
	_, err = db.RawExec(ctx, `CREATE TABLE users (id TEXT PRIMARY KEY, name TEXT)`)
	require.NoError(t, err)

	_, err = db.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(ctx)
	require.NoError(t, err)

	var name string
	err = db.Select("name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &name)
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	count, err := db.Writer().Select("1").From("users").Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

func TestRealDB_EncryptedColumns(t *testing.T) {
	enc, err := xdb.NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	db := testDB(t).WithEncrypter(enc)
	ctx := context.Background()
	schema := db.Schema()

	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS encrypted_vaults`)
	t.Cleanup(func() { _, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS encrypted_vaults`) })
	require.NoError(t, schema.Create(ctx, "encrypted_vaults", func(b *xdb.Blueprint) {
		b.ID()
		b.Text("secret")
		b.Text("codes").Nullable()
	}))

	_, err = db.Insert("encrypted_vaults").Columns("secret", "codes").
		Values(xdb.Encrypted[string]{Value: "ghp_secret"}, &xdb.Encrypted[[]string]{Value: []string{"7f3a", "91c2"}}).
		Exec(ctx)
	require.NoError(t, err)

	var stored string
	require.NoError(t, db.RawOne(ctx, &stored, `SELECT secret FROM encrypted_vaults`))
	assert.NotEqual(t, "ghp_secret", stored)
	plain, err := enc.DecryptString(stored)
	require.NoError(t, err)
	assert.Equal(t, "ghp_secret", plain)

	type vault struct {
		ID     int64                    `db:"id"`
		Secret xdb.Encrypted[string]    `db:"secret"`
		Codes  *xdb.Encrypted[[]string] `db:"codes"`
	}
	var got vault
	require.NoError(t, db.Select("id", "secret", "codes").From("encrypted_vaults").One(ctx, &got))
	assert.Equal(t, "ghp_secret", got.Secret.Value)
	require.NotNil(t, got.Codes)
	assert.Equal(t, []string{"7f3a", "91c2"}, got.Codes.Value)

	_, err = db.Update("encrypted_vaults").
		Set("codes", &xdb.Encrypted[[]string]{Value: []string{"new"}}).
		Where(xdb.Cond.Eq("id", got.ID)).
		Exec(ctx)
	require.NoError(t, err)

	var updated vault
	require.NoError(t, db.Select("id", "secret", "codes").From("encrypted_vaults").One(ctx, &updated))
	require.NotNil(t, updated.Codes)
	assert.Equal(t, []string{"new"}, updated.Codes.Value)

	values, err := xdb.Pluck[xdb.Encrypted[string]](ctx, db.Select().From("encrypted_vaults"), "secret")
	require.NoError(t, err)
	require.Len(t, values, 1)
	assert.Equal(t, "ghp_secret", values[0].Value)
}

func TestRealDB_FullText(t *testing.T) {
	db := testDB(t)
	driver := db.Dialect().DriverName()
	if driver == "sqlite3" {
		t.Skip("full-text search is not supported on SQLite")
	}
	ctx := context.Background()
	schema := db.Schema()
	_, _ = db.RawExec(ctx, `DROP TABLE IF EXISTS ft_articles`)
	t.Cleanup(func() { _, _ = db.RawExec(context.Background(), `DROP TABLE IF EXISTS ft_articles`) })

	require.NoError(t, schema.Create(ctx, "ft_articles", func(b *xdb.Blueprint) {
		b.ID()
		b.String("title")
		b.Text("body")
		b.FullText("title", "body")
	}))
	_, err := db.Insert("ft_articles").Columns("title", "body").
		Values("Go database guide", "golang sql builders").
		Values("Cooking", "pasta and tomatoes").
		Values("Go tips", "goroutines and channels").
		Exec(ctx)
	require.NoError(t, err)

	search := xdb.FullText{Columns: []string{"title", "body"}, Terms: "golang"}
	if driver == "mysql" {
		search.Mode = xdb.Boolean
		search.Terms = "+golang"
	}
	count, err := db.Select("1").From("ft_articles").WhereFullText(search).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	var title string
	err = db.Select("title").From("ft_articles").WhereFullText(search).OrderByRelevance(search).One(ctx, &title)
	require.NoError(t, err)
	assert.Equal(t, "Go database guide", title)
}
