package xdb

import (
	"context"
	"fmt"
	"reflect"

	"github.com/jmoiron/sqlx"
)

// Rows is an alias for sqlx.Rows, exposed so callers of Each do not
// need to import sqlx directly.
type Rows = sqlx.Rows

// SelectBuilder is an immutable SELECT query builder.
type SelectBuilder struct {
	ec        execContext
	data      selectData
	allowSort map[string]bool // optional whitelist for safe ORDER BY
	ctes      []CTE           // accumulated CTEs for WITH clauses
}

// ── Chain methods ────────────────────────────────────────────

func (b SelectBuilder) From(table string) SelectBuilder {
	b.data = b.data.From(table)
	return b
}

// Columns appends columns to the select list.
func (b SelectBuilder) Columns(cols ...string) SelectBuilder {
	b.data = b.data.Columns(cols...)
	return b
}

// Reselect replaces any previously selected columns.
func (b SelectBuilder) Reselect(cols ...string) SelectBuilder {
	b.data.columns = append([]string(nil), cols...)
	return b
}

// Distinct renders SELECT DISTINCT.
func (b SelectBuilder) Distinct() SelectBuilder {
	b.data = b.data.Distinct()
	return b
}

func (b SelectBuilder) FromSubquery(sb SelectBuilder, alias string) SelectBuilder {
	b.data = b.data.FromSubquery(sb.data, alias)
	return b
}

func (b SelectBuilder) Join(expr string) SelectBuilder {
	b.data = b.data.Join(expr)
	return b
}

// JoinOn adds JOIN table ON first operator second.
func (b SelectBuilder) JoinOn(table, first, operator, second string) SelectBuilder {
	b.data = b.data.JoinOn(table, first, operator, second)
	return b
}

func (b SelectBuilder) LeftJoin(expr string) SelectBuilder {
	b.data = b.data.LeftJoin(expr)
	return b
}

// LeftJoinOn adds LEFT JOIN table ON first operator second.
func (b SelectBuilder) LeftJoinOn(table, first, operator, second string) SelectBuilder {
	b.data = b.data.LeftJoinOn(table, first, operator, second)
	return b
}

// RightJoin adds a raw RIGHT JOIN expression.
func (b SelectBuilder) RightJoin(expr string) SelectBuilder {
	b.data = b.data.RightJoin(expr)
	return b
}

// RightJoinOn adds RIGHT JOIN table ON first operator second.
func (b SelectBuilder) RightJoinOn(table, first, operator, second string) SelectBuilder {
	b.data = b.data.RightJoinOn(table, first, operator, second)
	return b
}

// CrossJoin adds CROSS JOIN table.
func (b SelectBuilder) CrossJoin(table string) SelectBuilder {
	b.data = b.data.CrossJoin(table)
	return b
}

// JoinSub adds JOIN (subquery) AS alias ON first operator second.
func (b SelectBuilder) JoinSub(sub SelectBuilder, alias, first, operator, second string) SelectBuilder {
	sql, args := compileSubSelect(sub)
	b.data = b.data.joinSubSQL("JOIN", sql, alias, first, operator, second, args)
	return b
}

// LeftJoinSub adds LEFT JOIN (subquery) AS alias ON first operator second.
func (b SelectBuilder) LeftJoinSub(sub SelectBuilder, alias, first, operator, second string) SelectBuilder {
	sql, args := compileSubSelect(sub)
	b.data = b.data.joinSubSQL("LEFT JOIN", sql, alias, first, operator, second, args)
	return b
}

// RightJoinSub adds RIGHT JOIN (subquery) AS alias ON first operator second.
func (b SelectBuilder) RightJoinSub(sub SelectBuilder, alias, first, operator, second string) SelectBuilder {
	sql, args := compileSubSelect(sub)
	b.data = b.data.joinSubSQL("RIGHT JOIN", sql, alias, first, operator, second, args)
	return b
}

func (b SelectBuilder) Where(pred Predicate) SelectBuilder {
	b.data = b.data.Where(pred)
	return b
}

func (b SelectBuilder) WhereIf(cond bool, pred Predicate) SelectBuilder {
	if cond {
		b.data = b.data.Where(pred)
	}
	return b
}

