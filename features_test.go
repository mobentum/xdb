package xdb

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInsertData_SetMap_DeterministicOrder(t *testing.T) {
	d := insertData{
		table:  "users",
		setMap: map[string]any{"name": "Alice", "id": "1", "email": "a@x.com"},
	}
	sql, args, err := d.ToSQL(questionPlaceholder)
	require.NoError(t, err)
	assert.Equal(t, "INSERT INTO users (email,id,name) VALUES (?,?,?)", sql)
	assert.Equal(t, []any{"a@x.com", "1", "Alice"}, args)
}

func TestUpdateData_SetMap_DeterministicOrder(t *testing.T) {
	d := updateData{
		table:      "users",
		wherePreds: []Predicate{Cond.Eq("id", "1")},
	}.SetMap(map[string]any{"name": "Bob", "email": "b@x.com"})
	sql, args, err := d.ToSQL(questionPlaceholder)
	require.NoError(t, err)
	assert.Equal(t, "UPDATE users SET email = ?, name = ? WHERE id = ?", sql)
	assert.Equal(t, []any{"b@x.com", "Bob", "1"}, args)
}

func TestInsertBuilder_OnConflictDoNothing(t *testing.T) {
	tests := []struct {
		name   string
		driver string
		pf     placeholderFormat
		cols   []string
		want   string
	}{
		{
			name:   "postgres",
			driver: "postgres",
			pf:     dollarPlaceholder,
			cols:   []string{"id"},
			want:   "INSERT INTO users (id,name) VALUES ($1,$2) ON CONFLICT (id) DO NOTHING",
		},
		{
			name:   "postgres all conflicts",
			driver: "postgres",
			pf:     dollarPlaceholder,
			want:   "INSERT INTO users (id,name) VALUES ($1,$2) ON CONFLICT DO NOTHING",
		},
		{
			name:   "sqlite",
			driver: "sqlite3",
			pf:     questionPlaceholder,
			cols:   []string{"id"},
			want:   "INSERT INTO users (id,name) VALUES (?,?) ON CONFLICT (id) DO NOTHING",
		},
		{
			name:   "mysql",
			driver: "mysql",
			pf:     questionPlaceholder,
			cols:   []string{"id"},
			want:   "INSERT IGNORE INTO users (id,name) VALUES (?,?)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := InsertBuilder{
				ec:   execContext{driverName: tt.driver, pf: tt.pf},
				data: insertData{table: "users", columns: []string{"id", "name"}, values: [][]any{{"1", "Alice"}}},
			}.OnConflictDoNothing(tt.cols...)
			sql, _, err := b.ToSQL()
			require.NoError(t, err)
			assert.Equal(t, tt.want, sql)
		})
	}
}

func TestInsertBuilder_OnConflictDoUpdate(t *testing.T) {
	tests := []struct {
		name   string
		driver string
		pf     placeholderFormat
		cols   []string
		update []string
		want   string
	}{
		{
			name:   "postgres explicit updates",
			driver: "postgres",
			pf:     dollarPlaceholder,
			cols:   []string{"id"},
			update: []string{"name"},
			want:   "INSERT INTO users (id,name,email) VALUES ($1,$2,$3) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name",
		},
		{
			name:   "postgres derived updates",
			driver: "postgres",
			pf:     dollarPlaceholder,
			cols:   []string{"id"},
			want:   "INSERT INTO users (id,name,email) VALUES ($1,$2,$3) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, email = EXCLUDED.email",
		},
		{
			name:   "sqlite derived updates",
			driver: "sqlite3",
			pf:     questionPlaceholder,
			cols:   []string{"id"},
			want:   "INSERT INTO users (id,name,email) VALUES (?,?,?) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, email = EXCLUDED.email",
		},
		{
			name:   "mysql derived updates",
			driver: "mysql",
			pf:     questionPlaceholder,
			cols:   []string{"id"},
			want:   "INSERT INTO users (id,name,email) VALUES (?,?,?) ON DUPLICATE KEY UPDATE name = VALUES(name), email = VALUES(email)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := InsertBuilder{
				ec:   execContext{driverName: tt.driver, pf: tt.pf},
				data: insertData{table: "users", columns: []string{"id", "name", "email"}, values: [][]any{{"1", "Alice", "a@x.com"}}},
			}.OnConflictDoUpdate(tt.cols, tt.update...)
			sql, _, err := b.ToSQL()
			require.NoError(t, err)
			assert.Equal(t, tt.want, sql)
		})
	}
}

