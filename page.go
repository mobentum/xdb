package xdb

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// SortDir is the ORDER BY direction.
type SortDir string

const (
	ASC  SortDir = "ASC"
	DESC SortDir = "DESC"
)

// Page carries pagination parameters (1-based page number).
type Page struct {
	Number int // 1-based; defaults to 1
	Size   int // rows per page; defaults to 20
}

func (p Page) offset() int {
	if p.Number < 1 {
		p.Number = 1
	}
	return (p.Number - 1) * p.size()
}

func (p Page) size() int {
	if p.Size < 1 {
		return 20
	}
	return p.Size
}

// PageResult wraps a typed list response with pagination metadata.
type PageResult[T any] struct {
	Items      []T
	Total      int
	Page       int
	PageSize   int
	TotalPages int
}

// Paginate runs a COUNT(*) query and a data query against the same
// SelectBuilder predicate and returns a fully populated PageResult[T].
//
// T must be a struct whose fields are tagged with `db:` to match column names.
func Paginate[T any](ctx context.Context, b SelectBuilder, p Page) (*PageResult[T], error) {
	total, err := b.Count(ctx)
	if err != nil {
		return nil, err
	}

	var items []T
	if err := b.Paginate(p).All(ctx, &items); err != nil {
		return nil, err
	}

	sz := p.size()
	totalPages := 0
	if sz > 0 {
		totalPages = (total + sz - 1) / sz
	}

	return &PageResult[T]{
		Items:      items,
		Total:      total,
		Page:       p.Number,
		PageSize:   sz,
		TotalPages: totalPages,
	}, nil
}

