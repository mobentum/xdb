package xdb

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ── eqPred edge cases ───────────────────────────────────

func TestEq_Nil_Produces_IS_NULL(t *testing.T) {
	sql, args, err := Cond.Eq("deleted_at", nil).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "deleted_at IS NULL", sql)
	assert.Empty(t, args)
}

func TestNotEq_Nil_Produces_IS_NOT_NULL(t *testing.T) {
	sql, args, err := Cond.NotEq("updated_at", nil).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "updated_at IS NOT NULL", sql)
	assert.Empty(t, args)
}

// ── In edge cases ───────────────────────────────────────

func TestIn_Empty_Produces_1eq0(t *testing.T) {
	sql, args, err := Cond.In("id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=0", sql)
	assert.Empty(t, args)
}

func TestIn_Single_Value(t *testing.T) {
	sql, args, err := Cond.In("id", 1).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "id IN (?)", sql)
	assert.Equal(t, []any{1}, args)
}

// ── And/Or edge cases ───────────────────────────────────

func TestAnd_Single_NoParentheses(t *testing.T) {
	sql, args, err := Cond.And(Cond.Eq("a", 1)).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "a = ?", sql)
	assert.Equal(t, []any{1}, args)
}

func TestAnd_Multiple_WrapsInParentheses(t *testing.T) {
	sql, args, err := Cond.And(Cond.Eq("a", 1), Cond.Eq("b", 2)).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "(a = ? AND b = ?)", sql)
	assert.Equal(t, []any{1, 2}, args)
}

func TestOr_Single_NoParentheses(t *testing.T) {
	sql, args, err := Cond.Or(Cond.Eq("a", 1)).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "a = ?", sql)
	assert.Equal(t, []any{1}, args)
}

func TestOr_Multiple_WrapsInParentheses(t *testing.T) {
	sql, args, err := Cond.Or(Cond.Eq("a", 1), Cond.Eq("b", 2)).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "(a = ? OR b = ?)", sql)
	assert.Equal(t, []any{1, 2}, args)
}

// ── Search edge cases ───────────────────────────────────

func TestSearch_SingleColumn_NoORWrapper(t *testing.T) {
	sql, args, err := Cond.Search("term", "name").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "(name ILIKE ?)", sql)
	assert.Len(t, args, 1)
	assert.Contains(t, args[0].(string), "term")
}

func TestSearch_MultiColumn_ORed(t *testing.T) {
	sql, args, err := Cond.Search("john", "name", "email").ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "OR")
	assert.Equal(t, "(name ILIKE ? OR email ILIKE ?)", sql)
	assert.Len(t, args, 2)
	assert.Contains(t, args[0].(string), "john")
	assert.Contains(t, args[1].(string), "john")
}

func TestSearch_TermLowercased(t *testing.T) {
	_, args, err := Cond.Search("JOHN", "name").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "%john%", args[0])
}

// ── Between ─────────────────────────────────────────────

func TestBetween_SQL(t *testing.T) {
	sql, args, err := Cond.Between("age", 18, 65).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "age >= ? AND age <= ?", sql)
	assert.Equal(t, []any{18, 65}, args)
}

// ── Raw ─────────────────────────────────────────────────

func TestRaw_NoArgs(t *testing.T) {
	sql, args, err := Cond.Raw("col @> ARRAY[1,2]").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "col @> ARRAY[1,2]", sql)
	assert.Empty(t, args)
}

// ── Placeholder formatting ──────────────────────────────

func TestDollarPlaceholder_Empty(t *testing.T) {
	assert.Equal(t, "", dollarPlaceholder(""))
}

func TestDollarPlaceholder_NoPlaceholders(t *testing.T) {
	assert.Equal(t, "SELECT 1", dollarPlaceholder("SELECT 1"))
}

func TestDollarPlaceholder_ReplacesInOrder(t *testing.T) {
	result := dollarPlaceholder("a = ? AND b = ? AND c = ?")
	assert.Equal(t, "a = $1 AND b = $2 AND c = $3", result)
}

func TestDollarPlaceholder_EscapesNonPlaceholder(t *testing.T) {
	result := dollarPlaceholder("col = ? AND col2 = $$")
	assert.Equal(t, "col = $1 AND col2 = $$", result)
}

func TestQuestionPlaceholder_Preserves(t *testing.T) {
	assert.Equal(t, "a = ? AND b = ?", questionPlaceholder("a = ? AND b = ?"))
}