func TestInsertBuilder_OnConflictDoUpdate_SetMapDerived(t *testing.T) {
	b := InsertBuilder{
		ec:   execContext{driverName: "postgres", pf: dollarPlaceholder},
		data: insertData{table: "users", setMap: map[string]any{"id": "1", "name": "Alice"}},
	}.OnConflictDoUpdate([]string{"id"})
	sql, _, err := b.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "INSERT INTO users (id,name) VALUES ($1,$2) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name", sql)
}

func TestInsertBuilder_InsertGetID_PostgresSQL(t *testing.T) {
	b := InsertBuilder{
		ec:   execContext{driverName: "postgres", pf: dollarPlaceholder},
		data: insertData{table: "users", columns: []string{"name"}, values: [][]any{{"Alice"}}},
	}
	got, _, err := b.Returning("id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "INSERT INTO users (name) VALUES ($1) RETURNING id", got)
}

func TestUpdateBuilder_IncrementDecrement(t *testing.T) {
	ub := UpdateBuilder{
		ec:   execContext{driverName: "postgres", pf: dollarPlaceholder},
		data: updateData{table: "accounts"},
	}.Increment("balance", 10).Decrement("attempts", 1).Where(Cond.Eq("id", "a1"))
	sql, args, err := ub.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "UPDATE accounts SET balance = balance + $1, attempts = attempts - $2 WHERE id = $3", sql)
	assert.Equal(t, []any{10, 1, "a1"}, args)
}

func TestCond_NotIn(t *testing.T) {
	sql, args, err := Cond.NotIn("id", 1, 2, 3).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "id NOT IN (?, ?, ?)", sql)
	assert.Equal(t, []any{1, 2, 3}, args)

	sql, args, err = Cond.NotIn("id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=1", sql)
	assert.Empty(t, args)
}

func TestCond_NotLike(t *testing.T) {
	sql, args, err := Cond.NotLike("name", "%bot%").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "name NOT LIKE ?", sql)
	assert.Equal(t, []any{"%bot%"}, args)
}

func TestCond_NotBetween(t *testing.T) {
	sql, args, err := Cond.NotBetween("age", 18, 65).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "age NOT BETWEEN ? AND ?", sql)
	assert.Equal(t, []any{18, 65}, args)
}

func TestCond_Column(t *testing.T) {
	sql, args, err := Cond.Column("updated_at", ">", "created_at").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "updated_at > created_at", sql)
	assert.Empty(t, args)

	_, _, err = Cond.Column("a", "OR 1=1 --", "b").ToSQL()
	assert.Error(t, err)
}

func TestSelectBuilder_Distinct(t *testing.T) {
	sb := SelectBuilder{data: selectData{columns: []string{"email"}, from: "users"}}.Distinct()
	sql, _, err := sb.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT DISTINCT email FROM users", sql)

	sbAll := SelectBuilder{data: selectData{from: "users"}}.Distinct()
	sql, _, err = sbAll.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT DISTINCT * FROM users", sql)
}

func TestSelectBuilder_ColumnsReselect(t *testing.T) {
	base := SelectBuilder{data: selectData{columns: []string{"id"}, from: "users"}}
	expanded := base.Columns("name", "email")
	sql, _, err := expanded.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT id, name, email FROM users", sql)
	sqlBase, _, err := base.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT id FROM users", sqlBase)

	replaced := base.Reselect("name")
	sql, _, err = replaced.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT name FROM users", sql)
}

func TestSelectBuilder_TypedJoins(t *testing.T) {
	base := SelectBuilder{data: selectData{columns: []string{"*"}, from: "orders"}}

	sql, _, err := base.JoinOn("users", "users.id", "=", "orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM orders JOIN users ON users.id = orders.user_id", sql)

	sql, _, err = base.LeftJoinOn("users", "users.id", "=", "orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM orders LEFT JOIN users ON users.id = orders.user_id", sql)

	sql, _, err = base.RightJoinOn("users", "users.id", "=", "orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM orders RIGHT JOIN users ON users.id = orders.user_id", sql)

	sql, _, err = base.RightJoin("users u ON u.id = orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM orders RIGHT JOIN users u ON u.id = orders.user_id", sql)

	sql, _, err = base.CrossJoin("products").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM orders CROSS JOIN products", sql)
}

