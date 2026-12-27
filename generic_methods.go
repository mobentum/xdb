package xdb

import (
	"context"
	"iter"
)

// Get executes the query and scans every row as T.
func (b SelectBuilder) Get[T any](ctx context.Context) ([]T, error) {
	var rows []T
	if err := b.All(ctx, &rows); err != nil {
		return nil, err
	}
	return rows, nil
}

// First executes the query with LIMIT 1 and returns the first row as T.
func (b SelectBuilder) First[T any](ctx context.Context) (T, error) {
	return First[T](ctx, b)
}

// Sole executes the query with LIMIT 2 and returns the single row as T.
func (b SelectBuilder) Sole[T any](ctx context.Context) (T, error) {
	return Sole[T](ctx, b)
}

// Value executes the query selecting column and returns the first value as T.
func (b SelectBuilder) Value[T any](ctx context.Context, column string) (T, error) {
	return Value[T](ctx, b, column)
}

// Pluck executes the query selecting column and returns every value as T.
func (b SelectBuilder) Pluck[T any](ctx context.Context, column string) ([]T, error) {
	return Pluck[T](ctx, b, column)
}

// Find returns the row whose id column equals id.
func (b SelectBuilder) Find[T any](ctx context.Context, id any) (T, error) {
	return Find[T](ctx, b, id)
}

// FindBy returns the row whose column equals value.
func (b SelectBuilder) FindBy[T any](ctx context.Context, column string, value any) (T, error) {
	return FindBy[T](ctx, b, column, value)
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

// Get executes the prepared statement and scans every row as T.
func (s *PreparedStmt) Get[T any](ctx context.Context, args ...any) ([]T, error) {
	var out []T
	if err := s.All(ctx, &out, args...); err != nil {
		return nil, err
	}
	return out, nil
}

// First executes the prepared statement and scans the first row as T.
func (s *PreparedStmt) First[T any](ctx context.Context, args ...any) (T, error) {
	var out T
	if err := s.One(ctx, &out, args...); err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}
