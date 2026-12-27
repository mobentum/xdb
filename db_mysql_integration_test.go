//go:build integration

package xdb_test

import (
	"context"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mobentum/xdb"
)

func newMySQLMock(t *testing.T) (*xdb.DB, sqlmock.Sqlmock) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	return xdb.WrapWithDialect(sqlx.NewDb(sqlDB, "mysql"), xdb.MySQL()), mock
}

func TestMySQLIntegration_Select_QuestionPlaceholders(t *testing.T) {
	d, mock := newMySQLMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectQuery(`SELECT id, name FROM users WHERE id = \?`).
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

func TestMySQLIntegration_Insert_OnDuplicateKey(t *testing.T) {
	d, mock := newMySQLMock(t)
	defer d.Close()
	ctx := context.Background()

	mock.ExpectExec(`INSERT INTO users \(id,name\) VALUES \(\?,\?\) ON DUPLICATE KEY UPDATE name = VALUES\(name\)`).
		WithArgs("u1", "Alice").
		WillReturnResult(sqlmock.NewResult(1, 1))

	n, err := d.Insert("users").Columns("id", "name").Values("u1", "Alice").
		OnConflict("UPDATE name = VALUES(name)").
		Exec(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
}

func TestMySQLIntegration_CondILike_Rewritten(t *testing.T) {
	d, _ := newMySQLMock(t)
	defer d.Close()

	sql, args, err := d.Select("*").From("users").
		Where(xdb.Cond.ILike("name", "%John%")).
		ToSQL()
	require.NoError(t, err)
	assert.Equal(t, `SELECT * FROM users WHERE LOWER(name) LIKE LOWER(?)`, sql)
	assert.Equal(t, []any{"%john%"}, args)
}

func TestMySQLIntegration_CondSearch_Rewritten(t *testing.T) {
	d, _ := newMySQLMock(t)
	defer d.Close()

	sql, args, err := d.Select("*").From("users").
		Where(xdb.Cond.Search("JOE", "name", "email")).
		ToSQL()
	require.NoError(t, err)
	assert.Equal(t, `SELECT * FROM users WHERE (LOWER(name) LIKE LOWER(?) OR LOWER(email) LIKE LOWER(?))`, sql)
	assert.Equal(t, []any{"%joe%", "%joe%"}, args)
}

func TestMySQLIntegration_QuoteIdent(t *testing.T) {
	d, _ := newMySQLMock(t)
	defer d.Close()
	assert.Equal(t, "`users`", d.Dialect().QuoteIdent("users"))
}

func TestMySQLIntegration_InsertReturning_Unsupported(t *testing.T) {
	d, _ := newMySQLMock(t)
	defer d.Close()

	err := d.Insert("users").Columns("id", "name").Values("u1", "Alice").
		Returning("id").
		One(context.Background(), &struct {
			ID string `db:"id"`
		}{})
	assert.ErrorContains(t, err, `driver "mysql" does not support RETURNING`)
}

func TestMySQLIntegration_UpdateReturning_Unsupported(t *testing.T) {
	d, _ := newMySQLMock(t)
	defer d.Close()

	err := d.Update("users").Set("name", "Bob").
		Where(xdb.Cond.Eq("id", "u1")).
		Returning("id").
		One(context.Background(), &struct {
			ID string `db:"id"`
		}{})
	assert.ErrorContains(t, err, `driver "mysql" does not support RETURNING`)
}

func TestMySQLIntegration_DeleteReturning_Unsupported(t *testing.T) {
	d, _ := newMySQLMock(t)
	defer d.Close()

	var id string
	err := d.Delete("users").Where(xdb.Cond.Eq("id", "u1")).Returning("id").One(context.Background(), &id)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not support RETURNING")

	var ids []string
	err = d.Delete("users").Where(xdb.Cond.Eq("id", "u1")).Returning("id").All(context.Background(), &ids)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not support RETURNING")
}