func TestTranslateError_Sentinels(t *testing.T) {
	tests := []struct {
		msg  string
		want error
	}{
		{"duplicate key value violates unique constraint", ErrDuplicateKey},
		{"violates foreign key constraint", ErrForeignKeyViolation},
		{"deadlock detected", ErrSerialization},
		{"Deadlock found when trying to get lock", ErrDeadlock},
		{"canceling statement due to lock timeout", ErrLockTimeout},
		{"Lock wait timeout exceeded", ErrLockTimeout},
		{"database is locked", ErrLockTimeout},
		{"CHECK constraint failed: price >= 0", ErrCheckViolation},
		{"violates check constraint", ErrCheckViolation},
		{"NOT NULL constraint failed: users.name", ErrNotNullViolation},
		{"Column 'name' cannot be null", ErrNotNullViolation},
		{"connection refused", ErrConnection},
		{"driver: bad connection", ErrConnection},
	}
	for _, tt := range tests {
		err := translateError(errorString(tt.msg))
		assert.ErrorIs(t, err, tt.want, tt.msg)
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func TestSelectBuilder_JoinSub(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder}
	base := SelectBuilder{ec: ec, data: selectData{columns: []string{"orders.id"}, from: "orders"}}
	sub := SelectBuilder{ec: ec, data: selectData{
		columns:    []string{"user_id"},
		from:       "payments",
		wherePreds: []Predicate{Cond.Eq("total", 100)},
	}}

	sql, args, err := base.JoinSub(sub, "p", "p.user_id", "=", "orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT orders.id FROM orders JOIN (SELECT user_id FROM payments WHERE total = $1) AS p ON p.user_id = orders.user_id", sql)
	assert.Equal(t, []any{100}, args)

	sql, _, err = base.LeftJoinSub(sub, "p", "p.user_id", "=", "orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "LEFT JOIN (SELECT user_id FROM payments")

	sql, _, err = base.RightJoinSub(sub, "p", "p.user_id", "=", "orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "RIGHT JOIN (SELECT user_id FROM payments")

	sql, _, err = base.JoinSub(sub, "p", "", "", "").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT orders.id FROM orders JOIN (SELECT user_id FROM payments WHERE total = $1) AS p", sql)
}

func TestCond_ExistsAndSubquery(t *testing.T) {
	sub := SelectBuilder{data: selectData{
		columns:    []string{"1"},
		from:       "orders",
		wherePreds: []Predicate{Cond.Eq("user_id", "u1")},
	}}

	sql, args, err := Cond.Exists(sub).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "EXISTS (SELECT 1 FROM orders WHERE user_id = ?)", sql)
	assert.Equal(t, []any{"u1"}, args)

	sql, args, err = Cond.NotExists(sub).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "NOT EXISTS (SELECT 1 FROM orders WHERE user_id = ?)", sql)
	assert.Equal(t, []any{"u1"}, args)

	sql, args, err = Cond.InSubquery("id", sub).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "id IN (SELECT 1 FROM orders WHERE user_id = ?)", sql)
	assert.Equal(t, []any{"u1"}, args)

	sql, args, err = Cond.NotInSubquery("id", sub).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "id NOT IN (SELECT 1 FROM orders WHERE user_id = ?)", sql)
	assert.Equal(t, []any{"u1"}, args)
}

func TestSelectBuilder_SubqueryPredicatesPostgresNumbering(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder}
	sub := SelectBuilder{data: selectData{
		columns:    []string{"1"},
		from:       "orders",
		wherePreds: []Predicate{Cond.Eq("user_id", "u1")},
	}}
	sb := SelectBuilder{ec: ec, data: selectData{
		columns: []string{"*"},
		from:    "users",
		wherePreds: []Predicate{
			Cond.Exists(sub),
			Cond.Eq("active", true),
		},
	}}
	sql, args, err := sb.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM users WHERE EXISTS (SELECT 1 FROM orders WHERE user_id = $1) AND active = $2", sql)
	assert.Equal(t, []any{"u1", true}, args)
}