func (b SelectBuilder) GroupBy(cols ...string) SelectBuilder {
	b.data = b.data.GroupBy(cols...)
	return b
}

func (b SelectBuilder) Having(pred Predicate) SelectBuilder {
	b.data = b.data.Having(pred)
	return b
}

func (b SelectBuilder) AllowSort(cols ...string) SelectBuilder {
	m := make(map[string]bool, len(cols))
	for _, c := range cols {
		m[c] = true
	}
	b.allowSort = m
	return b
}

func (b SelectBuilder) OrderBy(col string, dir SortDir) SelectBuilder {
	if col == "" {
		return b
	}
	if b.allowSort != nil && !b.allowSort[col] {
		return b
	}
	b.data = b.data.OrderBy(col + " " + string(dir))
	return b
}

// OrderByRaw appends a raw ORDER BY expression with bound arguments.
func (b SelectBuilder) OrderByRaw(sql string, args ...any) SelectBuilder {
	b.data = b.data.OrderByRaw(sql, args...)
	return b
}

func (b SelectBuilder) Paginate(p Page) SelectBuilder {
	b.data = b.data.Limit(uint64(p.size())).Offset(uint64(p.offset()))
	return b
}

func (b SelectBuilder) Limit(n uint64) SelectBuilder {
	b.data = b.data.Limit(n)
	return b
}

func (b SelectBuilder) Offset(n uint64) SelectBuilder {
	b.data = b.data.Offset(n)
	return b
}

func (b SelectBuilder) Suffix(sql string, args ...any) SelectBuilder {
	b.data = b.data.Suffix(sql, args...)
	return b
}

func (b SelectBuilder) WithCTE(name, sql string, args ...any) SelectBuilder {
	b.ctes = append(b.ctes, CTE{name: name, sql: sql, args: args})
	return b
}

func (b SelectBuilder) WithSelectCTE(name string, sb SelectBuilder) SelectBuilder {
	sql, args, err := sb.ToSQL()
	if err != nil {
		return b
	}
	return b.WithCTE(name, sql, args...)
}

func (b SelectBuilder) Union(other SelectBuilder) SelectBuilder {
	b.data = b.data.Union("UNION", false, other.data)
	return b
}

func (b SelectBuilder) UnionAll(other SelectBuilder) SelectBuilder {
	b.data = b.data.Union("UNION", true, other.data)
	return b
}

func (b SelectBuilder) Intersect(other SelectBuilder) SelectBuilder {
	b.data = b.data.Union("INTERSECT", false, other.data)
	return b
}

func (b SelectBuilder) IntersectAll(other SelectBuilder) SelectBuilder {
	b.data = b.data.Union("INTERSECT", true, other.data)
	return b
}

func (b SelectBuilder) Except(other SelectBuilder) SelectBuilder {
	b.data = b.data.Union("EXCEPT", false, other.data)
	return b
}

func (b SelectBuilder) ExceptAll(other SelectBuilder) SelectBuilder {
	b.data = b.data.Union("EXCEPT", true, other.data)
	return b
}

// SoftDelete adds WHERE deleted_at IS NULL to exclude soft-deleted rows.
func (b SelectBuilder) SoftDelete() SelectBuilder {
	return b.Where(Cond.IsNull("deleted_at"))
}

func (b SelectBuilder) RemoveLimit() SelectBuilder {
	b.data = b.data.RemoveLimit()
	return b
}

func (b SelectBuilder) RemoveOffset() SelectBuilder {
	b.data = b.data.RemoveOffset()
	return b
}

// ToSQL returns the generated SQL string and bound arguments.
func (b SelectBuilder) ToSQL() (string, []any, error) {
	mainSQL, mainArgs, err := b.data.ToSQL(questionPlaceholder)
	if err != nil {
		return "", nil, err
	}

	var finalSQL string
	var finalArgs []any
	if len(b.ctes) == 0 {
		finalSQL, finalArgs = mainSQL, mainArgs
	} else {
		withClause, withArgs := buildWithClause(b.ctes)
		finalSQL, finalArgs = prependWithClause(withClause, withArgs, mainSQL, mainArgs)
	}
	finalSQL, finalArgs = b.ec.render(finalSQL, finalArgs)
	return finalSQL, finalArgs, nil
}

// ── Execution methods ────────────────────────────────────────

