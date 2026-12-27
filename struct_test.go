package xdb

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type structBasic struct {
	ID    string `db:"id"`
	Name  string `db:"name"`
	Email string `db:"email"`
}

type structWithUntagged struct {
	ID    string `db:"id"`
	Name  string `db:"name"`
	Extra string // no db tag
}

type structWithSkip struct {
	ID   string `db:"id"`
	Name string `db:"-"`
}

type structWithEmbedded struct {
	structBasic
	Role string `db:"role"`
}

type structWithUnexported struct {
	ID   string `db:"id"`
	name string // unexported
}

type structWithNull struct {
	ID    string         `db:"id"`
	Email sql.NullString `db:"email"`
}

func TestColumnTags_Basic(t *testing.T) {
	cols := columnTags(structBasic{})
	assert.Equal(t, []string{"id", "name", "email"}, cols)
}

func TestColumnTags_Pointer(t *testing.T) {
	cols := columnTags(&structBasic{})
	assert.Equal(t, []string{"id", "name", "email"}, cols)
}

func TestColumnTags_Untagged(t *testing.T) {
	cols := columnTags(structWithUntagged{})
	assert.Equal(t, []string{"id", "name"}, cols)
}

func TestColumnTags_Skip(t *testing.T) {
	cols := columnTags(structWithSkip{})
	assert.Equal(t, []string{"id"}, cols)
}

func TestColumnTags_Embedded(t *testing.T) {
	cols := columnTags(structWithEmbedded{})
	assert.Equal(t, []string{"id", "name", "email", "role"}, cols)
}

func TestColumnTags_Unexported(t *testing.T) {
	cols := columnTags(structWithUnexported{})
	assert.Equal(t, []string{"id"}, cols)
}

func TestColumnTags_NullScanner(t *testing.T) {
	cols := columnTags(structWithNull{})
	assert.Equal(t, []string{"id", "email"}, cols)
}

func TestColumnTags_NonStruct(t *testing.T) {
	assert.Nil(t, columnTags("not a struct"))
	assert.Nil(t, columnTags(42))
	assert.Nil(t, columnTags(nil))
}

func TestColumnValues_Basic(t *testing.T) {
	v := structBasic{ID: "u1", Name: "Alice", Email: "a@x.com"}
	cols, vals := columnValues(v)
	assert.Equal(t, []string{"id", "name", "email"}, cols)
	assert.Equal(t, []any{"u1", "Alice", "a@x.com"}, vals)
}

func TestColumnValues_Pointer(t *testing.T) {
	v := &structBasic{ID: "u1", Name: "Alice", Email: "a@x.com"}
	cols, vals := columnValues(v)
	assert.Equal(t, []string{"id", "name", "email"}, cols)
	assert.Equal(t, []any{"u1", "Alice", "a@x.com"}, vals)
}

func TestColumnValues_Embedded(t *testing.T) {
	v := structWithEmbedded{structBasic: structBasic{ID: "u1", Name: "Alice", Email: "a@x.com"}, Role: "admin"}
	cols, vals := columnValues(v)
	assert.Equal(t, []string{"id", "name", "email", "role"}, cols)
	assert.Equal(t, []any{"u1", "Alice", "a@x.com", "admin"}, vals)
}

func TestIsZero(t *testing.T) {
	assert.True(t, isZero(""))
	assert.False(t, isZero("hello"))
	assert.True(t, isZero(0))
	assert.False(t, isZero(42))
	assert.True(t, isZero(0.0))
	assert.False(t, isZero(1.5))
	assert.True(t, isZero(false))
	assert.False(t, isZero(true))
	assert.True(t, isZero(nil))
	assert.True(t, isZero((*int)(nil)))
	assert.False(t, isZero([]string{"a"}))
}

func TestInsertBuilder_Struct(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	v := structBasic{ID: "u1", Name: "Alice", Email: "a@x.com"}
	ib2 := ib.Struct(v)
	sql, args, err := ib2.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "INSERT INTO")
	assert.Contains(t, sql, "id")
	assert.Contains(t, sql, "name")
	assert.Contains(t, sql, "email")
	assert.Len(t, args, 3)
	assert.Equal(t, "u1", args[0])
	assert.Equal(t, "Alice", args[1])
	assert.Equal(t, "a@x.com", args[2])
}

func TestInsertBuilder_Struct_ClearsSetMap(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	ib2 := ib.SetMap(map[string]any{"x": "y"})
	ib3 := ib2.Struct(structBasic{ID: "u1", Name: "Alice", Email: "a@x.com"})
	assert.Nil(t, ib3.data.setMap)
	assert.Len(t, ib3.data.columns, 3)
}

func TestInsertBuilder_StructSlice(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	users := []structBasic{
		{ID: "u1", Name: "Alice", Email: "a@x.com"},
		{ID: "u2", Name: "Bob", Email: "b@x.com"},
	}
	ib2 := ib.StructSlice(users)
	sql, args, err := ib2.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "($1,$2,$3), ($4,$5,$6)")
	assert.Len(t, args, 6)
}

func TestInsertBuilder_StructSlice_Empty(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	ib2 := ib.StructSlice([]structBasic{})
	sql, _, err := ib2.ToSQL()
	require.NoError(t, err)
	assert.NotContains(t, sql, "VALUES") // no rows, no values
}

func TestInsertBuilder_StructSlice_NonSlice(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	ib2 := ib.StructSlice("not a slice")
	sql, _, err := ib2.ToSQL()
	require.NoError(t, err)
	assert.NotContains(t, sql, "VALUES")
}