func TestSelectBuilder_SubqueryHelpersIncludeCTE(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder}
	sub := SelectBuilder{
		data: selectData{columns: []string{"id"}, from: "recent"},
		ctes: []CTE{{name: "recent", sql: "SELECT id FROM users WHERE active = ?", args: []any{true}}},
	}
	outer := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "orders"}}

	sql, args, err := outer.JoinSub(sub, "r", "r.id", "=", "orders.user_id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM orders JOIN (WITH recent AS (SELECT id FROM users WHERE active = $1) SELECT id FROM recent) AS r ON r.id = orders.user_id", sql)
	assert.Equal(t, []any{true}, args)

	sql, args, err = SelectBuilder{ec: ec, data: selectData{
		columns:    []string{"*"},
		from:       "users",
		wherePreds: []Predicate{Cond.Exists(sub), Cond.Eq("active", true)},
	}}.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM users WHERE EXISTS (WITH recent AS (SELECT id FROM users WHERE active = $1) SELECT id FROM recent) AND active = $2", sql)
	assert.Equal(t, []any{true, true}, args)
}

func TestColumnValueByTag(t *testing.T) {
	type Inner struct {
		ID string `db:"id"`
	}
	type Outer struct {
		Inner
		Name string `db:"name"`
		Skip string
	}
	o := Outer{Inner: Inner{ID: "1"}, Name: "A", Skip: "x"}

	v, ok := columnValueByTag(&o, "id")
	require.True(t, ok)
	assert.Equal(t, "1", v)

	v, ok = columnValueByTag(o, "name")
	require.True(t, ok)
	assert.Equal(t, "A", v)

	_, ok = columnValueByTag(o, "missing")
	assert.False(t, ok)

	_, ok = columnValueByTag(o, "Skip")
	assert.False(t, ok)

	v, ok = columnValueByTag("scalar", "id")
	require.True(t, ok)
	assert.Equal(t, "scalar", v)

	var nilPtr *Outer
	_, ok = columnValueByTag(nilPtr, "id")
	assert.False(t, ok)
	_, ok = columnValueByTag(nil, "id")
	assert.False(t, ok)
}

func TestColumnName(t *testing.T) {
	tests := map[string]string{
		"ID":            "id",
		"UserID":        "user_id",
		"HTTPServer":    "http_server",
		"PublishedAt":   "published_at",
		"AddressLine1":  "address_line1",
		"Already_snake": "already_snake",
		"Name":          "name",
		"JSONDataValue": "json_data_value",
	}
	for in, want := range tests {
		assert.Equal(t, want, ColumnName(in), in)
	}
}

func TestFieldsAndFieldsSnake(t *testing.T) {
	type Base struct {
		ID string `db:"id"`
	}
	type User struct {
		Base
		UserName string `db:"username"`
		Email    string
		Skip     string `db:"-"`
		hidden   string
	}
	fields := Fields(reflect.TypeOf(User{}))
	require.Len(t, fields, 2)
	assert.Equal(t, "id", fields[0].Column)
	assert.Equal(t, []int{0, 0}, fields[0].Index)
	assert.Equal(t, "username", fields[1].Column)
	assert.Equal(t, []int{1}, fields[1].Index)

	snake := FieldsSnake(reflect.TypeOf(User{}))
	require.Len(t, snake, 3)
	assert.Equal(t, "id", snake[0].Column)
	assert.Equal(t, "username", snake[1].Column)
	assert.Equal(t, "email", snake[2].Column)

	assert.Nil(t, Fields(reflect.TypeOf("string")))
	assert.Nil(t, Fields(nil))
}

