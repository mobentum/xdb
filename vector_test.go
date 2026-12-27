package xdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
