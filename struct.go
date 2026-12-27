package xdb

import (
	"database/sql"
	"reflect"
	"strings"
)

// columnTags returns the db:-tagged column names for the struct type of v.
func columnTags(v any) []string {
	if v == nil {
		return nil
	}
	t := reflect.TypeOf(v)
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	return appendTags(nil, t)
}

// columnTagsType is like columnTags but accepts a reflect.Type directly.
func columnTagsType(t reflect.Type) []string {
	for t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	return appendTags(nil, t)
}

func appendTags(out []string, t reflect.Type) []string {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)

		// Anonymous embedded structs: recurse regardless of export status.
		if f.Anonymous && f.Type.Kind() == reflect.Struct && !isScanner(f.Type) {
			out = appendTags(out, f.Type)
			continue
		}

		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if tag == "" {
			continue
		}
		if comma := strings.IndexByte(tag, ','); comma >= 0 {
			tag = tag[:comma]
		}
		if tag != "" {
			out = append(out, tag)
		}
	}
	return out
}

// columnValues returns column names and corresponding values from the struct v.
// Returns nil, nil when v is not a struct or is nil.
func columnValues(v any) ([]string, []any) {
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
	return appendValues(nil, nil, rv.Type(), rv)
}

func appendValues(cols []string, vals []any, t reflect.Type, v reflect.Value) ([]string, []any) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)

		// Anonymous embedded structs: recurse regardless of export status.
		if f.Anonymous && f.Type.Kind() == reflect.Struct && !isScanner(f.Type) {
			cols, vals = appendValues(cols, vals, f.Type, v.Field(i))
			continue
		}

		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("db")
		if tag == "-" {
			continue
		}
		if tag == "" {
			continue
		}
		if comma := strings.IndexByte(tag, ','); comma >= 0 {
			tag = tag[:comma]
		}
		if tag == "" {
			continue
		}
		cols = append(cols, tag)
		vals = append(vals, v.Field(i).Interface())
	}
	return cols, vals
}

func columnValueByTag(v any, column string) (any, bool) {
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
	return findFieldByTag(rv, rv.Type(), column)
}

func findFieldByTag(rv reflect.Value, t reflect.Type, column string) (any, bool) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.Anonymous && f.Type.Kind() == reflect.Struct && !isScanner(f.Type) {
			if v, ok := findFieldByTag(rv.Field(i), f.Type, column); ok {
				return v, true
			}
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
		if tag == column {
			return rv.Field(i).Interface(), true
		}
	}
	return nil, false
}

func isScanner(t reflect.Type) bool {
	return t.Implements(reflect.TypeOf((*sql.Scanner)(nil)).Elem())
}

// isZero returns true when v is the zero value for its type.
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
// Fields without a db: tag, with db:"-", or unexported are skipped.
// Returns the builder unchanged when v is not a struct or is nil.
func (b InsertBuilder) Struct(v any) InsertBuilder {
	cols, vals := columnValues(v)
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
	cols, _ := columnValues(first)
	if cols == nil {
		return b
	}
	vals := make([][]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		_, row := columnValues(rv.Index(i).Interface())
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
	cols, vals := columnValues(v)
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