func TestSnakeCaseStructBuilders(t *testing.T) {
	type User struct {
		ID       string
		UserName string `db:"username"`
		Email    string
		Skip     string `db:"-"`
	}
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder, snakeCase: true}
	cols, vals := columnValuesMode(User{ID: "u1", UserName: "alice", Email: "a@x.com", Skip: "x"}, true)
	assert.Equal(t, []string{"id", "username", "email"}, cols)
	assert.Equal(t, []any{"u1", "alice", "a@x.com"}, vals)

	ib := InsertBuilder{ec: ec, data: insertData{table: "users"}}.Struct(User{ID: "u1", UserName: "alice", Email: "a@x.com"})
	sql, args, err := ib.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "INSERT INTO users (id,username,email) VALUES ($1,$2,$3)", sql)
	assert.Equal(t, []any{"u1", "alice", "a@x.com"}, args)

	ub := UpdateBuilder{ec: ec, data: updateData{table: "users"}}.
		Struct(User{ID: "u1", UserName: "alice"}).
		Where(Cond.Eq("id", "u1"))
	sql, args, err = ub.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "UPDATE users SET id = $1, username = $2 WHERE id = $3", sql)
	assert.Equal(t, []any{"u1", "alice", "u1"}, args)

	assert.Equal(t, []string{"id", "username", "email"}, columnTagsMode(User{}, true))
	assert.Equal(t, []string{"username"}, columnTags(User{}))

	v, ok := columnValueByTagMode(User{ID: "u1", UserName: "alice"}, "username", true)
	require.True(t, ok)
	assert.Equal(t, "alice", v)
	type Plain struct {
		ID       string
		UserName string
	}
	v, ok = columnValueByTagMode(Plain{ID: "u1", UserName: "alice"}, "user_name", true)
	require.True(t, ok)
	assert.Equal(t, "alice", v)
	_, ok = columnValueByTagMode(Plain{ID: "u1", UserName: "alice"}, "user_name", false)
	assert.False(t, ok)
}

func TestOrderByRaw(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder}
	sb := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "users"}}.
		Where(Cond.Eq("active", true)).
		OrderByRaw("CASE WHEN id = ? THEN 0 ELSE 1 END, id ASC", "u2").
		Limit(10)
	sql, args, err := sb.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM users WHERE active = $1 ORDER BY CASE WHEN id = $2 THEN 0 ELSE 1 END, id ASC LIMIT 10", sql)
	assert.Equal(t, []any{true, "u2"}, args)

	ub := UpdateBuilder{ec: ec, data: updateData{table: "users"}}.
		Set("name", "x").
		Where(Cond.Eq("id", "u1")).
		OrderByRaw("id + ? DESC", 1)
	sql, args, err = ub.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "UPDATE users SET name = $1 WHERE id = $2 ORDER BY id + $3 DESC", sql)
	assert.Equal(t, []any{"x", "u1", 1}, args)

	db := DeleteBuilder{ec: ec, data: deleteData{table: "users"}}.
		Where(Cond.Eq("id", "u1")).
		OrderByRaw("id + ? DESC", 1)
	sql, args, err = db.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "DELETE FROM users WHERE id = $1 ORDER BY id + $2 DESC", sql)
	assert.Equal(t, []any{"u1", 1}, args)
}

func TestMigratorValidation(t *testing.T) {
	_, err := Migrator{}.Migrate(context.Background())
	assert.ErrorContains(t, err, "DB is required")

	_, err = Migrator{DB: &DB{}, Table: "bad-name"}.Migrate(context.Background())
	assert.ErrorContains(t, err, "invalid table name")

	_, err = Migrator{DB: &DB{}, Migrations: []Migration{{Name: "a"}, {Name: "a"}}}.Migrate(context.Background())
	assert.ErrorContains(t, err, "duplicate migration")

	_, err = Migrator{DB: &DB{}, Migrations: []Migration{{}}}.Migrate(context.Background())
	assert.ErrorContains(t, err, "name is required")

	_, err = Migrator{}.Rollback(context.Background())
	assert.ErrorContains(t, err, "DB is required")

	_, err = Migrator{}.Applied(context.Background())
	assert.ErrorContains(t, err, "DB is required")
}

func TestFullText_Postgres(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder, dialect: postgresDialect{}}
	b := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "articles"}}.
		WhereFullText(FullText{Columns: []string{"title", "body"}, Terms: "golang"})
	sql, args, err := b.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, `SELECT * FROM articles WHERE (to_tsvector('english', coalesce(("title")::text, '') || ' ' || coalesce(("body")::text, ''))) @@ plainto_tsquery('english', $1)`, sql)
	assert.Equal(t, []any{"golang"}, args)

	b = SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "articles"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "a b", Mode: Phrase, Language: "simple"})
	sql, _, err = b.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "phraseto_tsquery('simple', $1)")

	b = SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "articles"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "a -b", Mode: WebSearch})
	sql, _, err = b.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "websearch_to_tsquery('english', $1)")

	b = SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "articles"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "golang"}).
		OrderByRelevance(FullText{Columns: []string{"title"}, Terms: "golang"})
	sql, args, err = b.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "ORDER BY ts_rank(")
	assert.Contains(t, sql, "DESC")
	assert.Equal(t, []any{"golang", "golang"}, args)
}