// PaginateWithCount is like Paginate but uses COUNT(*) OVER() to get the
// total count and data rows in a single round-trip.
//
// T must be a struct. The query automatically appends
// COUNT(*) OVER() AS xdb_total to the SELECT list, and the total count
// is extracted from the result set programmatically. T does not need an
// extra field for the count.
//
// This is an optimization over Paginate which runs two separate queries
// (COUNT + data). PaginateWithCount always executes one query.
func PaginateWithCount[T any](ctx context.Context, b SelectBuilder, p Page) (*PageResult[T], error) {
	d := b.data
	cols := make([]string, len(d.columns)+1)
	cols[0] = "COUNT(*) OVER() AS xdb_total"
	copy(cols[1:], d.columns)
	d.columns = cols
	d = d.Limit(uint64(p.size())).Offset(uint64(p.offset()))

	pb := SelectBuilder{ec: b.ec, data: d}
	query, args, err := pb.ToSQL()
	if err != nil {
		return nil, fmt.Errorf("paginate build: %w", err)
	}

	b.ec.log(ctx, "paginate", query, args)
	rows, err := b.ec.ext.QueryxContext(ctx, query, args...)
	if err != nil {
		return nil, b.ec.wrapErr("paginate", err, query, args)
	}
	defer rows.Close()

	t := reflect.TypeFor[T]()
	numFields := t.NumField()

	var total int
	var items []T
	for rows.Next() {
		dest := make([]any, 0, numFields+1)

		// Scanner for the count column (first)
		var count sql.NullInt64
		dest = append(dest, &count)

		// Scanner for each struct field
		for i := range numFields {
			f := t.Field(i)
			ft := f.Type
			for ft.Kind() == reflect.Ptr {
				ft = ft.Elem()
			}
			dest = append(dest, reflect.New(ft).Interface())
		}

		if err := rows.Scan(dest...); err != nil {
			return nil, b.ec.wrapErr("paginate.scan", err, query, args)
		}

		if count.Valid && total == 0 {
			total = int(count.Int64)
		}

		// Build T from scanned values
		var item T
		iv := reflect.ValueOf(&item).Elem()
		for i := range numFields {
			iv.Field(i).Set(reflect.ValueOf(dest[i+1]).Elem())
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, b.ec.wrapErr("paginate.rows", err, query, args)
	}

	sz := p.size()
	totalPages := 0
	if sz > 0 {
		totalPages = (total + sz - 1) / sz
	}

	return &PageResult[T]{
		Items:      items,
		Total:      total,
		Page:       p.Number,
		PageSize:   sz,
		TotalPages: totalPages,
	}, nil
}

// SimplePageResult wraps a page without a total count.
type SimplePageResult[T any] struct {
	Items    []T
	Page     int
	PageSize int
	HasMore  bool
}

// SimplePaginate fetches one page using LIMIT/OFFSET with size+1 rows to
// report HasMore without running a COUNT query.
func SimplePaginate[T any](ctx context.Context, b SelectBuilder, p Page) (*SimplePageResult[T], error) {
	sz := p.size()
	number := p.Number
	if number < 1 {
		number = 1
	}
	d := b.data
	limit := uint64(sz + 1)
	offset := uint64((number - 1) * sz)
	d.limit = &limit
	d.offset = &offset
	page := SelectBuilder{ec: b.ec, data: d, allowSort: b.allowSort, ctes: b.ctes}
	var rows []T
	if err := page.All(ctx, &rows); err != nil {
		return nil, err
	}
	hasMore := len(rows) > sz
	if hasMore {
		rows = rows[:sz]
	}
	return &SimplePageResult[T]{
		Items:    rows,
		Page:     number,
		PageSize: sz,
		HasMore:  hasMore,
	}, nil
}

// CursorOrder selects the column and direction for CursorPaginate.
// The column should be unique and non-null for stable pages.
type CursorOrder struct {
	Column string
	Dir    SortDir
}

// CursorResult wraps a cursor-paginated page. NextCursor is empty when
// HasMore is false.
type CursorResult[T any] struct {
	Items      []T
	NextCursor string
	HasMore    bool
	PageSize   int
}

func encodeCursor(v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("cursor encode: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func decodeCursorValue[T any](cursor, column string, snake bool) (any, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return nil, fmt.Errorf("cursor decode: %w", err)
	}
	typ := reflect.TypeFor[T]()
	for typ.Kind() == reflect.Ptr {
		typ = typ.Elem()
	}
	var fieldType reflect.Type
	if typ.Kind() == reflect.Struct {
		var fields []Field
		if snake {
			fields = FieldsSnake(typ)
		} else {
			fields = Fields(typ)
		}
		for _, f := range fields {
			if f.Column == column {
				fieldType = typ.FieldByIndex(f.Index).Type
				break
			}
		}
		if fieldType == nil {
			return nil, fmt.Errorf("cursor paginate: destination has no column %q", column)
		}
	} else {
		fieldType = typ
	}
	for fieldType.Kind() == reflect.Ptr {
		fieldType = fieldType.Elem()
	}
	ptr := reflect.New(fieldType)
	if err := json.Unmarshal(raw, ptr.Interface()); err != nil {
		return nil, fmt.Errorf("cursor decode: %w", err)
	}
	return ptr.Elem().Interface(), nil
}

// CursorPaginate fetches a keyset page ordered by order.Column. Pass the empty
// cursor for the first page and result.NextCursor for the next page.
func CursorPaginate[T any](ctx context.Context, b SelectBuilder, order CursorOrder, size int, cursor string) (*CursorResult[T], error) {
	if size <= 0 {
		return nil, fmt.Errorf("cursor paginate: size must be positive")
	}
	column := order.Column
	if column == "" {
		return nil, fmt.Errorf("cursor paginate: order column is required")
	}
	dir := order.Dir
	if dir == "" {
		dir = ASC
	}
	if dir != ASC && dir != DESC {
		return nil, fmt.Errorf("cursor paginate: invalid direction %q", dir)
	}
	lookup := column
	if i := strings.LastIndexByte(lookup, '.'); i >= 0 {
		lookup = lookup[i+1:]
	}
	d := b.data
	d.orderBy = []orderClause{{sql: column + " " + string(dir)}}
	d.limit = nil
	d.offset = nil
	limit := uint64(size + 1)
	d.limit = &limit
	if cursor != "" {
		value, err := decodeCursorValue[T](cursor, lookup, b.ec.snakeCase)
		if err != nil {
			return nil, err
		}
		pred := Cond.Gt(column, value)
		if dir == DESC {
			pred = Cond.Lt(column, value)
		}
		preds := make([]Predicate, len(d.wherePreds), len(d.wherePreds)+1)
		copy(preds, d.wherePreds)
		d.wherePreds = append(preds, pred)
	}
	page := SelectBuilder{ec: b.ec, data: d, allowSort: b.allowSort, ctes: b.ctes}
	var rows []T
	if err := page.All(ctx, &rows); err != nil {
		return nil, err
	}
	result := &CursorResult[T]{PageSize: size}
	if len(rows) > size {
		result.HasMore = true
		rows = rows[:size]
	}
	result.Items = rows
	if result.HasMore && len(rows) > 0 {
		value, ok := columnValueByTagMode(rows[len(rows)-1], lookup, b.ec.snakeCase)
		if !ok {
			return nil, fmt.Errorf("cursor paginate: row has no column %q", lookup)
		}
		next, err := encodeCursor(value)
		if err != nil {
			return nil, err
		}
		result.NextCursor = next
	}
	return result, nil
}

// SimplePaginate runs LIMIT/OFFSET pagination without a COUNT query.
func (b SelectBuilder) SimplePaginate[T any](ctx context.Context, p Page) (*SimplePageResult[T], error) {
	return SimplePaginate[T](ctx, b, p)
}

// CursorPaginate runs keyset pagination ordered by order.Column.
func (b SelectBuilder) CursorPaginate[T any](ctx context.Context, order CursorOrder, size int, cursor string) (*CursorResult[T], error) {
	return CursorPaginate[T](ctx, b, order, size, cursor)
}

// PaginateWithCount runs single-query pagination using COUNT(*) OVER().
func (b SelectBuilder) PaginateWithCount[T any](ctx context.Context, p Page) (*PageResult[T], error) {
	return PaginateWithCount[T](ctx, b, p)
}
