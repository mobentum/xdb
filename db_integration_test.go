//go:build integration

package xdb_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mobentum/xdb"
)

func newMock(t *testing.T) (*xdb.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	return xdb.Wrap(sqlx.NewDb(sqlDB, "postgres")), mock
}

func TestIntegration_Select_One(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))

	var u struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err := d.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &u)
	require.NoError(t, err)
	assert.Equal(t, "u1", u.ID)
	assert.Equal(t, "Alice", u.Name)
}

func TestIntegration_Select_One_NotFound(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT id FROM users WHERE id = \$1`).
		WithArgs("missing").
		WillReturnError(sql.ErrNoRows)

	var u struct {
		ID string `db:"id"`
	}
	err := d.Select("id").From("users").Where(xdb.Cond.Eq("id", "missing")).One(context.Background(), &u)
	assert.ErrorIs(t, err, xdb.ErrNotFound)
}

func TestIntegration_Select_All(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow("u2", "Bob").
			AddRow("u1", "Alice"))

	var users []struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err := d.Select("id", "name").From("users").OrderBy("name", xdb.ASC).All(ctx, &users)
	require.NoError(t, err)
	assert.Len(t, users, 2)
}

func TestIntegration_Select_Count(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(42))

	count, err := d.Select("*").From("users").Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 42, count)
}

func TestIntegration_Select_Exists(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM users WHERE id = \$1\)`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	exists, err := d.Select("1").From("users").Where(xdb.Cond.Eq("id", "u1")).Exists(context.Background())
	require.NoError(t, err)
	assert.True(t, exists)
}

func TestIntegration_Select_NotExists(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM users WHERE id = \$1\)`).
		WithArgs("missing").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))

	exists, err := d.Select("1").From("users").Where(xdb.Cond.Eq("id", "missing")).Exists(context.Background())
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestIntegration_Insert_Exec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`INSERT INTO users \(id,name\) VALUES \(\$1,\$2\)`).
		WithArgs("u1", "Alice").
		WillReturnResult(sqlmock.NewResult(1, 1))

	n, err := d.Insert("users").Columns("id", "name").Values("u1", "Alice").Exec(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
}

func TestIntegration_Insert_One(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`INSERT INTO users \(id,name\) VALUES \(\$1,\$2\) RETURNING id, name`).
		WithArgs("u1", "Alice").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))

	var u struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err := d.Insert("users").Columns("id", "name").Values("u1", "Alice").Returning("id", "name").One(context.Background(), &u)
	require.NoError(t, err)
	assert.Equal(t, "u1", u.ID)
	assert.Equal(t, "Alice", u.Name)
}

func TestIntegration_Update_Exec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`UPDATE users SET name = \$1 WHERE id = \$2`).
		WithArgs("Bob", "u1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	n, err := d.Update("users").Set("name", "Bob").Where(xdb.Cond.Eq("id", "u1")).Exec(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
}

func TestIntegration_Update_ExecMustAffect_Success(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`UPDATE users SET name = \$1 WHERE id = \$2`).
		WithArgs("Bob", "u1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := d.Update("users").Set("name", "Bob").Where(xdb.Cond.Eq("id", "u1")).ExecMustAffect(context.Background())
	assert.NoError(t, err)
}

func TestIntegration_Update_ExecMustAffect_NoRows(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`UPDATE users SET name = \$1 WHERE id = \$2`).
		WithArgs("Bob", "missing").
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := d.Update("users").Set("name", "Bob").Where(xdb.Cond.Eq("id", "missing")).ExecMustAffect(context.Background())
	assert.ErrorIs(t, err, xdb.ErrNoRows)
}

func TestIntegration_Update_One(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`UPDATE users SET name = \$1 WHERE id = \$2 RETURNING id, name`).
		WithArgs("Bob", "u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Bob"))

	var u struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	err := d.Update("users").Set("name", "Bob").Where(xdb.Cond.Eq("id", "u1")).Returning("id", "name").One(context.Background(), &u)
	require.NoError(t, err)
	assert.Equal(t, "Bob", u.Name)
}

func TestIntegration_Delete_Exec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`DELETE FROM users WHERE id = \$1`).
		WithArgs("u1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	n, err := d.Delete("users").Where(xdb.Cond.Eq("id", "u1")).Exec(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
}

func TestIntegration_Delete_ExecMustAffect_Success(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`DELETE FROM users WHERE id = \$1`).
		WithArgs("u1").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := d.Delete("users").Where(xdb.Cond.Eq("id", "u1")).ExecMustAffect(context.Background())
	assert.NoError(t, err)
}

func TestIntegration_Delete_ExecMustAffect_NoRows(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`DELETE FROM users WHERE id = \$1`).
		WithArgs("missing").
		WillReturnResult(sqlmock.NewResult(0, 0))

	err := d.Delete("users").Where(xdb.Cond.Eq("id", "missing")).ExecMustAffect(context.Background())
	assert.ErrorIs(t, err, xdb.ErrNoRows)
}

func TestIntegration_RawOne(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(5))

	var n int
	err := d.RawOne(context.Background(), &n, "SELECT COUNT(*) FROM users")
	require.NoError(t, err)
	assert.Equal(t, 5, n)
}

func TestIntegration_RawOne_NotFound(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT \* FROM users WHERE id = \$1`).
		WithArgs("missing").
		WillReturnError(sql.ErrNoRows)

	var u struct{}
	err := d.RawOne(context.Background(), &u, "SELECT * FROM users WHERE id = $1", "missing")
	assert.ErrorIs(t, err, xdb.ErrNotFound)
}

func TestIntegration_RawAll(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow("u1", "Alice").
			AddRow("u2", "Bob"))

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	var users []User
	err := d.RawAll(context.Background(), &users, "SELECT id, name FROM users ORDER BY id")
	require.NoError(t, err)
	assert.Len(t, users, 2)
}

func TestIntegration_RawExec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`INSERT INTO users \(id, name\) VALUES \(\$1, \$2\)`).
		WithArgs("u1", "Alice").
		WillReturnResult(sqlmock.NewResult(1, 1))

	n, err := d.RawExec(context.Background(), "INSERT INTO users (id, name) VALUES ($1, $2)", "u1", "Alice")
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
}

func TestIntegration_Paginate(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(25))

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY name ASC LIMIT 10 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow("u1", "Alice").
			AddRow("u2", "Bob"))

	result, err := xdb.Paginate[struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}](context.Background(),
		d.Select("id", "name").From("users").OrderBy("name", xdb.ASC),
		xdb.Page{Number: 1, Size: 10},
	)
	require.NoError(t, err)
	assert.Len(t, result.Items, 2)
	assert.Equal(t, 25, result.Total)
	assert.Equal(t, 1, result.Page)
	assert.Equal(t, 10, result.PageSize)
	assert.Equal(t, 3, result.TotalPages)
}

