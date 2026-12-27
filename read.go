package xdb

import (
	"context"
	"fmt"
	"iter"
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