func TestUpdateBuilder_Struct(t *testing.T) {
	ub := UpdateBuilder{ec: execContext{pf: dollarPlaceholder}}
	v := structBasic{ID: "u1", Name: "Alice", Email: "a@x.com"}
	ub2 := ub.Struct(v).Where(Cond.Eq("id", "u1"))
	sql, args, err := ub2.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "SET id = $1, name = $2, email = $3")
	assert.Equal(t, []any{"u1", "Alice", "a@x.com", "u1"}, args)
}

func TestUpdateBuilder_Struct_SkipsZero(t *testing.T) {
	ub := UpdateBuilder{ec: execContext{pf: dollarPlaceholder}}
	v := structBasic{ID: "u1", Name: "", Email: ""} // Name and Email are zero
	ub2 := ub.Struct(v).Where(Cond.Eq("id", "u1"))
	sql, _, err := ub2.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "SET id = $1")
	assert.NotContains(t, sql, "name")
	assert.NotContains(t, sql, "email")
}

type structComplex struct {
	ID        string         `db:"id"`
	Name      string         `db:"name"`
	Email     string         `db:"email"`
	Age       int            `db:"age"`
	Active    bool           `db:"active"`
	NullField sql.NullString `db:"null_field"`
	SkipMe    string         `db:"-"`
	ignored   string
}

type structWithMultiLevelEmbed struct {
	structBasic
	structEmbeddedLevel2
	Extra string `db:"extra"`
}

type structEmbeddedLevel2 struct {
	Score float64 `db:"score"`
}

func TestColumnTags_Complex(t *testing.T) {
	v := structComplex{
		ID: "u1", Name: "Alice", Email: "a@x.com",
		Age: 30, Active: true, NullField: sql.NullString{String: "val", Valid: true},
	}
	cols, vals := columnValues(v)
	assert.Equal(t, []string{"id", "name", "email", "age", "active", "null_field"}, cols)
	assert.Len(t, vals, 6)
	assert.Equal(t, "u1", vals[0])
	assert.Equal(t, "Alice", vals[1])
	assert.Equal(t, 30, vals[3])
	assert.Equal(t, true, vals[4])
	assert.Equal(t, sql.NullString{String: "val", Valid: true}, vals[5])
}

func TestColumnTags_MultiLevelEmbed(t *testing.T) {
	v := structWithMultiLevelEmbed{
		structBasic:          structBasic{ID: "u1", Name: "A", Email: "a@x.com"},
		structEmbeddedLevel2: structEmbeddedLevel2{Score: 99.5},
		Extra:                "x",
	}
	cols := columnTags(v)
	assert.Equal(t, []string{"id", "name", "email", "score", "extra"}, cols)
}

func TestUpdateBuilder_Struct_Complex(t *testing.T) {
	ub := UpdateBuilder{ec: execContext{pf: dollarPlaceholder}}
	v := structComplex{ID: "u1", Name: "Alice", Email: "", Age: 0, Active: false}
	ub2 := ub.Struct(v).Where(Cond.Eq("id", "u1"))
	sql, args, err := ub2.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "SET id = $1, name = $2")
	assert.NotContains(t, sql, "email")  // zero → excluded
	assert.NotContains(t, sql, "age")    // zero → excluded
	assert.NotContains(t, sql, "active") // zero → excluded
	assert.Equal(t, []any{"u1", "Alice", "u1"}, args)
}

func TestInsertBuilder_Struct_Complex(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	v := structComplex{
		ID: "u1", Name: "Alice", Email: "a@x.com",
		Age: 30, Active: true,
	}
	ib2 := ib.Struct(v)
	sql, args, err := ib2.ToSQL()
	require.NoError(t, err)
	assert.Contains(t, sql, "id")
	assert.Contains(t, sql, "age")
	assert.Contains(t, sql, "active")
	assert.NotContains(t, sql, "skip_me")
	assert.NotContains(t, sql, "ignored")
	assert.Len(t, args, 6)
}

func TestUpdateBuilder_Struct_AllZero(t *testing.T) {
	ub := UpdateBuilder{ec: execContext{pf: dollarPlaceholder}}
	v := structBasic{}
	ub2 := ub.Struct(v).Where(Cond.Eq("id", "u1"))
	_, _, err := ub2.ToSQL()
	assert.ErrorContains(t, err, "no SET clauses")
}

func TestUpdateBuilder_Struct_Nil(t *testing.T) {
	ub := UpdateBuilder{ec: execContext{pf: dollarPlaceholder}}
	ub2 := ub.Struct(nil)
	assert.Equal(t, 0, len(ub2.data.sets))
}

func TestUpdateBuilder_Struct_NonStruct(t *testing.T) {
	ub := UpdateBuilder{ec: execContext{pf: dollarPlaceholder}}
	ub2 := ub.Struct("not a struct")
	assert.Equal(t, 0, len(ub2.data.sets))
}

func TestInsertBuilder_Struct_Nil(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	ib2 := ib.Struct(nil)
	assert.Nil(t, ib2.data.columns)
}

func TestInsertBuilder_Struct_NonStruct(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	ib2 := ib.Struct(42)
	assert.Nil(t, ib2.data.columns)
}

func TestInsertBuilder_StructSlice_NonStructElements(t *testing.T) {
	ib := InsertBuilder{ec: execContext{pf: dollarPlaceholder}}
	ib2 := ib.StructSlice([]string{"a", "b"})
	assert.Nil(t, ib2.data.columns)
}