func TestIntegration_PaginateWithCount(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	// PaginateWithCount adds COUNT(*) OVER() AS xdb_total to the SELECT
	mock.ExpectQuery(`SELECT COUNT\(\*\) OVER\(\) AS xdb_total, id, name FROM users ORDER BY name ASC LIMIT 10 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"xdb_total", "id", "name"}).
			AddRow(25, "u1", "Alice").
			AddRow(25, "u2", "Bob"))

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	result, err := xdb.PaginateWithCount[User](ctx,
		d.Select("id", "name").From("users").OrderBy("name", xdb.ASC),
		xdb.Page{Number: 1, Size: 10},
	)
	require.NoError(t, err)
	assert.Len(t, result.Items, 2)
	assert.Equal(t, 25, result.Total)
	assert.Equal(t, 1, result.Page)
	assert.Equal(t, 10, result.PageSize)
	assert.Equal(t, 3, result.TotalPages)
}

func TestIntegration_Each(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow("u1", "Alice").
			AddRow("u2", "Bob"))

	var ids []string
	err := d.Select("id", "name").From("users").OrderBy("id", xdb.ASC).
		Each(context.Background(), func(r *sqlx.Rows) error {
			var u struct {
				ID   string `db:"id"`
				Name string `db:"name"`
			}
			if err := r.StructScan(&u); err != nil {
				return err
			}
			ids = append(ids, u.ID)
			return nil
		})
	require.NoError(t, err)
	assert.Equal(t, []string{"u1", "u2"}, ids)
}

func TestIntegration_Tx_Commit(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE accounts SET balance = balance - \$1 WHERE id = \$2`).
		WithArgs(50, "a1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`UPDATE accounts SET balance = balance \+ \$1 WHERE id = \$2`).
		WithArgs(50, "a2").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := d.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Update("accounts").
			SetExpr("balance", "balance - ?", 50).
			Where(xdb.Cond.Eq("id", "a1")).
			Exec(ctx)
		require.NoError(t, err)

		_, err = tx.Update("accounts").
			SetExpr("balance", "balance + ?", 50).
			Where(xdb.Cond.Eq("id", "a2")).
			Exec(ctx)
		require.NoError(t, err)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_Tx_Rollback(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE items SET qty = \$1 WHERE id = \$2`).
		WithArgs(20, "i1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectRollback()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		_, err := tx.Update("items").
			Set("qty", 20).
			Where(xdb.Cond.Eq("id", "i1")).
			Exec(context.Background())
		require.NoError(t, err)
		return errors.New("force rollback")
	})
	assert.Error(t, err)
}

func TestIntegration_Tx_RollbackOnPanic(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`UPDATE panics SET val = \$1 WHERE id = \$2`).
		WithArgs(99, "p1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectRollback()

	func() {
		defer func() { recover() }()
		_ = d.Tx(context.Background(), func(tx *xdb.TxDB) error {
			_, _ = tx.Update("panics").
				Set("val", 99).
				Where(xdb.Cond.Eq("id", "p1")).
				Exec(context.Background())
			panic("forced panic")
		})
	}()

	assert.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxDB_Select_One(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id, name FROM txdata WHERE id = \$1`).
		WithArgs("t1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("t1", "hello"))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		var found struct {
			ID   string `db:"id"`
			Name string `db:"name"`
		}
		err := tx.Select("id", "name").
			From("txdata").
			Where(xdb.Cond.Eq("id", "t1")).
			One(context.Background(), &found)
		require.NoError(t, err)
		assert.Equal(t, "hello", found.Name)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_TxDB_Insert_Exec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO txdata \(id\) VALUES \(\$1\)`).
		WithArgs("t1").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		n, err := tx.Insert("txdata").Columns("id").Values("t1").Exec(context.Background())
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_TxDB_Delete_Exec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`DELETE FROM txdata WHERE id = \$1`).
		WithArgs("t1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		n, err := tx.Delete("txdata").Where(xdb.Cond.Eq("id", "t1")).Exec(context.Background())
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_TxDB_Exists(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM txdata WHERE id = \$1\)`).
		WithArgs("t1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		exists, err := tx.Select("1").From("txdata").Where(xdb.Cond.Eq("id", "t1")).Exists(context.Background())
		require.NoError(t, err)
		assert.True(t, exists)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_TxDB_RawOne(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT COUNT\(\*\) FROM txdata`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		var n int
		err := tx.RawOne(context.Background(), &n, "SELECT COUNT(*) FROM txdata")
		require.NoError(t, err)
		assert.Equal(t, 3, n)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_TxDB_RawAll(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id FROM txdata ORDER BY id`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("a").AddRow("b"))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		var all []struct {
			ID string `db:"id"`
		}
		err := tx.RawAll(context.Background(), &all, "SELECT id FROM txdata ORDER BY id")
		require.NoError(t, err)
		assert.Len(t, all, 2)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_TxDB_RawExec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO txdata \(id\) VALUES \(\$1\)`).
		WithArgs("x1").
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		n, err := tx.RawExec(context.Background(), "INSERT INTO txdata (id) VALUES ($1)", "x1")
		require.NoError(t, err)
		assert.Equal(t, int64(1), n)
		return nil
	})
	require.NoError(t, err)
}

func TestIntegration_CTE(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`WITH regional AS \(SELECT region, SUM\(amount\) AS total FROM cte_orders GROUP BY region\) SELECT region, total FROM regional ORDER BY total DESC`).
		WillReturnRows(sqlmock.NewRows([]string{"region", "total"}).
			AddRow("US", 300).
			AddRow("EU", 300))

	type Result struct {
		Region string `db:"region"`
		Total  int    `db:"total"`
	}
	var results []Result
	err := d.CTE().
		WithCTE("regional", "SELECT region, SUM(amount) AS total FROM cte_orders GROUP BY region").
		Select("region", "total").
		From("regional").
		OrderBy("total", xdb.DESC).
		All(context.Background(), &results)
	require.NoError(t, err)
	assert.Len(t, results, 2)
}

func TestIntegration_InsertGetID_Postgres(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`INSERT INTO users \(name\) VALUES \(\$1\) RETURNING id`).
		WithArgs("Alice").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))

	id, err := d.Insert("users").Columns("name").Values("Alice").InsertGetID(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(42), id)
}

func TestIntegration_InsertGetID_MySQL(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	d := xdb.WrapWithDialect(sqlx.NewDb(sqlDB, "mysql"), xdb.MySQL())
	defer d.Close()

	mock.ExpectExec(`INSERT INTO users \(name\) VALUES \(\?\)`).
		WithArgs("Alice").
		WillReturnResult(sqlmock.NewResult(42, 1))

	id, err := d.Insert("users").Columns("name").Values("Alice").InsertGetID(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(42), id)
}

func TestIntegration_InsertGetID_SQLite(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	d := xdb.WrapWithDialect(sqlx.NewDb(sqlDB, "sqlite3"), xdb.SQLite())
	defer d.Close()

	mock.ExpectExec(`INSERT INTO users \(name\) VALUES \(\?\)`).
		WithArgs("Alice").
		WillReturnResult(sqlmock.NewResult(42, 1))

	id, err := d.Insert("users").Columns("name").Values("Alice").InsertGetIDColumn(context.Background(), "id")
	require.NoError(t, err)
	assert.Equal(t, int64(42), id)
}

func TestIntegration_Value(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT name FROM users WHERE id = \$1 LIMIT 1`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))

	name, err := xdb.Value[string](context.Background(),
		d.Select("id").From("users").Where(xdb.Cond.Eq("id", "u1")), "name")
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)
}

func TestIntegration_Pluck(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT name FROM users ORDER BY name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice").AddRow("Bob"))

	names, err := xdb.Pluck[string](context.Background(),
		d.Select("id").From("users").OrderBy("name", xdb.ASC), "name")
	require.NoError(t, err)
	assert.Equal(t, []string{"Alice", "Bob"}, names)
}

func TestIntegration_Aggregates(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()
	base := func() xdb.SelectBuilder {
		return d.Select("id").From("orders").
			Where(xdb.Cond.Eq("user_id", "u1")).
			OrderBy("id", xdb.ASC).Limit(10)
	}

	mock.ExpectQuery(`SELECT SUM\(amount\) FROM orders WHERE user_id = \$1`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(150))
	sum, err := xdb.Sum[int](ctx, base(), "amount")
	require.NoError(t, err)
	assert.Equal(t, 150, sum)

	mock.ExpectQuery(`SELECT AVG\(amount\) FROM orders WHERE user_id = \$1`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"avg"}).AddRow(50))
	avg, err := xdb.Avg[int](ctx, base(), "amount")
	require.NoError(t, err)
	assert.Equal(t, 50, avg)

	mock.ExpectQuery(`SELECT MIN\(amount\) FROM orders WHERE user_id = \$1`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"min"}).AddRow(10))
	min, err := xdb.Min[int](ctx, base(), "amount")
	require.NoError(t, err)
	assert.Equal(t, 10, min)

	mock.ExpectQuery(`SELECT MAX\(amount\) FROM orders WHERE user_id = \$1`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"max"}).AddRow(50))
	max, err := xdb.Max[int](ctx, base(), "amount")
	require.NoError(t, err)
	assert.Equal(t, 50, max)
}

func TestIntegration_CountDistinct(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT COUNT\(DISTINCT email\) FROM users WHERE active = \$1`).
		WithArgs(true).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(3))

	n, err := d.Select("id").From("users").Where(xdb.Cond.Eq("active", true)).CountDistinct(context.Background(), "email")
	require.NoError(t, err)
	assert.Equal(t, 3, n)
}

func TestIntegration_UpdateOrInsert_Update(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM users WHERE email = \$1\)`).
		WithArgs("a@x.com").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(`UPDATE users SET name = \$1 WHERE email = \$2`).
		WithArgs("Alice", "a@x.com").
		WillReturnResult(sqlmock.NewResult(0, 1))

	err := d.UpdateOrInsert(ctx, "users", map[string]any{"email": "a@x.com"}, map[string]any{"name": "Alice"})
	require.NoError(t, err)
}

func TestIntegration_UpdateOrInsert_Insert(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM users WHERE email = \$1\)`).
		WithArgs("new@x.com").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	mock.ExpectExec(`INSERT INTO users \(email,name\) VALUES \(\$1,\$2\)`).
		WithArgs("new@x.com", "New").
		WillReturnResult(sqlmock.NewResult(1, 1))

	err := d.UpdateOrInsert(ctx, "users", map[string]any{"email": "new@x.com"}, map[string]any{"name": "New"})
	require.NoError(t, err)
}

func TestIntegration_UpdateOrInsert_ExistsWithoutValues(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM users WHERE id = \$1\)`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))

	err := d.UpdateOrInsert(context.Background(), "users", map[string]any{"id": "u1"}, nil)
	require.NoError(t, err)
}