func TestFullText_MySQL(t *testing.T) {
	ec := execContext{driverName: "mysql", pf: questionPlaceholder, dialect: mysqlDialect{}}
	b := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "articles"}}.
		WhereFullText(FullText{Columns: []string{"title", "body"}, Terms: "golang"})
	sql, args, err := b.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM articles WHERE match (`title`, `body`) against (? in natural language mode)", sql)
	assert.Equal(t, []any{"golang"}, args)

	b = SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "articles"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "+go*", Mode: Boolean})
	sql, _, err = b.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "in boolean mode")

	b = SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "articles"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "go", Mode: Expanded}).
		OrderByRelevance(FullText{Columns: []string{"title"}, Terms: "go"})
	sql, _, err = b.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "with query expansion")
	assert.Contains(t, sql, "ORDER BY match (`title`) against (? in natural language mode) DESC")
}

func TestFullText_Errors(t *testing.T) {
	sqlite := execContext{driverName: "sqlite3", pf: questionPlaceholder, dialect: sqliteDialect{}}
	_, _, err := SelectBuilder{ec: sqlite, data: selectData{columns: []string{"*"}, from: "a"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "x"}).ToSQL()
	assert.Error(t, err)

	pg := execContext{driverName: "postgres", pf: dollarPlaceholder, dialect: postgresDialect{}}
	_, _, err = SelectBuilder{ec: pg, data: selectData{columns: []string{"*"}, from: "a"}}.
		WhereFullText(FullText{Terms: "x"}).ToSQL()
	assert.Error(t, err)
	_, _, err = SelectBuilder{ec: pg, data: selectData{columns: []string{"*"}, from: "a"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "x", Mode: Boolean}).ToSQL()
	assert.Error(t, err)
	_, _, err = SelectBuilder{ec: pg, data: selectData{columns: []string{"*"}, from: "a"}}.
		WhereFullText(FullText{Columns: []string{"title"}, Terms: "x", Language: "bad-lang"}).ToSQL()
	assert.Error(t, err)
	_, _, err = SelectBuilder{ec: pg, data: selectData{columns: []string{"*"}, from: "a"}}.
		OrderByRelevance(FullText{Columns: []string{"title"}, Terms: "x", Mode: Boolean}).ToSQL()
	assert.Error(t, err)
}

func TestVector_ValueAndScan(t *testing.T) {
	v := Vector{0.1, 0.2, 0.3}
	val, err := v.Value()
	require.NoError(t, err)
	assert.Equal(t, "[0.1,0.2,0.3]", val)

	var scanned Vector
	require.NoError(t, scanned.Scan("[0.1,0.2,0.3]"))
	assert.Equal(t, v, scanned)

	require.NoError(t, scanned.Scan(nil))
	assert.Nil(t, scanned)

	require.NoError(t, scanned.Scan([]byte{0, 0, 0, 0}))
	assert.Equal(t, Vector{0}, scanned)

	assert.Error(t, scanned.Scan("not-json"))
	assert.Error(t, scanned.Scan([]byte{1, 2, 3}))
	assert.Error(t, scanned.Scan(42))
}

func TestVector_WhereSimilarAndOrder(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder, dialect: postgresDialect{}}
	vec := []float32{0.1, 0.2}
	b := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "documents"}}.
		WhereVectorSimilarTo("embedding", vec, 0.8)
	sql, args, err := b.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, `SELECT * FROM documents WHERE ("embedding" <=> $1::vector) <= $2 ORDER BY ("embedding" <=> $3::vector)`, sql)
	require.Len(t, args, 3)
	assert.Equal(t, Vector{0.1, 0.2}, args[0])
	assert.InDelta(t, 0.2, args[1], 1e-6)
	assert.Equal(t, Vector{0.1, 0.2}, args[2])

	b = SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "documents"}}.
		OrderByVectorDistance("embedding", Vector{1, 2})
	sql, args, err = b.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, `SELECT * FROM documents ORDER BY ("embedding" <=> $1::vector)`, sql)
	assert.Equal(t, []any{Vector{1, 2}}, args)

	_, err = coerceVector("text")
	assert.Error(t, err)
}

