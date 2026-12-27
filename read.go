package xdb

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"iter"
	"reflect"
	"strings"
)

func (b SelectBuilder) withColumns(cols []string, stripOrderLimit bool) SelectBuilder {
	d := b.data
	d.columns = cols
	if stripOrderLimit {
		d.orderBy = nil
		d.limit = nil
		d.offset = nil
	}
	return SelectBuilder{ec: b.ec, data: d, allowSort: b.allowSort, ctes: b.ctes}
}

// Value executes b selecting only column and scans the first row into a T.
// It sets LIMIT 1 and returns ErrNotFound when no row matches.
func Value[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	var v T
	q := b.withColumns([]string{column}, false).Limit(1)
	if err := q.One(ctx, &v); err != nil {
		var zero T
		return zero, err
	}
	return v, nil
}

// Pluck executes b selecting only column and returns every row scanned as T.
func Pluck[T any](ctx context.Context, b SelectBuilder, column string) ([]T, error) {
	q := b.withColumns([]string{column}, false)
	var out []T
	if err := q.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Sum computes SUM(column) over b, removing ORDER BY, LIMIT, and OFFSET.
func Sum[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	return aggregateValue[T](ctx, b, "SUM", column)
}

// Avg computes AVG(column) over b, removing ORDER BY, LIMIT, and OFFSET.
func Avg[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	return aggregateValue[T](ctx, b, "AVG", column)
}

// Min computes MIN(column) over b, removing ORDER BY, LIMIT, and OFFSET.
func Min[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	return aggregateValue[T](ctx, b, "MIN", column)
}

// Max computes MAX(column) over b, removing ORDER BY, LIMIT, and OFFSET.
func Max[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	return aggregateValue[T](ctx, b, "MAX", column)
}

func aggregateValue[T any](ctx context.Context, b SelectBuilder, fn, column string) (T, error) {
	var v T
	q := b.withColumns([]string{fn + "(" + column + ")"}, true)
	if err := q.One(ctx, &v); err != nil {
		var zero T
		return zero, err
	}
	return v, nil
}

// Chunk iterates b in batches of at most size rows using LIMIT/OFFSET pagination.
// Pair b with a deterministic ORDER BY; size must be positive.
func Chunk[T any](ctx context.Context, b SelectBuilder, size int) iter.Seq2[[]T, error] {
	return func(yield func([]T, error) bool) {
		if size <= 0 {
			yield(nil, fmt.Errorf("chunk size must be positive"))
			return
		}
		offset := 0
		for {
			d := b.data
			limit := uint64(size)
			off := uint64(offset)
			d.limit = &limit
			d.offset = &off
			page := SelectBuilder{ec: b.ec, data: d, allowSort: b.allowSort, ctes: b.ctes}
			var rows []T
			if err := page.All(ctx, &rows); err != nil {
				yield(nil, err)
				return
			}
			if len(rows) == 0 {
				return
			}
			if !yield(rows, nil) {
				return
			}
			if len(rows) < size {
				return
			}
			offset += len(rows)
		}
	}
}

// Lazy iterates every row of b one at a time, fetching pages of size rows.
// Pair b with a deterministic ORDER BY; size must be positive.
func Lazy[T any](ctx context.Context, b SelectBuilder, size int) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for rows, err := range Chunk[T](ctx, b, size) {
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, row := range rows {
				if !yield(row, nil) {
					return
				}
			}
		}
	}
}