func TestQuestionPlaceholder_Empty(t *testing.T) {
	assert.Equal(t, "", questionPlaceholder(""))
}

// ── repeated helper ─────────────────────────────────────

func TestRepeated_Zero(t *testing.T) {
	assert.Nil(t, repeated("x", 0))
}

func TestRepeated_Negative(t *testing.T) {
	assert.Nil(t, repeated("x", -1))
}

func TestRepeated_Positive(t *testing.T) {
	r := repeated(42, 3)
	assert.Equal(t, []any{42, 42, 42}, r)
}

func TestAndPred_SingleItem_NoParens(t *testing.T) {
	sql, args, err := Cond.And(Cond.Eq("a", 1)).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "a = ?", sql)
	assert.Equal(t, []any{1}, args)
}

func TestAndPred_Empty_Produces_1eq1(t *testing.T) {
	sql, args, err := Cond.And().ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=1", sql)
	assert.Empty(t, args)
}

func TestOrPred_Empty_Produces_1eq0(t *testing.T) {
	sql, args, err := Cond.Or().ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=0", sql)
	assert.Empty(t, args)
}

func TestAndPred_Error_Propagates(t *testing.T) {
	_, _, err := Cond.And(Cond.Eq("a", 1), errPredicate{}).ToSQL()
	assert.ErrorIs(t, err, assert.AnError)
}

func TestOrPred_Error_Propagates(t *testing.T) {
	_, _, err := Cond.Or(Cond.Eq("a", 1), errPredicate{}).ToSQL()
	assert.ErrorIs(t, err, assert.AnError)
}

// ── Predicate interface compliance ──────────────────────

func TestAllCondReturnTypesImplementPredicate(t *testing.T) {
	tests := []struct {
		name string
		p    Predicate
	}{
		{"Eq", Cond.Eq("a", 1)},
		{"NotEq", Cond.NotEq("a", 1)},
		{"Gt", Cond.Gt("a", 1)},
		{"Lt", Cond.Lt("a", 1)},
		{"GtOrEq", Cond.GtOrEq("a", 1)},
		{"LtOrEq", Cond.LtOrEq("a", 1)},
		{"Like", Cond.Like("a", "%x%")},
		{"ILike", Cond.ILike("a", "%x%")},
		{"IsNull", Cond.IsNull("a")},
		{"IsNotNull", Cond.IsNotNull("a")},
		{"In", Cond.In("a", 1, 2)},
		{"Between", Cond.Between("a", 1, 10)},
		{"Raw", Cond.Raw("a")},
		{"And", Cond.And(Cond.Eq("a", 1))},
		{"Or", Cond.Or(Cond.Eq("a", 1))},
		{"Search", Cond.Search("x", "a")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sql, args, err := tt.p.ToSQL()
			assert.NoError(t, err)
			assert.NotEmpty(t, sql)
			// args may be nil for IS NULL / IS NOT NULL / raw with no args
			_ = args
		})
	}
}

// ── Immutability of Predicates ──────────────────────────

func TestCondPredicates_AreImmutable(t *testing.T) {
	// Calling ToSQL on the same predicate twice should produce the same result.
	p := Cond.And(Cond.Eq("a", 1), Cond.Or(Cond.Eq("b", 2), Cond.Eq("c", 3)))
	sql1, args1, err1 := p.ToSQL()
	require.NoError(t, err1)
	sql2, args2, err2 := p.ToSQL()
	require.NoError(t, err2)
	assert.Equal(t, sql1, sql2)
	assert.Equal(t, args1, args2)
}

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

func TestCond_Eq(t *testing.T) {
	pred := Cond.Eq("id", 123)
	sql, args, err := pred.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "id")
	assert.Len(t, args, 1)
	assert.Equal(t, 123, args[0])
}

func TestCond_NotEq(t *testing.T) {
	pred := Cond.NotEq("status", "inactive")
	sql, args, err := pred.ToSQL()
	require.NoError(t, err)
	assert.True(t, strings.Contains(sql, "!=") || strings.Contains(sql, "<>"))
	assert.Len(t, args, 1)
	assert.Equal(t, "inactive", args[0])
}

func TestCond_Gt(t *testing.T) {
	sql, args, err := Cond.Gt("age", 18).ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, ">")
	assert.Equal(t, []any{18}, args)
}

func TestCond_Lt(t *testing.T) {
	sql, args, err := Cond.Lt("price", 100).ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "<")
	assert.Equal(t, []any{100}, args)
}