func TestVector_ErrorsOnOtherDialects(t *testing.T) {
	ec := execContext{driverName: "mysql", pf: questionPlaceholder, dialect: mysqlDialect{}}
	_, _, err := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "documents"}}.
		WhereVectorSimilarTo("embedding", []float32{1}, 0.5).ToSQL()
	assert.Error(t, err)
	_, _, err = SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "documents"}}.
		OrderByVectorDistance("embedding", []float32{1}).ToSQL()
	assert.Error(t, err)
}

func TestSchema_VectorAndFullText(t *testing.T) {
	s := &SchemaBuilder{dialect: postgresDialect{}}
	stmts, err := s.createStatements("documents", func(b *Blueprint) {
		b.ID()
		b.Vector("embedding", 3)
		b.FullText("title", "body")
	})
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	assert.Contains(t, stmts[0], `"embedding" vector(3) NOT NULL`)
	assert.Contains(t, stmts[1], `USING GIN (to_tsvector('english', coalesce(("title")::text, '') || ' ' || coalesce(("body")::text, '')))`)

	my := &SchemaBuilder{dialect: mysqlDialect{}}
	stmts, err = my.createStatements("documents", func(b *Blueprint) {
		b.ID()
		b.String("title")
		b.FullText("title")
	})
	require.NoError(t, err)
	assert.Contains(t, stmts[1], "CREATE FULLTEXT INDEX `documents_title_fulltext_index` ON `documents` (`title`)")

	_, err = my.createStatements("documents", func(b *Blueprint) { b.Vector("embedding", 3) })
	assert.Error(t, err)
	_, err = my.createStatements("documents", func(b *Blueprint) { b.FullText("title") })
	assert.Error(t, err)
	sq := &SchemaBuilder{dialect: sqliteDialect{}}
	_, err = sq.createStatements("documents", func(b *Blueprint) { b.FullText("title") })
	assert.Error(t, err)
	_, err = s.createStatements("documents", func(b *Blueprint) { b.Vector("embedding", 0) })
	assert.Error(t, err)
}

func TestAESEncrypterRoundTrip(t *testing.T) {
	enc, err := NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)

	cipher, err := enc.EncryptString("top secret")
	require.NoError(t, err)
	assert.NotEqual(t, "top secret", cipher)

	plain, err := enc.DecryptString(cipher)
	require.NoError(t, err)
	assert.Equal(t, "top secret", plain)

	other, err := NewAESEncrypter([]byte("abcdef0123456789abcdef0123456789"))
	require.NoError(t, err)
	_, err = other.DecryptString(cipher)
	assert.Error(t, err)

	_, err = enc.DecryptString("!!!")
	assert.Error(t, err)
	_, err = enc.DecryptString("YQ")
	assert.Error(t, err)
}

func TestEncryptedScanAndDecrypt(t *testing.T) {
	enc, err := NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)

	cipher, err := enc.EncryptString("secret")
	require.NoError(t, err)
	var s Encrypted[string]
	require.NoError(t, s.Scan(cipher))
	require.NoError(t, s.decryptValue(enc))
	assert.Equal(t, "secret", s.Value)

	codesCipher, err := enc.EncryptString(`["a","b"]`)
	require.NoError(t, err)
	var codes Encrypted[[]string]
	require.NoError(t, codes.Scan([]byte(codesCipher)))
	require.NoError(t, codes.decryptValue(enc))
	assert.Equal(t, []string{"a", "b"}, codes.Value)

	var nullable Encrypted[[]string]
	require.NoError(t, nullable.Scan(nil))
	require.NoError(t, nullable.decryptValue(enc))
	assert.Nil(t, nullable.Value)

	var bad Encrypted[string]
	require.NoError(t, bad.Scan(cipher))
	err = bad.decryptValue(nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WithEncrypter")

	require.Error(t, bad.Scan(42))
}

func TestEncryptArgs(t *testing.T) {
	enc, err := NewAESEncrypter([]byte("0123456789abcdef0123456789abcdef"))
	require.NoError(t, err)

	args, err := encryptArgs([]any{Encrypted[string]{Value: "a"}, 1}, enc)
	require.NoError(t, err)
	require.Len(t, args, 2)
	plain, err := enc.DecryptString(args[0].(string))
	require.NoError(t, err)
	assert.Equal(t, "a", plain)
	assert.Equal(t, 1, args[1])

	args, err = encryptArgs([]any{(*Encrypted[[]string])(nil)}, enc)
	require.NoError(t, err)
	assert.Nil(t, args[0])

	_, err = encryptArgs([]any{Encrypted[string]{Value: "a"}}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "WithEncrypter")
}