func TestIntegration_UpdateOrInsert_NoAttributes(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	err := d.UpdateOrInsert(context.Background(), "users", nil, map[string]any{"name": "Alice"})
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Chunk(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 2 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("1", "A").AddRow("2", "B"))
	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 2 OFFSET 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("3", "C").AddRow("4", "D"))
	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 2 OFFSET 4`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("5", "E"))

	var got []string
	for rows, err := range xdb.Chunk[User](ctx, d.Select("id", "name").From("users").OrderBy("id", xdb.ASC), 2) {
		require.NoError(t, err)
		for _, u := range rows {
			got = append(got, u.ID)
		}
	}
	assert.Equal(t, []string{"1", "2", "3", "4", "5"}, got)
}

func TestIntegration_Chunk_StopsEarly(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID string `db:"id"`
	}
	mock.ExpectQuery(`SELECT id FROM users ORDER BY id ASC LIMIT 2 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("1").AddRow("2"))

	count := 0
	for _, err := range xdb.Chunk[User](ctx, d.Select("id").From("users").OrderBy("id", xdb.ASC), 2) {
		require.NoError(t, err)
		count++
		break
	}
	assert.Equal(t, 1, count)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Chunk_InvalidSize(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	var gotErr error
	for _, err := range xdb.Chunk[struct {
		ID string `db:"id"`
	}](context.Background(), d.Select("id").From("users"), 0) {
		gotErr = err
	}
	require.Error(t, gotErr)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Lazy(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID string `db:"id"`
	}
	mock.ExpectQuery(`SELECT id FROM users ORDER BY id ASC LIMIT 2 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("1").AddRow("2"))
	mock.ExpectQuery(`SELECT id FROM users ORDER BY id ASC LIMIT 2 OFFSET 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("3"))

	var got []string
	for u, err := range xdb.Lazy[User](ctx, d.Select("id").From("users").OrderBy("id", xdb.ASC), 2) {
		require.NoError(t, err)
		got = append(got, u.ID)
	}
	assert.Equal(t, []string{"1", "2", "3"}, got)
}

func TestIntegration_ChunkByID(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("1", "A").AddRow("2", "B"))
	mock.ExpectQuery(`SELECT id, name FROM users WHERE id > \$1 ORDER BY id ASC LIMIT 2`).
		WithArgs("2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("3", "C"))

	var got []string
	for rows, err := range xdb.ChunkByID[User](ctx, d.Select("id", "name").From("users"), 2, "id") {
		require.NoError(t, err)
		for _, u := range rows {
			got = append(got, u.ID)
		}
	}
	assert.Equal(t, []string{"1", "2", "3"}, got)
}

func TestIntegration_ChunkByID_Scalar(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT id FROM users ORDER BY id ASC LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("a").AddRow("b"))
	mock.ExpectQuery(`SELECT id FROM users WHERE id > \$1 ORDER BY id ASC LIMIT 2`).
		WithArgs("b").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("c"))

	var got []string
	for rows, err := range xdb.ChunkByID[string](ctx, d.Select("id").From("users"), 2, "id") {
		require.NoError(t, err)
		got = append(got, rows...)
	}
	assert.Equal(t, []string{"a", "b", "c"}, got)
}

func TestIntegration_ChunkByID_MissingColumn(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	type User struct {
		Name string `db:"name"`
	}
	mock.ExpectQuery(`SELECT name FROM users ORDER BY id ASC LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("A"))

	var gotErr error
	for _, err := range xdb.ChunkByID[User](context.Background(), d.Select("name").From("users"), 2, "id") {
		gotErr = err
	}
	require.Error(t, gotErr)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_LazyByID(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID string `db:"id"`
	}
	mock.ExpectQuery(`SELECT id FROM users ORDER BY id ASC LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("1").AddRow("2"))
	mock.ExpectQuery(`SELECT id FROM users WHERE id > \$1 ORDER BY id ASC LIMIT 2`).
		WithArgs("2").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("3"))

	var got []string
	for u, err := range xdb.LazyByID[User](ctx, d.Select("id").From("users"), 2, "id") {
		require.NoError(t, err)
		got = append(got, u.ID)
	}
	assert.Equal(t, []string{"1", "2", "3"}, got)
}

func TestIntegration_FirstSoleFind(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("1", "A"))
	first, err := xdb.First[User](ctx, d.Select("id", "name").From("users").OrderBy("id", xdb.ASC))
	require.NoError(t, err)
	assert.Equal(t, "A", first.Name)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1 LIMIT 2`).
		WithArgs("1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("1", "A"))
	sole, err := xdb.Sole[User](ctx, d.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", "1")))
	require.NoError(t, err)
	assert.Equal(t, "1", sole.ID)

	mock.ExpectQuery(`SELECT id, name FROM users LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("1", "A").AddRow("2", "B"))
	_, err = xdb.Sole[User](ctx, d.Select("id", "name").From("users"))
	assert.ErrorIs(t, err, xdb.ErrMultipleRows)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1`).
		WithArgs("missing").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
	_, err = xdb.Find[User](ctx, d.Select("id", "name").From("users"), "missing")
	assert.ErrorIs(t, err, xdb.ErrNotFound)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE email = \$1`).
		WithArgs("a@x.com").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("1", "A"))
	found, err := xdb.FindBy[User](ctx, d.Select("id", "name").From("users"), "email", "a@x.com")
	require.NoError(t, err)
	assert.Equal(t, "1", found.ID)
}

func TestIntegration_TxNestedSavepointCommit(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u2").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`RELEASE SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		return tx.Tx(context.Background(), func(inner *xdb.TxDB) error {
			_, err := inner.Insert("users").Columns("id").Values("u2").Exec(context.Background())
			return err
		})
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxNestedSavepointRollback(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u2").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`ROLLBACK TO SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`RELEASE SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u3").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		innerErr := tx.Tx(context.Background(), func(inner *xdb.TxDB) error {
			_, err := inner.Insert("users").Columns("id").Values("u2").Exec(context.Background())
			require.NoError(t, err)
			return errors.New("abort inner")
		})
		require.Error(t, innerErr)
		_, err := tx.Insert("users").Columns("id").Values("u3").Exec(context.Background())
		return err
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxRetry(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u1").
		WillReturnError(errors.New("deadlock detected"))
	mock.ExpectRollback()
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	attempts := 0
	err := d.TxRetry(ctx, 2, func(tx *xdb.TxDB) error {
		attempts++
		_, err := tx.Insert("users").Columns("id").Values("u1").Exec(ctx)
		return err
	})
	require.NoError(t, err)
	assert.Equal(t, 2, attempts)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxRetry_NonRetryable(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u1").
		WillReturnError(errors.New("duplicate key value violates unique constraint"))
	mock.ExpectRollback()

	attempts := 0
	err := d.TxRetry(ctx, 3, func(tx *xdb.TxDB) error {
		attempts++
		_, err := tx.Insert("users").Columns("id").Values("u1").Exec(ctx)
		return err
	})
	require.ErrorIs(t, err, xdb.ErrDuplicateKey)
	assert.Equal(t, 1, attempts)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_ChunkByID_InvalidSize(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	var gotErr error
	for _, err := range xdb.ChunkByID[struct {
		ID string `db:"id"`
	}](context.Background(), d.Select("id").From("users"), 0, "id") {
		gotErr = err
	}
	require.Error(t, gotErr)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_FirstSole_NotFound(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID string `db:"id"`
	}

	mock.ExpectQuery(`SELECT id FROM users LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	_, err := xdb.First[User](ctx, d.Select("id").From("users"))
	assert.ErrorIs(t, err, xdb.ErrNotFound)

	mock.ExpectQuery(`SELECT id FROM users LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	_, err = xdb.Sole[User](ctx, d.Select("id").From("users"))
	assert.ErrorIs(t, err, xdb.ErrNotFound)
}

func TestIntegration_TxNestedSavepointPanic(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ROLLBACK TO SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`RELEASE SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	assert.Panics(t, func() {
		_ = d.Tx(context.Background(), func(tx *xdb.TxDB) error {
			return tx.Tx(context.Background(), func(inner *xdb.TxDB) error {
				panic("boom")
			})
		})
	})
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxRetry_CanceledContext(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	called := false
	err := d.TxRetry(ctx, 3, func(tx *xdb.TxDB) error {
		called = true
		return nil
	})
	assert.ErrorIs(t, err, context.Canceled)
	assert.False(t, called)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_SnakeCaseAutoColumns(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	d = d.WithSnakeCase(true)

	mock.ExpectQuery(`SELECT id, user_name FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "user_name"}).AddRow("u1", "Alice"))

	var u struct {
		ID       string
		UserName string
	}
	err := d.Select().From("users").One(context.Background(), &u)
	require.NoError(t, err)
	assert.Equal(t, "u1", u.ID)
	assert.Equal(t, "Alice", u.UserName)
}

func TestIntegration_OrderByRaw(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectQuery(`SELECT id FROM users ORDER BY CASE WHEN id = \$1 THEN 0 ELSE 1 END, id ASC`).
		WithArgs("u2").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u2").AddRow("u1"))

	var ids []string
	err := d.Select("id").From("users").
		OrderByRaw("CASE WHEN id = ? THEN 0 ELSE 1 END, id ASC", "u2").
		All(context.Background(), &ids)
	require.NoError(t, err)
	assert.Equal(t, []string{"u2", "u1"}, ids)
}

