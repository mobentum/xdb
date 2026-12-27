package xdb

import (
	"context"
	"fmt"
	"iter"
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

func Value[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	var v T
	q := b.withColumns([]string{column}, false).Limit(1)
	if err := q.One(ctx, &v); err != nil {
		var zero T
		return zero, err
	}
	return v, nil
}

func Pluck[T any](ctx context.Context, b SelectBuilder, column string) ([]T, error) {
	q := b.withColumns([]string{column}, false)
	var out []T
	if err := q.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func Sum[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	return aggregateValue[T](ctx, b, "SUM", column)
}

func Avg[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	return aggregateValue[T](ctx, b, "AVG", column)
}

func Min[T any](ctx context.Context, b SelectBuilder, column string) (T, error) {
	return aggregateValue[T](ctx, b, "MIN", column)
}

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
