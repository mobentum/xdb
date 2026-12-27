package xdb

import (
	"database/sql"
	"reflect"
	"strings"
)

// Field maps an exported struct field to its database column and reflection index path.
type Field struct {
	Column string
	Index  []int
}

// Fields returns the explicit db-tagged column mappings for struct type t.
// Fields without a db tag, tagged db:"-", or unexported are skipped. Embedded
// structs are traversed recursively. It returns nil for non-struct types.
func Fields(t reflect.Type) []Field {
	t = derefType(t)
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	return collectFields(t, false, nil)
}

// FieldsSnake is like Fields but falls back to ColumnName(field.Name) for
// exported fields without a db tag.
func FieldsSnake(t reflect.Type) []Field {
	t = derefType(t)
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	return collectFields(t, true, nil)
}

// ColumnName converts a Go field name to snake_case, such as UserID to user_id.
func ColumnName(name string) string {
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				prev := runes[i-1]
				if (prev >= 'a' && prev <= 'z') || (prev >= '0' && prev <= '9') {
					b.WriteByte('_')
				} else if prev >= 'A' && prev <= 'Z' && i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z' {
					b.WriteByte('_')
				}
			}
			b.WriteRune(r - 'A' + 'a')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func derefType(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	return t
}

func collectFields(t reflect.Type, snake bool, prefix []int) []Field {
	var out []Field
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		index := append(append([]int(nil), prefix...), i)

		if f.Anonymous && f.Type.Kind() == reflect.Struct && !isScanner(f.Type) {
			out = append(out, collectFields(f.Type, snake, index)...)
			continue
		}
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if comma := strings.IndexByte(tag, ','); comma >= 0 {
			tag = tag[:comma]
		}
		if tag == "" {
			if !snake {
				continue
			}
			tag = ColumnName(f.Name)
		}
		out = append(out, Field{Column: tag, Index: index})
	}
	return out
}

func columnTags(v any) []string {
	return columnTagsMode(v, false)
}

func columnTagsMode(v any, snake bool) []string {
	if v == nil {
		return nil
	}
	t := reflect.TypeOf(v)
	fields := Fields(t)
	if snake {
		fields = FieldsSnake(t)
	}
	if len(fields) == 0 {
		return nil
	}
	cols := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = f.Column
	}
	return cols
}

func columnTagsType(t reflect.Type) []string {
	return columnTagsTypeMode(t, false)
}

func columnTagsTypeMode(t reflect.Type, snake bool) []string {
	t = derefType(t)
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	var fields []Field
	if snake {
		fields = FieldsSnake(t)
	} else {
		fields = Fields(t)
	}
	if len(fields) == 0 {
		return nil
	}
	cols := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = f.Column
	}
	return cols
}

func columnValues(v any) ([]string, []any) {
	return columnValuesMode(v, false)
}

func columnValuesMode(v any, snake bool) ([]string, []any) {
	if v == nil {
		return nil, nil
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, nil
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return nil, nil
	}
	var fields []Field
	if snake {
		fields = FieldsSnake(rv.Type())
	} else {
		fields = Fields(rv.Type())
	}
	if len(fields) == 0 {
		return nil, nil
	}
	cols := make([]string, len(fields))
	vals := make([]any, len(fields))
	for i, f := range fields {
		cols[i] = f.Column
		vals[i] = rv.FieldByIndex(f.Index).Interface()
	}
	return cols, vals
}

func columnValueByTag(v any, column string) (any, bool) {
	return columnValueByTagMode(v, column, false)
}

func columnValueByTagMode(v any, column string, snake bool) (any, bool) {
	if v == nil {
		return nil, false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return rv.Interface(), true
	}
	var fields []Field
	if snake {
		fields = FieldsSnake(rv.Type())
	} else {
		fields = Fields(rv.Type())
	}
	for _, f := range fields {
		if f.Column == column {
			return rv.FieldByIndex(f.Index).Interface(), true
		}
	}
	return nil, false
}

func isScanner(t reflect.Type) bool {
	return t.Implements(reflect.TypeOf((*sql.Scanner)(nil)).Elem())
}

func isZero(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String:
		return rv.String() == ""
	case reflect.Bool:
		return !rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return rv.Float() == 0
	case reflect.Ptr, reflect.Interface, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
		return rv.IsNil()
	default:
		return rv.IsZero()
	}
}

// ── InsertBuilder ────────────────────────────────────────

// Struct maps exported struct fields (tagged db:) to an INSERT row.
// Fields without a db: tag, with db:"-", or unexported are skipped unless the
// connection enables snake_case fallback. Returns the builder unchanged when v
// is not a struct or is nil.
func (b InsertBuilder) Struct(v any) InsertBuilder {
	cols, vals := columnValuesMode(v, b.ec.snakeCase)
	if cols == nil {
		return b
	}
	b.data.columns = cols
	b.data.values = [][]any{vals}
	b.data.setMap = nil
	return b
}

// StructSlice maps a slice of structs to a multi-row INSERT.
// Columns are derived from the first element; each element becomes one row.
// Returns the builder unchanged when the argument is not a slice, is empty,
// or contains non-struct elements.
func (b InsertBuilder) StructSlice(slice any) InsertBuilder {
	rv := reflect.ValueOf(slice)
	if rv.Kind() != reflect.Slice || rv.Len() == 0 {
		return b
	}
	first := rv.Index(0).Interface()
	cols, _ := columnValuesMode(first, b.ec.snakeCase)
	if cols == nil {
		return b
	}
	vals := make([][]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		_, row := columnValuesMode(rv.Index(i).Interface(), b.ec.snakeCase)
		vals[i] = row
	}
	b.data.columns = cols
	b.data.values = vals
	b.data.setMap = nil
	return b
}

// ── UpdateBuilder ────────────────────────────────────────

// Struct maps exported struct fields (tagged db:) to SET clauses.
// Zero-value fields are excluded for partial updates.
// Returns the builder unchanged when v is not a struct or is nil.
func (b UpdateBuilder) Struct(v any) UpdateBuilder {
	cols, vals := columnValuesMode(v, b.ec.snakeCase)
	if cols == nil {
		return b
	}
	for i, col := range cols {
		if !isZero(vals[i]) {
			b.data = b.data.Set(col, vals[i])
		}
	}
	return b
}