func TestIntegration_Migrator_Migrate(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations \(name TEXT PRIMARY KEY, batch INTEGER NOT NULL, applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP\)`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations ORDER BY name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(batch\), 0\) FROM xdb_migrations LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(0))
	mock.ExpectExec(`CREATE TABLE items \(id TEXT\)`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO xdb_migrations \(name,batch\) VALUES \(\$1,\$2\)`).
		WithArgs("001_init", 1).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`INSERT INTO xdb_migrations \(name,batch\) VALUES \(\$1,\$2\)`).
		WithArgs("002_seed", 1).
		WillReturnResult(sqlmock.NewResult(0, 1))

	m := xdb.Migrator{
		DB: d,
		Migrations: []xdb.Migration{
			{Name: "002_seed", Run: func(ctx context.Context, db *xdb.DB) error { return nil }},
			{Name: "001_init", Run: func(ctx context.Context, db *xdb.DB) error {
				_, err := db.RawExec(ctx, "CREATE TABLE items (id TEXT)")
				return err
			}},
		},
	}
	n, err := m.Migrate(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Migrator_Rollback(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations \(name TEXT PRIMARY KEY, batch INTEGER NOT NULL, applied_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP\)`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(batch\), 0\) FROM xdb_migrations LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(1))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations WHERE batch = \$1 ORDER BY name DESC`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("002_seed").AddRow("001_init"))
	mock.ExpectExec(`DELETE FROM items`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM xdb_migrations WHERE name = \$1`).WithArgs("002_seed").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`DROP TABLE items`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM xdb_migrations WHERE name = \$1`).WithArgs("001_init").
		WillReturnResult(sqlmock.NewResult(0, 1))

	m := xdb.Migrator{
		DB: d,
		Migrations: []xdb.Migration{
			{Name: "001_init", Down: func(ctx context.Context, db *xdb.DB) error {
				_, err := db.RawExec(ctx, "DROP TABLE items")
				return err
			}},
			{Name: "002_seed", Down: func(ctx context.Context, db *xdb.DB) error {
				_, err := db.RawExec(ctx, "DELETE FROM items")
				return err
			}},
		},
	}
	n, err := m.Rollback(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Migrator_Applied(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations .*`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations ORDER BY name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("001_init").AddRow("002_seed"))

	names, err := xdb.Migrator{DB: d}.Applied(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"001_init", "002_seed"}, names)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Migrator_NilRun(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations .*`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations ORDER BY name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(batch\), 0\) FROM xdb_migrations LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(0))

	n, err := xdb.Migrator{DB: d, Migrations: []xdb.Migration{{Name: "001_no_run"}}}.Migrate(ctx)
	assert.Equal(t, 0, n)
	assert.ErrorContains(t, err, "nil Run")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Migrator_RunError(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations .*`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations ORDER BY name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(batch\), 0\) FROM xdb_migrations LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(0))

	n, err := xdb.Migrator{DB: d, Migrations: []xdb.Migration{{
		Name: "001_fail",
		Run:  func(ctx context.Context, db *xdb.DB) error { return errors.New("boom") },
	}}}.Migrate(ctx)
	assert.Equal(t, 0, n)
	assert.ErrorContains(t, err, "boom")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Migrator_RollbackNilDown(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations .*`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(batch\), 0\) FROM xdb_migrations LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(1))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations WHERE batch = \$1 ORDER BY name DESC`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("001_noop"))
	mock.ExpectExec(`DELETE FROM xdb_migrations WHERE name = \$1`).WithArgs("001_noop").
		WillReturnResult(sqlmock.NewResult(0, 1))

	n, err := xdb.Migrator{DB: d, Migrations: []xdb.Migration{{Name: "001_noop"}}}.Rollback(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Migrator_RollbackMissingMigration(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations .*`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(batch\), 0\) FROM xdb_migrations LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(1))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations WHERE batch = \$1 ORDER BY name DESC`).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("999_removed"))

	n, err := xdb.Migrator{DB: d}.Rollback(ctx)
	assert.Equal(t, 0, n)
	assert.ErrorContains(t, err, "not defined")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Returning_AllAndDelete(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`INSERT INTO users \(id,name\) VALUES \(\$1,\$2\), \(\$3,\$4\) RETURNING id`).
		WithArgs("u1", "Alice", "u2", "Bob").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1").AddRow("u2"))
	var inserted []string
	err := d.Insert("users").Columns("id", "name").
		Values("u1", "Alice").Values("u2", "Bob").
		Returning("id").All(ctx, &inserted)
	require.NoError(t, err)
	assert.Equal(t, []string{"u1", "u2"}, inserted)

	mock.ExpectQuery(`UPDATE users SET name = \$1 WHERE id = \$2 RETURNING id`).
		WithArgs("Alice2", "u1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	var updated []string
	err = d.Update("users").Set("name", "Alice2").Where(xdb.Cond.Eq("id", "u1")).
		Returning("id").All(ctx, &updated)
	require.NoError(t, err)
	assert.Equal(t, []string{"u1"}, updated)

	mock.ExpectQuery(`DELETE FROM users WHERE id = \$1 RETURNING id`).
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	var deletedID string
	err = d.Delete("users").Where(xdb.Cond.Eq("id", "u1")).Returning("id").One(ctx, &deletedID)
	require.NoError(t, err)
	assert.Equal(t, "u1", deletedID)

	mock.ExpectQuery(`DELETE FROM users WHERE id = \$1 RETURNING id`).
		WithArgs("missing").
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	err = d.Delete("users").Where(xdb.Cond.Eq("id", "missing")).Returning("id").One(ctx, &deletedID)
	assert.ErrorIs(t, err, xdb.ErrNotFound)

	mock.ExpectQuery(`DELETE FROM users WHERE id = \$1 RETURNING id`).
		WithArgs("u2").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u2").AddRow("u3"))
	var deleted []string
	err = d.Delete("users").Where(xdb.Cond.Eq("id", "u2")).Returning("id").All(ctx, &deleted)
	require.NoError(t, err)
	assert.Equal(t, []string{"u2", "u3"}, deleted)
}

func TestIntegration_Truncate_Postgres(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectExec(`TRUNCATE TABLE users RESTART IDENTITY`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, d.Truncate(context.Background(), "users"))
	require.NoError(t, mock.ExpectationsWereMet())

	err := d.Truncate(context.Background(), "")
	assert.Error(t, err)
}

func TestIntegration_Truncate_MySQL(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	d := xdb.WrapWithDialect(sqlx.NewDb(sqlDB, "mysql"), xdb.MySQL())
	defer d.Close()

	mock.ExpectExec(`TRUNCATE TABLE users`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, d.Truncate(context.Background(), "users"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Truncate_SQLite(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	d := xdb.WrapWithDialect(sqlx.NewDb(sqlDB, "sqlite3"), xdb.SQLite())
	defer d.Close()

	mock.ExpectExec(`DELETE FROM users`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DELETE FROM sqlite_sequence WHERE name = \?`).
		WithArgs("users").
		WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, d.Truncate(context.Background(), "users"))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxTruncate(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	mock.ExpectBegin()
	mock.ExpectExec(`TRUNCATE TABLE users RESTART IDENTITY`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	err := d.Tx(context.Background(), func(tx *xdb.TxDB) error {
		return tx.Truncate(context.Background(), "users")
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Schema_CreatePostgres(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	create := `CREATE TABLE "users" ("id" BIGSERIAL PRIMARY KEY, "email" VARCHAR(255) NOT NULL UNIQUE)`
	index := `CREATE INDEX "users_email_index" ON "users" ("email")`
	mock.ExpectExec(regexp.QuoteMeta(create)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(regexp.QuoteMeta(index)).WillReturnResult(sqlmock.NewResult(0, 0))

	err := d.Schema().Create(ctx, "users", func(b *xdb.Blueprint) {
		b.ID()
		b.String("email").Unique().Index()
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Schema_IntrospectAndDDL(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()
	schema := d.Schema()

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM information_schema\.tables WHERE table_schema = current_schema\(\) AND table_name = \$1\)`).
		WithArgs("users").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	ok, err := schema.HasTable(ctx, "users")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM information_schema\.columns WHERE table_schema = current_schema\(\) AND table_name = \$1 AND column_name = \$2\)`).
		WithArgs("users", "email").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	ok, err = schema.HasColumn(ctx, "users", "email")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM information_schema\.columns WHERE table_schema = current_schema\(\) AND table_name = \$1 AND column_name = \$2\)`).
		WithArgs("users", "email").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM information_schema\.columns WHERE table_schema = current_schema\(\) AND table_name = \$1 AND column_name = \$2\)`).
		WithArgs("users", "missing").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	ok, err = schema.HasColumns(ctx, "users", "email", "missing")
	require.NoError(t, err)
	assert.False(t, ok)

	mock.ExpectExec(`DROP TABLE "users"`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, schema.Drop(ctx, "users"))
	mock.ExpectExec(`DROP TABLE IF EXISTS "users"`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, schema.DropIfExists(ctx, "users"))
	mock.ExpectExec(`ALTER TABLE "users" RENAME TO "accounts"`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, schema.Rename(ctx, "users", "accounts"))

	_, err = schema.HasTable(ctx, "bad-name")
	assert.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxSchema(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	create := `CREATE TABLE "logs" ("id" BIGSERIAL PRIMARY KEY)`
	mock.ExpectBegin()
	mock.ExpectExec(regexp.QuoteMeta(create)).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	err := d.Tx(ctx, func(tx *xdb.TxDB) error {
		return tx.Schema().Create(ctx, "logs", func(b *xdb.Blueprint) { b.ID() })
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_SimplePaginate(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 3 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow("1", "A").AddRow("2", "B").AddRow("3", "C"))

	res, err := xdb.SimplePaginate[User](ctx,
		d.Select("id", "name").From("users").OrderBy("id", xdb.ASC),
		xdb.Page{Number: 1, Size: 2})
	require.NoError(t, err)
	assert.Len(t, res.Items, 2)
	assert.Equal(t, 1, res.Page)
	assert.Equal(t, 2, res.PageSize)
	assert.True(t, res.HasMore)

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 3 OFFSET 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("3", "C"))
	res, err = xdb.SimplePaginate[User](ctx,
		d.Select("id", "name").From("users").OrderBy("id", xdb.ASC),
		xdb.Page{Number: 2, Size: 2})
	require.NoError(t, err)
	assert.Len(t, res.Items, 1)
	assert.False(t, res.HasMore)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_CursorPaginate(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 3`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow("1", "A").AddRow("2", "B").AddRow("3", "C"))

	first, err := xdb.CursorPaginate[User](ctx,
		d.Select("id", "name").From("users"),
		xdb.CursorOrder{Column: "id"}, 2, "")
	require.NoError(t, err)
	assert.Len(t, first.Items, 2)
	assert.Equal(t, "1", first.Items[0].ID)
	assert.True(t, first.HasMore)
	require.NotEmpty(t, first.NextCursor)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id > \$1 ORDER BY id ASC LIMIT 3`).
		WithArgs("2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("3", "C"))
	second, err := xdb.CursorPaginate[User](ctx,
		d.Select("id", "name").From("users"),
		xdb.CursorOrder{Column: "id"}, 2, first.NextCursor)
	require.NoError(t, err)
	assert.Len(t, second.Items, 1)
	assert.Equal(t, "3", second.Items[0].ID)
	assert.False(t, second.HasMore)
	assert.Empty(t, second.NextCursor)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_CursorPaginate_DescInt(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type Item struct {
		ID int `db:"id"`
	}
	mock.ExpectQuery(`SELECT id FROM items ORDER BY id DESC LIMIT 3`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(3).AddRow(2).AddRow(1))
	first, err := xdb.CursorPaginate[Item](ctx,
		d.Select("id").From("items"),
		xdb.CursorOrder{Column: "id", Dir: xdb.DESC}, 2, "")
	require.NoError(t, err)
	assert.Len(t, first.Items, 2)
	assert.True(t, first.HasMore)

	mock.ExpectQuery(`SELECT id FROM items WHERE id < \$1 ORDER BY id DESC LIMIT 3`).
		WithArgs(2).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(1))
	second, err := xdb.CursorPaginate[Item](ctx,
		d.Select("id").From("items"),
		xdb.CursorOrder{Column: "id", Dir: xdb.DESC}, 2, first.NextCursor)
	require.NoError(t, err)
	assert.Len(t, second.Items, 1)
	assert.False(t, second.HasMore)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_CursorPaginate_Errors(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	_, err := xdb.CursorPaginate[struct {
		ID string `db:"id"`
	}](ctx, d.Select("id").From("users"), xdb.CursorOrder{Column: "id"}, 0, "")
	assert.Error(t, err)
	_, err = xdb.CursorPaginate[struct {
		ID string `db:"id"`
	}](ctx, d.Select("id").From("users"), xdb.CursorOrder{}, 2, "")
	assert.Error(t, err)
	_, err = xdb.CursorPaginate[struct {
		ID string `db:"id"`
	}](ctx, d.Select("id").From("users"), xdb.CursorOrder{Column: "id", Dir: "SIDEWAYS"}, 2, "")
	assert.Error(t, err)
	_, err = xdb.CursorPaginate[struct {
		ID string `db:"id"`
	}](ctx, d.Select("id").From("users"), xdb.CursorOrder{Column: "id"}, 2, "!!!")
	assert.Error(t, err)
	_, err = xdb.CursorPaginate[struct {
		Name string `db:"name"`
	}](ctx, d.Select("name").From("users"), xdb.CursorOrder{Column: "id"}, 2, "MQ")
	assert.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_SchemaIntrospection_Postgres(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()
	schema := d.Schema()

	mock.ExpectQuery(`SELECT c\.relname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema"}).AddRow("users", "public"))
	tables, err := schema.Tables(ctx)
	require.NoError(t, err)
	require.Len(t, tables, 1)
	assert.Equal(t, "users", tables[0].Name)

	mock.ExpectQuery(`SELECT viewname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema", "definition"}).AddRow("v1", "public", "SELECT 1"))
	views, err := schema.Views(ctx)
	require.NoError(t, err)
	require.Len(t, views, 1)
	assert.Equal(t, "SELECT 1", views[0].Definition)

	mock.ExpectQuery(`SELECT t\.typname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema", "kind"}).AddRow("mood", "public", "enum"))
	types, err := schema.Types(ctx)
	require.NoError(t, err)
	require.Len(t, types, 1)
	assert.Equal(t, "enum", types[0].Kind)

	mock.ExpectQuery(`SELECT a\.attname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "type", "nullable", "default", "auto_increment", "comment"}).
			AddRow("id", "integer", false, "nextval('users_id_seq'::regclass)", true, "").
			AddRow("email", "text", true, nil, false, "user email"))
	cols, err := schema.Columns(ctx, "users")
	require.NoError(t, err)
	require.Len(t, cols, 2)
	assert.True(t, cols[0].AutoIncrement)
	assert.False(t, cols[0].Nullable)
	require.NotNil(t, cols[0].Default)
	assert.Nil(t, cols[1].Default)
	assert.Equal(t, "user email", cols[1].Comment)

	mock.ExpectQuery(`SELECT ic\.relname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "unique", "primary"}).
			AddRow("users_pkey", "id", true, true).
			AddRow("users_email_index", "email", true, false))
	indexes, err := schema.Indexes(ctx, "users")
	require.NoError(t, err)
	require.Len(t, indexes, 2)
	assert.True(t, indexes[0].Primary)
	assert.Equal(t, []string{"email"}, indexes[1].Columns)

	mock.ExpectQuery(`SELECT ic\.relname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "unique", "primary"}).
			AddRow("users_pkey", "id", true, true).
			AddRow("users_email_index", "email", true, false))
	ok, err := schema.HasUnique(ctx, "users", "email")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery(`SELECT c\.conname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "foreign_schema", "foreign_table", "foreign_columns", "on_update", "on_delete"}).
			AddRow("users_team_id_foreign", "team_id", "public", "teams", "id", "no action", "cascade"))
	fks, err := schema.ForeignKeys(ctx, "users")
	require.NoError(t, err)
	require.Len(t, fks, 1)
	assert.Equal(t, "teams", fks[0].ForeignTable)
	assert.Equal(t, "cascade", fks[0].OnDelete)

	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM information_schema\.views`).WithArgs("v1").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	ok, err = schema.HasView(ctx, "v1")
	require.NoError(t, err)
	assert.True(t, ok)

	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_SchemaDropAllAndDumpLoad(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()
	schema := d.Schema()

	mock.ExpectQuery(`SELECT c\.relname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema"}).AddRow("users", "public"))
	mock.ExpectQuery(`SELECT viewname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema", "definition"}).AddRow("v1", "public", "SELECT 1"))
	mock.ExpectExec(`DROP VIEW IF EXISTS "v1"`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`DROP TABLE IF EXISTS "users" CASCADE`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, schema.DropAllTables(ctx))

	mock.ExpectQuery(`SELECT c\.relname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema"}).AddRow("users", "public"))
	mock.ExpectQuery(`SELECT c\.conname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "foreign_schema", "foreign_table", "foreign_columns", "on_update", "on_delete"}))
	mock.ExpectQuery(`SELECT ic\.relname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "unique", "primary"}).
			AddRow("users_pkey", "id", true, true))
	mock.ExpectQuery(`SELECT a\.attname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "type", "nullable", "default", "auto_increment", "comment"}).
			AddRow("id", "integer", false, nil, true, ""))
	mock.ExpectQuery(`SELECT c\.conname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "foreign_schema", "foreign_table", "foreign_columns", "on_update", "on_delete"}))
	mock.ExpectQuery(`SELECT viewname AS name`).WillReturnRows(sqlmock.NewRows([]string{"name", "schema", "definition"}))

	dump, err := schema.Dump(ctx, true)
	require.NoError(t, err)
	assert.Contains(t, string(dump), `CREATE TABLE "users" ("id" SERIAL NOT NULL, PRIMARY KEY ("id"))`)

	mock.ExpectExec(`CREATE TABLE a \(id INTEGER\)`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`INSERT INTO a VALUES \(1\)`).WillReturnResult(sqlmock.NewResult(1, 1))
	require.NoError(t, schema.Load(ctx, []byte("CREATE TABLE a (id INTEGER);\nINSERT INTO a VALUES (1);")))

	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_ReplicationRouting(t *testing.T) {
	writerSQL, writerMock, err := sqlmock.New()
	require.NoError(t, err)
	readerSQL, readerMock, err := sqlmock.New()
	require.NoError(t, err)
	writer := sqlx.NewDb(writerSQL, "postgres")
	reader := sqlx.NewDb(readerSQL, "postgres")
	d := xdb.WrapReplicas(writer, []*sqlx.DB{reader}, xdb.Postgres())
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	readerMock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	var u User
	require.NoError(t, d.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &u))
	assert.Equal(t, "Alice", u.Name)

	readerMock.ExpectQuery(`SELECT id, name FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	var users []User
	require.NoError(t, d.RawAll(ctx, &users, "SELECT id, name FROM users"))

	writerMock.ExpectExec(`INSERT INTO users \(id,name\) VALUES \(\$1,\$2\)`).WithArgs("u2", "Bob").
		WillReturnResult(sqlmock.NewResult(0, 1))
	_, err = d.Insert("users").Columns("id", "name").Values("u2", "Bob").Exec(ctx)
	require.NoError(t, err)

	writerMock.ExpectExec(`UPDATE users SET name = \$1`).WithArgs("x").
		WillReturnResult(sqlmock.NewResult(0, 1))
	_, err = d.RawExec(ctx, "UPDATE users SET name = $1", "x")
	require.NoError(t, err)

	writerMock.ExpectQuery(`SELECT id, name FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u2", "Bob"))
	require.NoError(t, d.Writer().Select("id", "name").From("users").All(ctx, &users))

	writerMock.ExpectExec(`CREATE TABLE "logs" \("id" BIGSERIAL PRIMARY KEY\)`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, d.Schema().Create(ctx, "logs", func(b *xdb.Blueprint) { b.ID() }))

	writerMock.ExpectBegin()
	writerMock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u3").
		WillReturnResult(sqlmock.NewResult(0, 1))
	writerMock.ExpectCommit()
	require.NoError(t, d.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("users").Columns("id").Values("u3").Exec(ctx)
		return err
	}))

	require.NoError(t, writerMock.ExpectationsWereMet())
	require.NoError(t, readerMock.ExpectationsWereMet())
}

type encryptedArgMatcher struct {
	enc  xdb.Encrypter
	want string
}

func (m encryptedArgMatcher) Match(v driver.Value) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	plain, err := m.enc.DecryptString(s)
	return err == nil && plain == m.want
}

func TestIntegration_EncryptedValues(t *testing.T) {
	enc, err := xdb.NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	d, mock := newMock(t)
	d = d.WithEncrypter(enc)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`INSERT INTO vaults \(secret,codes\) VALUES \(\$1,\$2\)`).
		WithArgs(
			encryptedArgMatcher{enc: enc, want: "top"},
			encryptedArgMatcher{enc: enc, want: `["a","b"]`},
		).
		WillReturnResult(sqlmock.NewResult(1, 1))
	_, err = d.Insert("vaults").Columns("secret", "codes").
		Values(xdb.Encrypted[string]{Value: "top"}, &xdb.Encrypted[[]string]{Value: []string{"a", "b"}}).
		Exec(ctx)
	require.NoError(t, err)

	secretCipher, err := enc.EncryptString("top")
	require.NoError(t, err)
	codesCipher, err := enc.EncryptString(`["a","b"]`)
	require.NoError(t, err)
	mock.ExpectQuery(`SELECT id, secret, codes FROM vaults WHERE id = \$1`).WithArgs("v1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "secret", "codes"}).AddRow("v1", secretCipher, codesCipher))

	type vault struct {
		ID     string                   `db:"id"`
		Secret xdb.Encrypted[string]    `db:"secret"`
		Codes  *xdb.Encrypted[[]string] `db:"codes"`
	}
	var v vault
	require.NoError(t, d.Select("id", "secret", "codes").From("vaults").Where(xdb.Cond.Eq("id", "v1")).One(ctx, &v))
	assert.Equal(t, "top", v.Secret.Value)
	require.NotNil(t, v.Codes)
	assert.Equal(t, []string{"a", "b"}, v.Codes.Value)

	mock.ExpectQuery(`SELECT id, secret, codes FROM vaults WHERE id = \$1`).WithArgs("v2").
		WillReturnRows(sqlmock.NewRows([]string{"id", "secret", "codes"}).AddRow("v2", secretCipher, nil))
	var v2 vault
	require.NoError(t, d.Select("id", "secret", "codes").From("vaults").Where(xdb.Cond.Eq("id", "v2")).One(ctx, &v2))
	assert.Nil(t, v2.Codes)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_EncryptedValuesWithoutEncrypter(t *testing.T) {
	enc, err := xdb.NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	_, err = d.Insert("vaults").Columns("secret").Values(xdb.Encrypted[string]{Value: "top"}).Exec(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WithEncrypter")

	cipher, err := enc.EncryptString("top")
	require.NoError(t, err)
	mock.ExpectQuery(`SELECT secret FROM vaults`).
		WillReturnRows(sqlmock.NewRows([]string{"secret"}).AddRow(cipher))
	type vault struct {
		Secret xdb.Encrypted[string] `db:"secret"`
	}
	var v vault
	err = d.Select("secret").From("vaults").One(ctx, &v)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WithEncrypter")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_EncryptedValuesInTx(t *testing.T) {
	enc, err := xdb.NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)
	d, mock := newMock(t)
	d = d.WithEncrypter(enc)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO vaults \(secret\) VALUES \(\$1\)`).
		WithArgs(encryptedArgMatcher{enc: enc, want: "tx-secret"}).
		WillReturnResult(sqlmock.NewResult(1, 1))
	mock.ExpectCommit()
	err = d.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("vaults").Columns("secret").Values(xdb.Encrypted[string]{Value: "tx-secret"}).Exec(ctx)
		return err
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_PreparedStatements(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectPrepare(`SELECT id, name FROM users WHERE id = \$1`).
		ExpectQuery().
		WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	stmt, err := d.PrepareContext(ctx, "SELECT id, name FROM users WHERE id = $1")
	require.NoError(t, err)
	var u struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	require.NoError(t, stmt.One(ctx, &u, "u1"))
	assert.Equal(t, "Alice", u.Name)
	require.NoError(t, stmt.Close())

	mock.ExpectPrepare(`INSERT INTO users \(id,name\) VALUES \(\$1,\$2\)`).
		ExpectExec().
		WithArgs("u2", "Bob").
		WillReturnResult(sqlmock.NewResult(0, 1))
	execStmt, err := d.PrepareContext(ctx, "INSERT INTO users (id,name) VALUES ($1,$2)")
	require.NoError(t, err)
	_, err = execStmt.Exec(ctx, "u2", "Bob")
	require.NoError(t, err)
	require.NoError(t, execStmt.Close())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_PreparedStatementsInTx(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectPrepare(`INSERT INTO users \(id\) VALUES \(\$1\)`).
		ExpectExec().
		WithArgs("u1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	err := d.Tx(ctx, func(tx *xdb.TxDB) error {
		stmt, err := tx.PrepareContext(ctx, "INSERT INTO users (id) VALUES ($1)")
		if err != nil {
			return err
		}
		defer stmt.Close()
		_, err = stmt.Exec(ctx, "u1")
		return err
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_AfterCommit(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	var order []string
	mock.ExpectBegin()
	mock.ExpectCommit()
	err := d.Tx(ctx, func(tx *xdb.TxDB) error {
		tx.AfterCommit(func(context.Context) error {
			order = append(order, "first")
			return nil
		})
		tx.AfterCommit(func(context.Context) error {
			order = append(order, "second")
			return errors.New("callback failed")
		})
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"first", "second"}, order)

	called := false
	mock.ExpectBegin()
	mock.ExpectRollback()
	err = d.Tx(ctx, func(tx *xdb.TxDB) error {
		tx.AfterCommit(func(context.Context) error {
			called = true
			return nil
		})
		return errors.New("abort")
	})
	require.Error(t, err)
	assert.False(t, called)

	mock.ExpectBegin()
	mock.ExpectExec(`SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`ROLLBACK TO SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`RELEASE SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	innerCalled := false
	outerCalled := false
	err = d.Tx(ctx, func(tx *xdb.TxDB) error {
		tx.AfterCommit(func(context.Context) error { outerCalled = true; return nil })
		innerErr := tx.Tx(ctx, func(inner *xdb.TxDB) error {
			inner.AfterCommit(func(context.Context) error { innerCalled = true; return nil })
			return errors.New("abort inner")
		})
		require.Error(t, innerErr)
		return nil
	})
	require.NoError(t, err)
	assert.True(t, outerCalled)
	assert.False(t, innerCalled)

	mock.ExpectBegin()
	mock.ExpectExec(`SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`RELEASE SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	innerCalled = false
	outerCalled = false
	err = d.Tx(ctx, func(tx *xdb.TxDB) error {
		tx.AfterCommit(func(context.Context) error { outerCalled = true; return nil })
		return tx.Tx(ctx, func(inner *xdb.TxDB) error {
			inner.AfterCommit(func(context.Context) error { innerCalled = true; return nil })
			return nil
		})
	})
	require.NoError(t, err)
	assert.True(t, outerCalled)
	assert.True(t, innerCalled)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TransactionObserver(t *testing.T) {
	d, mock := newMock(t)
	var events []xdb.TransactionEvent
	d = d.WithTransactionObserver(func(ev xdb.TransactionEvent) { events = append(events, ev) })
	defer d.Close()
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(`SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`RELEASE SAVEPOINT xdb_sp_1`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()

	err := d.Tx(ctx, func(tx *xdb.TxDB) error {
		if _, err := tx.Insert("users").Columns("id").Values("u1").Exec(ctx); err != nil {
			return err
		}
		return tx.Tx(ctx, func(inner *xdb.TxDB) error { return nil })
	})
	require.NoError(t, err)
	require.Len(t, events, 4)
	assert.Equal(t, xdb.TransactionBegin, events[0].Kind)
	assert.Equal(t, 1, events[0].Depth)
	assert.Equal(t, xdb.TransactionSavepoint, events[1].Kind)
	assert.Equal(t, 2, events[1].Depth)
	assert.Equal(t, xdb.TransactionSavepointRelease, events[2].Kind)
	assert.Equal(t, xdb.TransactionCommit, events[3].Kind)
	assert.NoError(t, events[3].Err)

	mock.ExpectBegin()
	mock.ExpectRollback()
	err = d.Tx(ctx, func(tx *xdb.TxDB) error { return errors.New("nope") })
	require.Error(t, err)
	require.Len(t, events, 6)
	assert.Equal(t, xdb.TransactionRollback, events[5].Kind)
	assert.Error(t, events[5].Err)
	require.NoError(t, mock.ExpectationsWereMet())
}

type capturedSpan struct {
	noop.Span
	name   string
	attrs  []attribute.KeyValue
	kind   trace.SpanKind
	ended  bool
	code   codes.Code
	status string
	errs   []error
}

func (s *capturedSpan) End(...trace.SpanEndOption) { s.ended = true }
func (s *capturedSpan) RecordError(err error, _ ...trace.EventOption) {
	s.errs = append(s.errs, err)
}
func (s *capturedSpan) SetStatus(code codes.Code, desc string) {
	s.code = code
	s.status = desc
}
func (s *capturedSpan) IsRecording() bool { return !s.ended }

type capturedTracer struct {
	noop.Tracer
	spans []*capturedSpan
}

func (t *capturedTracer) Start(ctx context.Context, name string, opts ...trace.SpanStartOption) (context.Context, trace.Span) {
	cfg := trace.NewSpanStartConfig(opts...)
	span := &capturedSpan{name: name, attrs: cfg.Attributes(), kind: cfg.SpanKind()}
	t.spans = append(t.spans, span)
	return ctx, span
}

func spanAttr(span *capturedSpan, key string) string {
	for _, kv := range span.attrs {
		if string(kv.Key) == key {
			return kv.Value.AsString()
		}
	}
	return ""
}

func TestIntegration_Tracing(t *testing.T) {
	d, mock := newMock(t)
	tracer := &capturedTracer{}
	d = d.WithTracer(tracer)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	var u struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	require.NoError(t, d.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", "u1")).One(ctx, &u))
	require.Len(t, tracer.spans, 1)
	span := tracer.spans[0]
	assert.True(t, span.ended)
	assert.Equal(t, "db.query", span.name)
	assert.Equal(t, trace.SpanKindClient, span.kind)
	assert.Equal(t, "postgresql", spanAttr(span, "db.system.name"))
	assert.Equal(t, "SELECT", spanAttr(span, "db.operation.name"))
	assert.Equal(t, "SELECT id, name FROM users WHERE id = $1", spanAttr(span, "db.query.text"))

	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u1").
		WillReturnError(errors.New("duplicate key value violates unique constraint"))
	_, err := d.Insert("users").Columns("id").Values("u1").Exec(ctx)
	require.Error(t, err)
	require.Len(t, tracer.spans, 2)
	span = tracer.spans[1]
	assert.True(t, span.ended)
	assert.Equal(t, codes.Error, span.code)
	assert.NotEmpty(t, span.errs)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	mock.ExpectCommit()
	require.NoError(t, d.Tx(ctx, func(tx *xdb.TxDB) error {
		var ids []string
		return tx.Select("id").From("users").All(ctx, &ids)
	}))
	require.Len(t, tracer.spans, 3)
	assert.True(t, tracer.spans[2].ended)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_GenericRawSelect(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT id, name FROM users WHERE active = \$1`).WithArgs(true).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
			AddRow("u1", "Alice").AddRow("u2", "Bob"))
	users, err := xdb.Select[struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}](ctx, d, "SELECT id, name FROM users WHERE active = $1", true)
	require.NoError(t, err)
	require.Len(t, users, 2)
	assert.Equal(t, "Alice", users[0].Name)

	mock.ExpectQuery(`SELECT name FROM users WHERE id = \$1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))
	name, err := xdb.SelectOne[string](ctx, d, "SELECT name FROM users WHERE id = $1", "u1")
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	mock.ExpectQuery(`SELECT name FROM users WHERE id = \$1`).WithArgs("missing").
		WillReturnRows(sqlmock.NewRows([]string{"name"}))
	_, err = xdb.SelectOne[string](ctx, d, "SELECT name FROM users WHERE id = $1", "missing")
	assert.ErrorIs(t, err, xdb.ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_GenericRawWrapper(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type user struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	mock.ExpectQuery(`SELECT id, name FROM users WHERE active = \$1`).WithArgs(true).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	q := xdb.Raw[user](ctx, d)
	users, err := q.All("SELECT id, name FROM users WHERE active = $1", true)
	require.NoError(t, err)
	require.Len(t, users, 1)
	assert.Equal(t, "Alice", users[0].Name)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	one, err := q.One("SELECT id, name FROM users WHERE id = $1", "u1")
	require.NoError(t, err)
	assert.Equal(t, "u1", one.ID)

	mock.ExpectExec(`UPDATE users SET name = \$1`).WithArgs("x").
		WillReturnResult(sqlmock.NewResult(0, 1))
	n, err := q.Exec("UPDATE users SET name = $1", "x")
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	mock.ExpectCommit()
	err = d.Tx(ctx, func(tx *xdb.TxDB) error {
		txq := xdb.Raw[user](ctx, tx)
		rows, err := txq.All("SELECT id FROM users")
		if err != nil {
			return err
		}
		assert.Len(t, rows, 1)
		return nil
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_GenericMethods(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice").AddRow("u2", "Bob"))
	users, err := d.Select("id", "name").From("users").OrderBy("id", xdb.ASC).Get[User](ctx)
	require.NoError(t, err)
	require.Len(t, users, 2)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1 LIMIT 1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	user, err := d.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", "u1")).First[User](ctx)
	require.NoError(t, err)
	assert.Equal(t, "Alice", user.Name)

	mock.ExpectQuery(`SELECT name FROM users WHERE id = \$1 LIMIT 1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))
	name, err := d.Select().From("users").Where(xdb.Cond.Eq("id", "u1")).Value[string](ctx, "name")
	require.NoError(t, err)
	assert.Equal(t, "Alice", name)

	mock.ExpectQuery(`SELECT id, name FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	rawUsers, err := d.RawSelect[User](ctx, "SELECT id, name FROM users")
	require.NoError(t, err)
	require.Len(t, rawUsers, 1)

	mock.ExpectQuery(`SELECT name FROM users WHERE id = \$1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))
	rawName, err := d.RawSelectOne[string](ctx, "SELECT name FROM users WHERE id = $1", "u1")
	require.NoError(t, err)
	assert.Equal(t, "Alice", rawName)

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT id FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	mock.ExpectQuery(`SELECT name FROM users WHERE id = \$1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))
	mock.ExpectCommit()
	err = d.Tx(ctx, func(tx *xdb.TxDB) error {
		ids, err := tx.RawSelect[string](ctx, "SELECT id FROM users")
		if err != nil {
			return err
		}
		assert.Equal(t, []string{"u1"}, ids)
		name, err := tx.RawSelectOne[string](ctx, "SELECT name FROM users WHERE id = $1", "u1")
		if err != nil {
			return err
		}
		assert.Equal(t, "Alice", name)
		return nil
	})
	require.NoError(t, err)

	mock.ExpectPrepare(`SELECT name FROM users WHERE id = \$1`).
		ExpectQuery().WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))
	stmt, err := d.PrepareContext(ctx, "SELECT name FROM users WHERE id = $1")
	require.NoError(t, err)
	preparedName, err := stmt.First[string](ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, "Alice", preparedName)
	require.NoError(t, stmt.Close())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_GenericMethodCoverage(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1 LIMIT 2`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	sole, err := d.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", "u1")).Sole[User](ctx)
	require.NoError(t, err)
	assert.Equal(t, "Alice", sole.Name)

	mock.ExpectQuery(`SELECT name FROM users ORDER BY id ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))
	names, err := d.Select().From("users").OrderBy("id", xdb.ASC).Pluck[string](ctx, "name")
	require.NoError(t, err)
	assert.Equal(t, []string{"Alice"}, names)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \$1 LIMIT 1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	found, err := d.Select("id", "name").From("users").Find[User](ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, "u1", found.ID)

	mock.ExpectQuery(`SELECT id, name FROM users WHERE email = \$1 LIMIT 1`).WithArgs("a@x.com").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	found, err = d.Select("id", "name").From("users").FindBy[User](ctx, "email", "a@x.com")
	require.NoError(t, err)
	assert.Equal(t, "Alice", found.Name)

	for _, tc := range []struct {
		fn   string
		call func() (int, error)
	}{
		{"SUM", func() (int, error) { return d.Select().From("orders").Sum[int](ctx, "amount") }},
		{"AVG", func() (int, error) { return d.Select().From("orders").Avg[int](ctx, "amount") }},
		{"MIN", func() (int, error) { return d.Select().From("orders").Min[int](ctx, "amount") }},
		{"MAX", func() (int, error) { return d.Select().From("orders").Max[int](ctx, "amount") }},
	} {
		mock.ExpectQuery(`SELECT ` + tc.fn + `\(amount\) FROM orders`).
			WillReturnRows(sqlmock.NewRows([]string{"v"}).AddRow(10))
		v, err := tc.call()
		require.NoError(t, err)
		assert.Equal(t, 10, v)
	}

	mock.ExpectQuery(`SELECT id FROM users ORDER BY id ASC LIMIT 2 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	var chunked []string
	for rows, err := range d.Select("id").From("users").OrderBy("id", xdb.ASC).Chunk[User](ctx, 2) {
		require.NoError(t, err)
		for _, u := range rows {
			chunked = append(chunked, u.ID)
		}
	}
	assert.Equal(t, []string{"u1"}, chunked)

	mock.ExpectQuery(`SELECT id FROM users ORDER BY id ASC LIMIT 2 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	var lazy []string
	for u, err := range d.Select("id").From("users").OrderBy("id", xdb.ASC).Lazy[User](ctx, 2) {
		require.NoError(t, err)
		lazy = append(lazy, u.ID)
	}
	assert.Equal(t, []string{"u1"}, lazy)

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	var byID []string
	for rows, err := range d.Select("id", "name").From("users").ChunkByID[User](ctx, 2, "id") {
		require.NoError(t, err)
		for _, u := range rows {
			byID = append(byID, u.ID)
		}
	}
	assert.Equal(t, []string{"u1"}, byID)

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 2`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	lazyByID := 0
	for _, err := range d.Select("id", "name").From("users").LazyByID[User](ctx, 2, "id") {
		require.NoError(t, err)
		lazyByID++
	}
	assert.Equal(t, 1, lazyByID)

	mock.ExpectQuery(`SELECT id, name FROM users LIMIT 3 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice").AddRow("u2", "Bob").AddRow("u3", "Cara"))
	simple, err := d.Select("id", "name").From("users").SimplePaginate[User](ctx, xdb.Page{Number: 1, Size: 2})
	require.NoError(t, err)
	assert.True(t, simple.HasMore)

	mock.ExpectQuery(`SELECT id, name FROM users ORDER BY id ASC LIMIT 3`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice").AddRow("u2", "Bob"))
	cur, err := d.Select("id", "name").From("users").CursorPaginate[User](ctx, xdb.CursorOrder{Column: "id"}, 2, "")
	require.NoError(t, err)
	assert.False(t, cur.HasMore)

	mock.ExpectQuery(`SELECT COUNT\(\*\) OVER\(\) AS xdb_total, id, name FROM users LIMIT 2 OFFSET 0`).
		WillReturnRows(sqlmock.NewRows([]string{"xdb_total", "id", "name"}).AddRow(2, "u1", "Alice"))
	page, err := d.Select("id", "name").From("users").PaginateWithCount[User](ctx, xdb.Page{Number: 1, Size: 2})
	require.NoError(t, err)
	assert.Equal(t, 2, page.Total)

	mock.ExpectQuery(`SELECT name FROM users WHERE id = \$1`).WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Alice"))
	rawName, err := d.RawSelectOne[string](ctx, "SELECT name FROM users WHERE id = $1", "u1")
	require.NoError(t, err)
	assert.Equal(t, "Alice", rawName)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_PreparedStmtCoverage(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	mock.ExpectPrepare(`SELECT id, name FROM users WHERE id = \$1`).
		ExpectQuery().WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("u1", "Alice"))
	stmt, err := d.PrepareContext(ctx, "SELECT id, name FROM users WHERE id = $1")
	require.NoError(t, err)
	user, err := stmt.Get[User](ctx, "u1")
	require.NoError(t, err)
	assert.Equal(t, "Alice", user[0].Name)

	mock.ExpectPrepare(`SELECT id FROM users`).
		ExpectQuery().
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1").AddRow("u2"))
	allStmt, err := d.PrepareContext(ctx, "SELECT id FROM users")
	require.NoError(t, err)
	var users []User
	require.NoError(t, allStmt.All(ctx, &users))
	require.Len(t, users, 2)
	require.NoError(t, allStmt.Close())

	mock.ExpectPrepare(`SELECT id FROM users`).
		ExpectQuery().
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	rowsStmt, err := d.PrepareContext(ctx, "SELECT id FROM users")
	require.NoError(t, err)
	rows, err := rowsStmt.Queryx(ctx)
	require.NoError(t, err)
	assert.True(t, rows.Next())
	rows.Close()
	require.NoError(t, rowsStmt.Close())
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TxUpdateOrInsert(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT EXISTS \(SELECT 1 FROM users WHERE email = \$1\)`).WithArgs("a@x.com").
		WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec(`UPDATE users SET name = \$1 WHERE email = \$2`).WithArgs("Alice", "a@x.com").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	err := d.Tx(ctx, func(tx *xdb.TxDB) error {
		return tx.UpdateOrInsert(ctx, "users", map[string]any{"email": "a@x.com"}, map[string]any{"name": "Alice"})
	})
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_SchemaAlterDumpAndHasIndex(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()
	schema := d.Schema()

	mock.ExpectExec(`ALTER TABLE "users" ADD COLUMN "name" VARCHAR\(255\) NOT NULL`).
		WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, schema.Alter(ctx, "users", func(b *xdb.Blueprint) { b.String("name") }))

	mock.ExpectQuery(`SELECT ic\.relname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "unique", "primary"}).
			AddRow("users_email_index", "email", true, false))
	ok, err := schema.HasIndex(ctx, "users", "email")
	require.NoError(t, err)
	assert.True(t, ok)

	path := filepath.Join(t.TempDir(), "schema.sql")
	mock.ExpectQuery(`SELECT c\.relname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema"}).AddRow("users", "public"))
	mock.ExpectQuery(`SELECT c\.conname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "foreign_schema", "foreign_table", "foreign_columns", "on_update", "on_delete"}))
	mock.ExpectQuery(`SELECT ic\.relname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "unique", "primary"}).AddRow("users_pkey", "id", true, true))
	mock.ExpectQuery(`SELECT a\.attname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "type", "nullable", "default", "auto_increment", "comment"}).
			AddRow("id", "integer", false, "0", true, ""))
	mock.ExpectQuery(`SELECT c\.conname AS name`).WithArgs(`"users"`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "columns", "foreign_schema", "foreign_table", "foreign_columns", "on_update", "on_delete"}))
	mock.ExpectQuery(`SELECT viewname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema", "definition"}))
	require.NoError(t, d.DumpSchema(ctx, path, true))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(raw), "CREATE TABLE")

	dumpPath := filepath.Join(t.TempDir(), "load.sql")
	require.NoError(t, os.WriteFile(dumpPath, []byte("CREATE TABLE a (id INTEGER);"), 0644))
	mock.ExpectExec(`CREATE TABLE a \(id INTEGER\)`).WillReturnResult(sqlmock.NewResult(0, 0))
	require.NoError(t, d.LoadSchema(ctx, dumpPath))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_MigratorFreshCoverage(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT c\.relname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema"}))
	mock.ExpectQuery(`SELECT viewname AS name`).
		WillReturnRows(sqlmock.NewRows([]string{"name", "schema", "definition"}))
	mock.ExpectExec(`CREATE TABLE IF NOT EXISTS xdb_migrations .*`).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT name FROM xdb_migrations ORDER BY name ASC`).
		WillReturnRows(sqlmock.NewRows([]string{"name"}))
	mock.ExpectQuery(`SELECT COALESCE\(MAX\(batch\), 0\) FROM xdb_migrations LIMIT 1`).
		WillReturnRows(sqlmock.NewRows([]string{"coalesce"}).AddRow(0))
	n, err := xdb.Migrator{DB: d}.Fresh(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, n)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_TracingQueryxAndPrepare(t *testing.T) {
	d, mock := newMock(t)
	tracer := &capturedTracer{}
	d = d.WithTracer(tracer)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectPrepare(`SELECT id FROM users WHERE id = \$1`).
		ExpectQuery().WithArgs("u1").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	stmt, err := d.PrepareContext(ctx, "SELECT id FROM users WHERE id = $1")
	require.NoError(t, err)
	var id string
	require.NoError(t, stmt.One(ctx, &id, "u1"))
	require.NoError(t, stmt.Close())

	mock.ExpectQuery(`SELECT id FROM users`).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("u1"))
	require.NoError(t, d.Select("id").From("users").Each(ctx, func(r *sqlx.Rows) error {
		var rowID string
		return r.Scan(&rowID)
	}))
	require.Len(t, tracer.spans, 2)
	for _, span := range tracer.spans {
		assert.True(t, span.ended)
	}
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_Ping(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	require.NoError(t, err)
	d := xdb.Wrap(sqlx.NewDb(sqlDB, "postgres"))
	defer d.Close()

	mock.ExpectPing()
	require.NoError(t, d.Ping(context.Background()))
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_MigrateHelpersNoDSN(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()

	assert.ErrorContains(t, d.MigrateUp(nil, ""), "DSN not available")
	assert.ErrorContains(t, d.MigrateDown(nil, ""), "DSN not available")
	assert.ErrorContains(t, d.MigrateTo(nil, "", 1), "DSN not available")
	assert.ErrorContains(t, d.MigrateStep(nil, "", 1), "DSN not available")
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestIntegration_InsertBatchExec(t *testing.T) {
	d, mock := newMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\), \(\$2\)`).WithArgs("u1", "u2").
		WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec(`INSERT INTO users \(id\) VALUES \(\$1\)`).WithArgs("u3").
		WillReturnResult(sqlmock.NewResult(0, 1))
	n, err := d.Insert("users").Columns("id").
		Values("u1").Values("u2").Values("u3").
		BatchSize(2).Exec(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(3), n)
	require.NoError(t, mock.ExpectationsWereMet())
}
