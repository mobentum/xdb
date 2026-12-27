package xdb

import (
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