// ChunkByID iterates b using keyset pagination on idColumn (default "id").
// It orders by idColumn ASC and adds WHERE idColumn > lastID between pages.
// T must be a struct with a db-tagged field for idColumn, or a scalar column value.
func ChunkByID[T any](ctx context.Context, b SelectBuilder, size int, idColumn string) iter.Seq2[[]T, error] {
	return func(yield func([]T, error) bool) {
		if size <= 0 {
			yield(nil, fmt.Errorf("chunk size must be positive"))
			return
		}
		if idColumn == "" {
			idColumn = "id"
		}
		lookupColumn := idColumn
		if i := strings.LastIndexByte(lookupColumn, '.'); i >= 0 {
			lookupColumn = lookupColumn[i+1:]
		}
		d := b.data
		d.orderBy = []orderClause{{sql: idColumn + " ASC"}}
		var lastID any
		hasLast := false
		for {
			pageData := d
			limit := uint64(size)
			pageData.limit = &limit
			pageData.offset = nil
			if hasLast {
				preds := make([]Predicate, len(d.wherePreds), len(d.wherePreds)+1)
				copy(preds, d.wherePreds)
				pageData.wherePreds = append(preds, Cond.Gt(idColumn, lastID))
			}
			page := SelectBuilder{ec: b.ec, data: pageData, allowSort: b.allowSort, ctes: b.ctes}
			var rows []T
			if err := page.All(ctx, &rows); err != nil {
				yield(nil, err)
				return
			}
			if len(rows) == 0 {
				return
			}
			id, ok := columnValueByTagMode(rows[len(rows)-1], lookupColumn, b.ec.snakeCase)
			if !ok {
				yield(nil, fmt.Errorf("chunk by ID: row has no column %q", lookupColumn))
				return
			}
			if !yield(rows, nil) {
				return
			}
			lastID = id
			hasLast = true
			if len(rows) < size {
				return
			}
		}
	}
}

// LazyByID iterates every row of b one at a time using keyset pagination on idColumn.
func LazyByID[T any](ctx context.Context, b SelectBuilder, size int, idColumn string) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		for rows, err := range ChunkByID[T](ctx, b, size, idColumn) {
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, row := range rows {
				if !yield(row, nil) {
					return
				}
			}
		}
	}
}

// First executes b with LIMIT 1 and returns the first row scanned as T.
func First[T any](ctx context.Context, b SelectBuilder) (T, error) {
	var zero T
	d := b.data
	limit := uint64(1)
	d.limit = &limit
	q := SelectBuilder{ec: b.ec, data: d, allowSort: b.allowSort, ctes: b.ctes}
	var v T
	if err := q.One(ctx, &v); err != nil {
		return zero, err
	}
	return v, nil
}

// Sole executes b with LIMIT 2 and returns the single row scanned as T.
// It returns ErrNotFound for zero rows and ErrMultipleRows for more than one.
func Sole[T any](ctx context.Context, b SelectBuilder) (T, error) {
	var zero T
	d := b.data
	limit := uint64(2)
	d.limit = &limit
	q := SelectBuilder{ec: b.ec, data: d, allowSort: b.allowSort, ctes: b.ctes}
	var rows []T
	if err := q.All(ctx, &rows); err != nil {
		return zero, err
	}
	if len(rows) == 0 {
		return zero, ErrNotFound
	}
	if len(rows) > 1 {
		return zero, ErrMultipleRows
	}
	return rows[0], nil
}

// Find returns the row whose id column equals id, or ErrNotFound.
func Find[T any](ctx context.Context, b SelectBuilder, id any) (T, error) {
	return FindBy[T](ctx, b, "id", id)
}

// FindBy returns the row whose column equals value, or ErrNotFound.
func FindBy[T any](ctx context.Context, b SelectBuilder, column string, value any) (T, error) {
	return First[T](ctx, b.Where(Cond.Eq(column, value)))
}

// RawQuerier is satisfied by *DB and *TxDB for raw query helpers.
type RawQuerier interface {
	RawOne(ctx context.Context, dest any, rawSQL string, args ...any) error
	RawAll(ctx context.Context, dest any, rawSQL string, args ...any) error
	RawExec(ctx context.Context, rawSQL string, args ...any) (int64, error)
}

// Select executes a raw query and scans every row as T.
// It uses the querier's raw read path (read replicas for DB, transaction for TxDB).
func Select[T any](ctx context.Context, q RawQuerier, query string, args ...any) ([]T, error) {
	var out []T
	if err := q.RawAll(ctx, &out, query, args...); err != nil {
		return nil, err
	}
	return out, nil
}

