package xdb

import (
	"context"
	"fmt"
	"reflect"
	"strings"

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

// ── Lock strengths ──────────────────────────────────────

const (
	LockUpdate      = "UPDATE"
	LockNoKeyUpdate = "NO KEY UPDATE"
	LockShare       = "SHARE"
	LockKeyShare    = "KEY SHARE"
)

// ── Lock wait options ───────────────────────────────────

const (
	LockNoWait     = "NOWAIT"
	LockSkipLocked = "SKIP LOCKED"
)

// LockBuilder builds a FOR UPDATE / FOR SHARE clause.
// Create one with ForUpdate(), ForNoKeyUpdate(), ForShare(), or forKeyShare(),
// then optionally chain .SkipLocked(), .NoWait(), or .Of(tables...).
//
// Usage:
//
//	db.Select("*").From("orders").Lock(ForUpdate().SkipLocked()).All(ctx, &results)
type LockBuilder struct {
	strength string
	wait     string
	tables   []string
}

func ForUpdate() LockBuilder      { return LockBuilder{strength: LockUpdate} }
func ForNoKeyUpdate() LockBuilder { return LockBuilder{strength: LockNoKeyUpdate} }
func ForShare() LockBuilder       { return LockBuilder{strength: LockShare} }
func forKeyShare() LockBuilder    { return LockBuilder{strength: LockKeyShare} }

func (lb LockBuilder) SkipLocked() LockBuilder { lb.wait = LockSkipLocked; return lb }
func (lb LockBuilder) NoWait() LockBuilder     { lb.wait = LockNoWait; return lb }

// Of restricts the row lock to specific tables.
func (lb LockBuilder) Of(tables ...string) LockBuilder {
	lb.tables = tables
	return lb
}

func (lb LockBuilder) String() string {
	s := "FOR " + lb.strength
	if len(lb.tables) > 0 {
		s += " OF " + formatIdentList(lb.tables)
	}
	if lb.wait != "" {
		s += " " + lb.wait
	}
	return s
}

func formatIdentList(idents []string) string {
	if len(idents) == 0 {
		return ""
	}
	s := idents[0]
	for _, id := range idents[1:] {
		s += ", " + id
	}
	return s
}

// Lock applies a locking clause (FOR UPDATE / FOR SHARE etc.) to the query.
//
//	results := []Order{}
//	err := db.Select("*").From("orders").Lock(ForUpdate().SkipLocked()).All(ctx, &results)
func (b SelectBuilder) Lock(lb LockBuilder) SelectBuilder {
	return b.Suffix(lb.String())
}

// Ensure LockBuilder is usable in fmt.Stringer contexts.
var _ fmt.Stringer = LockBuilder{}

// CTE represents a single Common Table Expression (WITH clause).
type CTE struct {
	name string
	sql  string
	args []any
}

// CTEBuilder accumulates CTEs before being attached to a SelectBuilder.
// It maintains immutability by returning a new CTEBuilder on each operation.
type CTEBuilder struct {
	ec   execContext
	ctes []CTE
}

// WithCTE adds a CTE with a raw SQL definition.
func (b CTEBuilder) WithCTE(name, sql string, args ...any) CTEBuilder {
	ctes := make([]CTE, len(b.ctes)+1)
	copy(ctes, b.ctes)
	ctes[len(b.ctes)] = CTE{name: name, sql: sql, args: args}
	return CTEBuilder{ec: b.ec, ctes: ctes}
}

// WithSelectCTE adds a CTE built from a SelectBuilder.
func (b CTEBuilder) WithSelectCTE(name string, sb SelectBuilder) CTEBuilder {
	sql, args, err := sb.ToSQL()
	if err != nil {
		return b
	}
	return b.WithCTE(name, sql, args...)
}

// Select begins a SELECT query with the accumulated CTEs.
func (b CTEBuilder) Select(cols ...string) SelectBuilder {
	return SelectBuilder{
		ec:   b.ec,
		ctes: b.ctes,
		data: selectData{columns: cols},
	}
}

// ─────────────────────────────────────────────────────────────

// NewCTEBuilder creates a fresh CTEBuilder to start defining CTEs.
func NewCTEBuilder() CTEBuilder {
	return CTEBuilder{}
}

// ─────────────────────────────────────────────────────────────
// SelectBuilder CTE integration
// ─────────────────────────────────────────────────────────────

// buildWithClause constructs the WITH clause prefix from accumulated CTEs.
func buildWithClause(ctes []CTE) (string, []any) {
	if len(ctes) == 0 {
		return "", []any{}
	}

	var buf strings.Builder
	var allArgs []any

	buf.WriteString("WITH ")
	for i, cte := range ctes {
		if i > 0 {
			buf.WriteString(", ")
		}
		buf.WriteString(cte.name)
		buf.WriteString(" AS (")
		buf.WriteString(cte.sql)
		buf.WriteString(")")
		allArgs = append(allArgs, cte.args...)
	}
	buf.WriteString(" ")

	return buf.String(), allArgs
}

// prependWithClause prepends the WITH clause to the main SQL query.
func prependWithClause(withClause string, withArgs []any, mainSQL string, mainArgs []any) (string, []any) {
	if withClause == "" {
		return mainSQL, mainArgs
	}

	allArgs := make([]any, 0, len(withArgs)+len(mainArgs))
	allArgs = append(allArgs, withArgs...)
	allArgs = append(allArgs, mainArgs...)

	return withClause + mainSQL, allArgs
}

func compileSubSelect(b SelectBuilder) (string, []any) {
	mainSQL, mainArgs, _ := b.data.ToSQL(questionPlaceholder)
	if len(b.ctes) == 0 {
		return mainSQL, mainArgs
	}
	withClause, withArgs := buildWithClause(b.ctes)
	return prependWithClause(withClause, withArgs, mainSQL, mainArgs)
}
