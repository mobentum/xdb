package xdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJSONPath_ToSQL_Dialects(t *testing.T) {
	tests := []struct {
		name    string
		driver  string
		pf      placeholderFormat
		want    string
		wantArg string
	}{
		{
			name:    "postgres",
			driver:  "postgres",
			pf:      dollarPlaceholder,
			want:    "SELECT * FROM users WHERE (data #>> '{user,name}') = $1",
			wantArg: "Alice",
		},
		{
			name:    "mysql",
			driver:  "mysql",
			pf:      questionPlaceholder,
			want:    "SELECT * FROM users WHERE JSON_UNQUOTE(JSON_EXTRACT(data, '$.user.name')) = ?",
			wantArg: "Alice",
		},
		{
			name:    "sqlite",
			driver:  "sqlite3",
			pf:      questionPlaceholder,
			want:    "SELECT * FROM users WHERE json_extract(data, '$.user.name') = ?",
			wantArg: "Alice",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ec := execContext{driverName: tt.driver, pf: tt.pf}
			sb := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "users"}}.
				Where(Cond.JsonPath("data", "user.name").Eq("Alice"))
			sql, args, err := sb.ToSQL()
			require.NoError(t, err)
			assert.Equal(t, tt.want, sql)
			assert.Equal(t, []any{tt.wantArg}, args)
		})
	}
}

func TestJSONPath_ArrayPathAndMethods(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder}
	sb := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "users"}}.
		Where(Cond.JsonPath("data", "$.items[0].name").Eq("x")).
		Where(Cond.JsonPath("data", "meta.tags").Like("go%")).
		Where(Cond.JsonPath("data", "meta.missing").IsNull()).
		Where(Cond.JsonPath("data", "meta.id").In(1, 2)).
		Where(Cond.Eq("active", true))
	sql, args, err := sb.ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "SELECT * FROM users WHERE (data #>> '{items,0,name}') = $1 AND (data #>> '{meta,tags}') LIKE $2 AND (data #>> '{meta,missing}') IS NULL AND (data #>> '{meta,id}') IN ($3, $4) AND active = $5", sql)
	assert.Equal(t, []any{"x", "go%", 1, 2, true}, args)
}

func TestJSONText_Select(t *testing.T) {
	tests := []struct {
		driver string
		pf     placeholderFormat
		want   string
	}{
		{"postgres", dollarPlaceholder, "SELECT (data #>> '{user,name}') AS name FROM users"},
		{"mysql", questionPlaceholder, "SELECT JSON_UNQUOTE(JSON_EXTRACT(data, '$.user.name')) AS name FROM users"},
		{"sqlite3", questionPlaceholder, "SELECT json_extract(data, '$.user.name') AS name FROM users"},
	}
	for _, tt := range tests {
		ec := execContext{driverName: tt.driver, pf: tt.pf}
		sb := SelectBuilder{ec: ec, data: selectData{
			columns: []string{JSONText("data", "user.name") + " AS name"},
			from:    "users",
		}}
		sql, _, err := sb.ToSQL()
		require.NoError(t, err)
		assert.Equal(t, tt.want, sql)
	}
}

func TestJSONPath_InvalidPath(t *testing.T) {
	ec := execContext{driverName: "postgres", pf: dollarPlaceholder}
	sb := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "users"}}.
		Where(Cond.JsonPath("data", "$.").Eq("x"))
	_, _, err := sb.ToSQL()
	assert.Error(t, err)
}

func TestJSONPath_PredicateVariants(t *testing.T) {
	ec := execContext{driverName: "sqlite3", pf: questionPlaceholder}
	preds := []Predicate{
		Cond.JsonPath("data", "a").NotEq(1),
		Cond.JsonPath("data", "a").Gt(1),
		Cond.JsonPath("data", "a").GtOrEq(1),
		Cond.JsonPath("data", "a").Lt(1),
		Cond.JsonPath("data", "a").LtOrEq(1),
		Cond.JsonPath("data", "a").IsNotNull(),
	}
	for _, p := range preds {
		sb := SelectBuilder{ec: ec, data: selectData{columns: []string{"*"}, from: "t"}}.Where(p)
		sql, _, err := sb.ToSQL()
		require.NoError(t, err)
		assert.Contains(t, sql, "json_extract(data, '$.a')")
	}
}