// One executes the query and scans a single row into dest.
// When no columns have been selected, they are inferred from dest's db: tags.
func (b SelectBuilder) One(ctx context.Context, dest any) error {
	if len(b.data.columns) == 0 {
		b.data.columns = columnTagsMode(dest, b.ec.snakeCase)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("select.One build: %w", err)
	}
	b.ec.log(ctx, "select.One", query, args)
	if err := b.ec.ext.GetContext(ctx, dest, query, args...); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return b.ec.wrapErr("select.One", err, query, args)
	}
	return nil
}

// All executes the query and scans all rows into dest.
// When no columns have been selected, they are inferred from dest's db: tags.
func (b SelectBuilder) All(ctx context.Context, dest any) error {
	if len(b.data.columns) == 0 {
		typ := reflect.TypeOf(dest)
		for typ.Kind() == reflect.Ptr {
			typ = typ.Elem()
		}
		if typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		b.data.columns = columnTagsTypeMode(typ, b.ec.snakeCase)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("select.All build: %w", err)
	}
	b.ec.log(ctx, "select.All", query, args)
	if err := b.ec.ext.SelectContext(ctx, dest, query, args...); err != nil {
		return b.ec.wrapErr("select.All", err, query, args)
	}
	return nil
}

// Count clones the builder, replaces columns with COUNT(*),
// removes ORDER BY, LIMIT, and OFFSET, then returns the total count.
func (b SelectBuilder) Count(ctx context.Context) (int, error) {
	countData := b.data
	countData.columns = []string{"COUNT(*)"}
	countData.orderBy = nil
	countData.limit = nil
	countData.offset = nil

	countBuilder := SelectBuilder{
		ec:        b.ec,
		data:      countData,
		ctes:      b.ctes,
		allowSort: b.allowSort,
	}

	query, args, err := countBuilder.ToSQL()
	if err != nil {
		return 0, fmt.Errorf("select.Count build: %w", err)
	}
	b.ec.log(ctx, "select.Count", query, args)
	var n int
	if err := b.ec.ext.GetContext(ctx, &n, query, args...); err != nil {
		return 0, b.ec.wrapErr("select.Count", err, query, args)
	}
	return n, nil
}

// CountDistinct executes COUNT(DISTINCT column) over b, removing ORDER BY, LIMIT, and OFFSET.
func (b SelectBuilder) CountDistinct(ctx context.Context, column string) (int, error) {
	d := b.data
	d.columns = []string{"COUNT(DISTINCT " + column + ")"}
	d.orderBy = nil
	d.limit = nil
	d.offset = nil
	q := SelectBuilder{ec: b.ec, data: d, ctes: b.ctes, allowSort: b.allowSort}
	query, args, err := q.ToSQL()
	if err != nil {
		return 0, fmt.Errorf("select.CountDistinct build: %w", err)
	}
	b.ec.log(ctx, "select.CountDistinct", query, args)
	var n int
	if err := b.ec.ext.GetContext(ctx, &n, query, args...); err != nil {
		return 0, b.ec.wrapErr("select.CountDistinct", err, query, args)
	}
	return n, nil
}

// Exists wraps the query in SELECT EXISTS (…) and returns the boolean result.
func (b SelectBuilder) Exists(ctx context.Context) (bool, error) {
	inner, args, err := b.ToSQL()
	if err != nil {
		return false, fmt.Errorf("select.Exists build: %w", err)
	}
	query := "SELECT EXISTS (" + inner + ")"
	b.ec.log(ctx, "select.Exists", query, args)
	var exists bool
	if err := b.ec.ext.GetContext(ctx, &exists, query, args...); err != nil {
		return false, b.ec.wrapErr("select.Exists", err, query, args)
	}
	return exists, nil
}

// Each executes the query and calls fn for every row.
func (b SelectBuilder) Each(ctx context.Context, fn func(*sqlx.Rows) error) error {
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("select.Each build: %w", err)
	}
	b.ec.log(ctx, "select.Each", query, args)
	rows, err := b.ec.ext.QueryxContext(ctx, query, args...)
	if err != nil {
		return b.ec.wrapErr("select.Each", err, query, args)
	}
	defer rows.Close()
	for rows.Next() {
		if err := fn(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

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