// SelectOne executes a raw query and scans the first row as T, returning
// ErrNotFound when no row matches.
func SelectOne[T any](ctx context.Context, q RawQuerier, query string, args ...any) (T, error) {
	var out T
	if err := q.RawOne(ctx, &out, query, args...); err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// RawQuery binds a context and querier to a destination type for raw SQL,
// providing receiver-style generic helpers without using a generic method.
type RawQuery[T any] struct {
	ctx context.Context
	q   RawQuerier
}

// Raw returns a RawQuery[T] bound to ctx and q (*DB or *TxDB).
func Raw[T any](ctx context.Context, q RawQuerier) RawQuery[T] {
	return RawQuery[T]{ctx: ctx, q: q}
}

// All runs query and scans all rows as T.
func (r RawQuery[T]) All(query string, args ...any) ([]T, error) {
	return Select[T](r.ctx, r.q, query, args...)
}

// One runs query and scans the first row as T, returning ErrNotFound when empty.
func (r RawQuery[T]) One(query string, args ...any) (T, error) {
	return SelectOne[T](r.ctx, r.q, query, args...)
}

// Exec runs query and returns rows affected.
func (r RawQuery[T]) Exec(query string, args ...any) (int64, error) {
	return r.q.RawExec(r.ctx, query, args...)
}

// Sum computes SUM(column) as T.
func (b SelectBuilder) Sum[T any](ctx context.Context, column string) (T, error) {
	return Sum[T](ctx, b, column)
}

// Avg computes AVG(column) as T.
func (b SelectBuilder) Avg[T any](ctx context.Context, column string) (T, error) {
	return Avg[T](ctx, b, column)
}

// Min computes MIN(column) as T.
func (b SelectBuilder) Min[T any](ctx context.Context, column string) (T, error) {
	return Min[T](ctx, b, column)
}

// Max computes MAX(column) as T.
func (b SelectBuilder) Max[T any](ctx context.Context, column string) (T, error) {
	return Max[T](ctx, b, column)
}

// Chunk iterates rows in LIMIT/OFFSET batches of at most size.
func (b SelectBuilder) Chunk[T any](ctx context.Context, size int) iter.Seq2[[]T, error] {
	return Chunk[T](ctx, b, size)
}

// Lazy iterates rows one at a time using LIMIT/OFFSET pages.
func (b SelectBuilder) Lazy[T any](ctx context.Context, size int) iter.Seq2[T, error] {
	return Lazy[T](ctx, b, size)
}

// ChunkByID iterates rows using keyset pagination on idColumn.
func (b SelectBuilder) ChunkByID[T any](ctx context.Context, size int, idColumn string) iter.Seq2[[]T, error] {
	return ChunkByID[T](ctx, b, size, idColumn)
}

// LazyByID iterates rows one at a time using keyset pagination on idColumn.
func (b SelectBuilder) LazyByID[T any](ctx context.Context, size int, idColumn string) iter.Seq2[T, error] {
	return LazyByID[T](ctx, b, size, idColumn)
}

// RawSelect executes a raw query on the connection's read path and scans rows as T.
func (d *DB) RawSelect[T any](ctx context.Context, query string, args ...any) ([]T, error) {
	var out []T
	if err := d.RawAll(ctx, &out, query, args...); err != nil {
		return nil, err
	}
	return out, nil
}

// RawSelectOne executes a raw query on the connection's read path and scans one row as T.
func (d *DB) RawSelectOne[T any](ctx context.Context, query string, args ...any) (T, error) {
	var out T
	if err := d.RawOne(ctx, &out, query, args...); err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// RawSelect executes a raw query on the transaction and scans rows as T.
func (t *TxDB) RawSelect[T any](ctx context.Context, query string, args ...any) ([]T, error) {
	var out []T
	if err := t.RawAll(ctx, &out, query, args...); err != nil {
		return nil, err
	}
	return out, nil
}

// RawSelectOne executes a raw query on the transaction and scans one row as T.
func (t *TxDB) RawSelectOne[T any](ctx context.Context, query string, args ...any) (T, error) {
	var out T
	if err := t.RawOne(ctx, &out, query, args...); err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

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