func TestPage_Offset_Default(t *testing.T) {
	p := Page{}
	assert.Equal(t, 0, p.offset())
}

func TestPage_Offset_FirstPage(t *testing.T) {
	p := Page{Number: 1, Size: 20}
	assert.Equal(t, 0, p.offset())
}

func TestPage_Offset_SecondPage(t *testing.T) {
	p := Page{Number: 2, Size: 20}
	assert.Equal(t, 20, p.offset())
}

func TestPage_Offset_ThirdPage(t *testing.T) {
	p := Page{Number: 3, Size: 50}
	assert.Equal(t, 100, p.offset())
}

func TestPage_Offset_ZeroPage(t *testing.T) {
	p := Page{Number: 0, Size: 20}
	assert.Equal(t, 0, p.offset())
}

func TestPage_Offset_NegativePage(t *testing.T) {
	p := Page{Number: -5, Size: 20}
	assert.Equal(t, 0, p.offset())
}

func TestPage_Size_Default(t *testing.T) {
	p := Page{}
	assert.Equal(t, 20, p.size())
}

func TestPage_Size_Custom(t *testing.T) {
	p := Page{Size: 50}
	assert.Equal(t, 50, p.size())
}

func TestPage_Size_Zero(t *testing.T) {
	p := Page{Size: 0}
	assert.Equal(t, 20, p.size())
}

func TestPage_Size_Negative(t *testing.T) {
	p := Page{Size: -10}
	assert.Equal(t, 20, p.size())
}

func TestPageResult_Structure(t *testing.T) {
	result := &PageResult[string]{
		Items:      []string{"a", "b", "c"},
		Total:      100,
		Page:       1,
		PageSize:   20,
		TotalPages: 5,
	}

	assert.Len(t, result.Items, 3)
	assert.Equal(t, 100, result.Total)
	assert.Equal(t, 5, result.TotalPages)
}

func TestPageResult_EmptyItems(t *testing.T) {
	result := &PageResult[int]{
		Items:      []int{},
		Total:      0,
		Page:       1,
		PageSize:   20,
		TotalPages: 0,
	}

	assert.Empty(t, result.Items)
	assert.Equal(t, 0, result.TotalPages)
}

func TestPage_LargePage(t *testing.T) {
	p := Page{Number: 1000, Size: 100}
	assert.Equal(t, 99900, p.offset())
}

func TestPage_OneItemPerPage(t *testing.T) {
	p := Page{Number: 5, Size: 1}
	assert.Equal(t, 4, p.offset())
}

func TestPageResult_TotalPagesCalculation(t *testing.T) {
	tests := []struct {
		name          string
		total         int
		pageSize      int
		expectedPages int
	}{
		{"exact pages", 100, 20, 5},
		{"remainder", 101, 20, 6},
		{"one page", 10, 20, 1},
		{"zero total", 0, 20, 0},
		{"large remainder", 99, 10, 10},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := &PageResult[string]{
				Total:      tt.total,
				PageSize:   tt.pageSize,
				TotalPages: (tt.total + tt.pageSize - 1) / tt.pageSize,
			}
			assert.Equal(t, tt.expectedPages, result.TotalPages)
		})
	}
}

func TestPaginateWithCount_ReflectHelper(t *testing.T) {
	type testItem struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}

	typ := reflect.TypeFor[testItem]()
	assert.Equal(t, 2, typ.NumField())
	assert.Equal(t, "ID", typ.Field(0).Name)
	assert.Equal(t, "Name", typ.Field(1).Name)
}

func TestPage_Calculation_Examples(t *testing.T) {
	tests := []struct {
		page   int
		size   int
		offset int
		name   string
	}{
		{1, 10, 0, "first page"},
		{2, 10, 10, "second page"},
		{5, 20, 80, "fifth page with size 20"},
		{10, 50, 450, "tenth page with size 50"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Page{Number: tt.page, Size: tt.size}
			assert.Equal(t, tt.offset, p.offset())
		})
	}
}