func TestCond_GtOrEq(t *testing.T) {
	sql, args, err := Cond.GtOrEq("score", 50).ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, ">=")
	assert.Equal(t, []any{50}, args)
}

func TestCond_LtOrEq(t *testing.T) {
	sql, args, err := Cond.LtOrEq("value", 75).ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "<=")
	assert.Equal(t, []any{75}, args)
}

func TestCond_Like(t *testing.T) {
	sql, args, err := Cond.Like("name", "%John%").ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "LIKE")
	assert.Equal(t, []any{"%John%"}, args)
}

func TestCond_ILike(t *testing.T) {
	sql, args, err := Cond.ILike("email", "%gmail%").ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "ILIKE")
	assert.Equal(t, []any{"%gmail%"}, args)
}

func TestCond_IsNull(t *testing.T) {
	sql, args, err := Cond.IsNull("deleted_at").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "deleted_at IS NULL", sql)
	assert.Empty(t, args)
}

func TestCond_IsNotNull(t *testing.T) {
	sql, args, err := Cond.IsNotNull("updated_at").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "updated_at IS NOT NULL", sql)
	assert.Empty(t, args)
}

func TestCond_In(t *testing.T) {
	sql, args, err := Cond.In("status", "active", "pending", "completed").ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "IN")
	assert.Len(t, args, 3)
}

func TestCond_In_Empty(t *testing.T) {
	sql, args, err := Cond.In("id").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=0", sql)
	assert.Empty(t, args)
}

func TestCond_Between(t *testing.T) {
	sql, args, err := Cond.Between("age", 18, 65).ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, ">=")
	assert.Contains(t, sql, "<=")
	assert.Equal(t, []any{18, 65}, args)
}

func TestCond_And(t *testing.T) {
	pred := Cond.And(Cond.Eq("status", "active"), Cond.Gt("age", 18))
	sql, args, err := pred.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "AND")
	assert.Len(t, args, 2)
}

func TestCond_And_Empty(t *testing.T) {
	sql, args, err := Cond.And().ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=1", sql)
	assert.Empty(t, args)
}

func TestCond_Or(t *testing.T) {
	pred := Cond.Or(Cond.Eq("role", "admin"), Cond.Eq("role", "moderator"))
	sql, args, err := pred.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "OR")
	assert.Len(t, args, 2)
}

func TestCond_Or_Empty(t *testing.T) {
	sql, args, err := Cond.Or().ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=0", sql)
	assert.Empty(t, args)
}

func TestCond_Search(t *testing.T) {
	pred := Cond.Search("john", "name", "email")
	sql, args, err := pred.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "ILIKE")
	assert.Len(t, args, 2)
	assert.Contains(t, args[0].(string), "john")
}

func TestCond_Search_NoColumns(t *testing.T) {
	sql, args, err := Cond.Search("term").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "1=0", sql)
	assert.Empty(t, args)
}

func TestCond_Raw(t *testing.T) {
	sql, args, err := Cond.Raw("col @> ?", `{"tag"}`).ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "@>")
	assert.Len(t, args, 1)
}

func TestCond_Nested_And_Or(t *testing.T) {
	pred := Cond.And(
		Cond.Eq("status", "active"),
		Cond.Or(Cond.Eq("role", "admin"), Cond.Eq("role", "moderator")),
	)
	sql, args, err := pred.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "AND")
	assert.Contains(t, sql, "OR")
	assert.Len(t, args, 3)
}

// ── JSONB / Array ──────────────────────────────────────

func TestCond_JsonContains(t *testing.T) {
	sql, args, err := Cond.JsonContains("metadata", `{"status":"active"}`).ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "metadata @> ?", sql)
	assert.Equal(t, []any{`{"status":"active"}`}, args)
}

func TestCond_JsonHasKey(t *testing.T) {
	sql, args, err := Cond.JsonHasKey("metadata", "description").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "jsonb_exists(metadata, ?)", sql)
	assert.Equal(t, []any{"description"}, args)
}

func TestCond_ArrayOverlaps(t *testing.T) {
	sql, args, err := Cond.ArrayOverlaps("roles", "admin", "editor").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "roles && ARRAY[?,?]", sql)
	assert.Equal(t, []any{"admin", "editor"}, args)
}

func TestCond_ArrayContains(t *testing.T) {
	sql, args, err := Cond.ArrayContains("tags", "go", "database").ToSQL()
	require.NoError(t, err)
	assert.Equal(t, "tags @> ARRAY[?,?]", sql)
	assert.Equal(t, []any{"go", "database"}, args)
}
