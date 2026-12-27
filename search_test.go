package xdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
