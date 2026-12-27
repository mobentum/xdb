package xdb

import "context"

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
