package xdb

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// ─────────────────────────────────────────────────────────────
// InsertBuilder
// ─────────────────────────────────────────────────────────────

// InsertBuilder is an immutable INSERT query builder.
type InsertBuilder struct {
	ec   execContext
	data insertData
}

func (b InsertBuilder) Columns(cols ...string) InsertBuilder {
	b.data = b.data.Columns(cols...)
	return b
}

func (b InsertBuilder) Values(vals ...any) InsertBuilder {
	b.data = b.data.Values(vals...)
	return b
}

func (b InsertBuilder) SetMap(m map[string]any) InsertBuilder {
	b.data = b.data.SetMap(m)
	return b
}

// BatchSize sets the maximum number of rows per INSERT statement.
// When set, Exec splits the rows into chunks and executes separate
// INSERT statements, combining the total rows affected.
// Negative values are clamped to 0 (no batching).
func (b InsertBuilder) BatchSize(n int) InsertBuilder {
	if n < 0 {
		n = 0
	}
	b.data = b.data.BatchSize(n)
	return b
}

// Select replaces VALUES with a SELECT subquery (INSERT ... SELECT).
// The SELECT must return columns matching the insert columns.
func (b InsertBuilder) Select(sb SelectBuilder) InsertBuilder {
	cp := sb.data
	b.data.selectQuery = &cp
	b.data.values = nil
	b.data.setMap = nil
	return b
}

func (b InsertBuilder) OnConflict(clause string) InsertBuilder {
	b.data = b.data.Suffix(b.ec.conflictKeyword() + " " + clause)
	return b
}

// OnConflictDoNothing appends ON CONFLICT ... DO NOTHING on PostgreSQL/SQLite.
// On MySQL it renders INSERT IGNORE, which ignores all conflicts and some other errors.
func (b InsertBuilder) OnConflictDoNothing(cols ...string) InsertBuilder {
	if b.ec.driverName == "mysql" || b.ec.driverName == "mariadb" {
		b.data = b.data.Ignore()
		return b
	}
	clause := "DO NOTHING"
	if len(cols) > 0 {
		clause = "(" + strings.Join(cols, ", ") + ") DO NOTHING"
	}
	return b.OnConflict(clause)
}

// OnConflictDoUpdate appends a typed upsert clause.
// PostgreSQL/SQLite render ON CONFLICT (...) DO UPDATE SET col = EXCLUDED.col;
// MySQL renders ON DUPLICATE KEY UPDATE col = VALUES(col). When updateCols is
// empty, all inserted columns except conflictCols are updated.
func (b InsertBuilder) OnConflictDoUpdate(conflictCols []string, updateCols ...string) InsertBuilder {
	if len(updateCols) == 0 {
		conflicts := make(map[string]bool, len(conflictCols))
		for _, c := range conflictCols {
			conflicts[c] = true
		}
		for _, c := range b.data.InsertColumns() {
			if !conflicts[c] {
				updateCols = append(updateCols, c)
			}
		}
		if len(updateCols) == 0 {
			updateCols = append([]string(nil), conflictCols...)
		}
	}
	if b.ec.driverName == "mysql" || b.ec.driverName == "mariadb" {
		sets := make([]string, len(updateCols))
		for i, col := range updateCols {
			sets[i] = col + " = VALUES(" + col + ")"
		}
		return b.OnConflict("UPDATE " + strings.Join(sets, ", "))
	}
	var clause strings.Builder
	if len(conflictCols) > 0 {
		clause.WriteString("(")
		clause.WriteString(strings.Join(conflictCols, ", "))
		clause.WriteString(") ")
	}
	clause.WriteString("DO UPDATE SET ")
	sets := make([]string, len(updateCols))
	for i, col := range updateCols {
		sets[i] = col + " = EXCLUDED." + col
	}
	clause.WriteString(strings.Join(sets, ", "))
	return b.OnConflict(clause.String())
}

func (b InsertBuilder) Returning(cols ...string) InsertBuilder {
	b.data = b.data.Suffix("RETURNING " + strings.Join(cols, ", "))
	return b
}

func (b InsertBuilder) Exec(ctx context.Context) (int64, error) {
	bs := b.data.batchSize

	// No batching or not enough rows — execute as one statement.
	if bs <= 0 || len(b.data.values) <= bs {
		return b.execSingle(ctx)
	}

	// Batch: split values into chunks.
	var total int64
	all := b.data.values
	for i := 0; i < len(all); i += bs {
		end := i + bs
		if end > len(all) {
			end = len(all)
		}
		chunk := b
		chunk.data.values = all[i:end]
		n, err := chunk.execSingle(ctx)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

func (b InsertBuilder) execSingle(ctx context.Context) (int64, error) {
	query, args, err := b.ToSQL()
	if err != nil {
		return 0, fmt.Errorf("insert.Exec build: %w", err)
	}
	b.ec.log(ctx, "insert.Exec", query, args)
	res, err := b.ec.ext.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, b.ec.wrapErr("insert.Exec", err, query, args)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// InsertGetID inserts one row and returns the generated id column.
// PostgreSQL uses RETURNING id; MySQL and SQLite use LastInsertId.
func (b InsertBuilder) InsertGetID(ctx context.Context) (int64, error) {
	return b.InsertGetIDColumn(ctx, "id")
}

// InsertGetIDColumn is InsertGetID for a generated column not named id.
func (b InsertBuilder) InsertGetIDColumn(ctx context.Context, column string) (int64, error) {
	if column == "" {
		column = "id"
	}
	if b.ec.driverName == "postgres" {
		var id int64
		if err := b.Returning(column).One(ctx, &id); err != nil {
			return 0, err
		}
		return id, nil
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return 0, fmt.Errorf("insert.InsertGetID build: %w", err)
	}
	b.ec.log(ctx, "insert.InsertGetID", query, args)
	res, err := b.ec.ext.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, b.ec.wrapErr("insert.InsertGetID", err, query, args)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("insert.InsertGetID: %w", err)
	}
	return id, nil
}

func (b InsertBuilder) One(ctx context.Context, dest any) error {
	if !b.ec.supportsReturning() {
		return fmt.Errorf("insert.One: driver %q does not support RETURNING", b.ec.driverName)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("insert.One build: %w", err)
	}
	b.ec.log(ctx, "insert.One", query, args)
	if err := b.ec.ext.GetContext(ctx, dest, query, args...); err != nil {
		return b.ec.wrapErr("insert.One", err, query, args)
	}
	return nil
}

// All executes the INSERT ... RETURNING query and scans all returned rows into dest.
func (b InsertBuilder) All(ctx context.Context, dest any) error {
	if !b.ec.supportsReturning() {
		return fmt.Errorf("insert.All: driver %q does not support RETURNING", b.ec.driverName)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("insert.All build: %w", err)
	}
	b.ec.log(ctx, "insert.All", query, args)
	if err := b.ec.ext.SelectContext(ctx, dest, query, args...); err != nil {
		return b.ec.wrapErr("insert.All", err, query, args)
	}
	return nil
}

func (b InsertBuilder) ToSQL() (string, []any, error) {
	sql, args, err := b.data.ToSQL(questionPlaceholder)
	if err != nil {
		return "", nil, err
	}
	sql, args = b.ec.render(sql, args)
	return sql, args, nil
}

// ─────────────────────────────────────────────────────────────
// UpdateBuilder
// ─────────────────────────────────────────────────────────────

type UpdateBuilder struct {
	ec   execContext
	data updateData
}

func (b UpdateBuilder) Set(col string, val any) UpdateBuilder {
	b.data = b.data.Set(col, val)
	return b
}

func (b UpdateBuilder) SetMap(m map[string]any) UpdateBuilder {
	b.data = b.data.SetMap(m)
	return b
}

func (b UpdateBuilder) SetExpr(col, expr string, args ...any) UpdateBuilder {
	b.data = b.data.SetExpr(col, expr, args...)
	return b
}

// From adds a FROM clause to the UPDATE for joining additional tables.
func (b UpdateBuilder) From(tables ...string) UpdateBuilder {
	b.data = b.data.From(tables...)
	return b
}

// Increment adds by to col using col = col + ?.
func (b UpdateBuilder) Increment(col string, by any) UpdateBuilder {
	return b.SetExpr(col, col+" + ?", by)
}

// Decrement subtracts by from col using col = col - ?.
func (b UpdateBuilder) Decrement(col string, by any) UpdateBuilder {
	return b.SetExpr(col, col+" - ?", by)
}

func (b UpdateBuilder) Where(pred Predicate) UpdateBuilder {
	b.data = b.data.Where(pred)
	return b
}

func (b UpdateBuilder) OrderBy(col string, dir SortDir) UpdateBuilder {
	b.data = b.data.OrderBy(col + " " + string(dir))
	return b
}

// OrderByRaw appends a raw ORDER BY expression with bound arguments.
func (b UpdateBuilder) OrderByRaw(sql string, args ...any) UpdateBuilder {
	b.data = b.data.OrderByRaw(sql, args...)
	return b
}

func (b UpdateBuilder) Limit(n uint64) UpdateBuilder {
	b.data = b.data.Limit(n)
	return b
}

func (b UpdateBuilder) WhereIf(cond bool, pred Predicate) UpdateBuilder {
	if cond {
		b.data = b.data.Where(pred)
	}
	return b
}

func (b UpdateBuilder) Returning(cols ...string) UpdateBuilder {
	b.data = b.data.Suffix("RETURNING " + strings.Join(cols, ", "))
	return b
}

func (b UpdateBuilder) Exec(ctx context.Context) (int64, error) {
	query, args, err := b.ToSQL()
	if err != nil {
		return 0, fmt.Errorf("update.Exec build: %w", err)
	}
	b.ec.log(ctx, "update.Exec", query, args)
	res, err := b.ec.ext.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, b.ec.wrapErr("update.Exec", err, query, args)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (b UpdateBuilder) ExecMustAffect(ctx context.Context) error {
	n, err := b.Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNoRows
	}
	return nil
}

func (b UpdateBuilder) One(ctx context.Context, dest any) error {
	if !b.ec.supportsReturning() {
		return fmt.Errorf("update.One: driver %q does not support RETURNING", b.ec.driverName)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("update.One build: %w", err)
	}
	b.ec.log(ctx, "update.One", query, args)
	if err := b.ec.ext.GetContext(ctx, dest, query, args...); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return b.ec.wrapErr("update.One", err, query, args)
	}
	return nil
}

// All executes the UPDATE ... RETURNING query and scans all returned rows into dest.
func (b UpdateBuilder) All(ctx context.Context, dest any) error {
	if !b.ec.supportsReturning() {
		return fmt.Errorf("update.All: driver %q does not support RETURNING", b.ec.driverName)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("update.All build: %w", err)
	}
	b.ec.log(ctx, "update.All", query, args)
	if err := b.ec.ext.SelectContext(ctx, dest, query, args...); err != nil {
		return b.ec.wrapErr("update.All", err, query, args)
	}
	return nil
}

func (b UpdateBuilder) ToSQL() (string, []any, error) {
	sql, args, err := b.data.ToSQL(questionPlaceholder)
	if err != nil {
		return "", nil, err
	}
	sql, args = b.ec.render(sql, args)
	return sql, args, nil
}

// ─────────────────────────────────────────────────────────────
// DeleteBuilder
// ─────────────────────────────────────────────────────────────

type DeleteBuilder struct {
	ec   execContext
	data deleteData
}

func (b DeleteBuilder) Where(pred Predicate) DeleteBuilder {
	b.data = b.data.Where(pred)
	return b
}

func (b DeleteBuilder) OrderBy(col string, dir SortDir) DeleteBuilder {
	b.data = b.data.OrderBy(col + " " + string(dir))
	return b
}

// OrderByRaw appends a raw ORDER BY expression with bound arguments.
func (b DeleteBuilder) OrderByRaw(sql string, args ...any) DeleteBuilder {
	b.data = b.data.OrderByRaw(sql, args...)
	return b
}

func (b DeleteBuilder) Limit(n uint64) DeleteBuilder {
	b.data = b.data.Limit(n)
	return b
}

func (b DeleteBuilder) WhereIf(cond bool, pred Predicate) DeleteBuilder {
	if cond {
		b.data = b.data.Where(pred)
	}
	return b
}

func (b DeleteBuilder) Returning(cols ...string) DeleteBuilder {
	b.data = b.data.Suffix("RETURNING " + strings.Join(cols, ", "))
	return b
}

func (b DeleteBuilder) Exec(ctx context.Context) (int64, error) {
	query, args, err := b.ToSQL()
	if err != nil {
		return 0, fmt.Errorf("delete.Exec build: %w", err)
	}
	b.ec.log(ctx, "delete.Exec", query, args)
	res, err := b.ec.ext.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, b.ec.wrapErr("delete.Exec", err, query, args)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (b DeleteBuilder) ExecMustAffect(ctx context.Context) error {
	n, err := b.Exec(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNoRows
	}
	return nil
}

// One executes DELETE ... RETURNING and scans the first returned row into dest.
func (b DeleteBuilder) One(ctx context.Context, dest any) error {
	if !b.ec.supportsReturning() {
		return fmt.Errorf("delete.One: driver %q does not support RETURNING", b.ec.driverName)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("delete.One build: %w", err)
	}
	b.ec.log(ctx, "delete.One", query, args)
	if err := b.ec.ext.GetContext(ctx, dest, query, args...); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return b.ec.wrapErr("delete.One", err, query, args)
	}
	return nil
}

// All executes DELETE ... RETURNING and scans all returned rows into dest.
func (b DeleteBuilder) All(ctx context.Context, dest any) error {
	if !b.ec.supportsReturning() {
		return fmt.Errorf("delete.All: driver %q does not support RETURNING", b.ec.driverName)
	}
	query, args, err := b.ToSQL()
	if err != nil {
		return fmt.Errorf("delete.All build: %w", err)
	}
	b.ec.log(ctx, "delete.All", query, args)
	if err := b.ec.ext.SelectContext(ctx, dest, query, args...); err != nil {
		return b.ec.wrapErr("delete.All", err, query, args)
	}
	return nil
}

func (b DeleteBuilder) ToSQL() (string, []any, error) {
	sql, args, err := b.data.ToSQL(questionPlaceholder)
	if err != nil {
		return "", nil, err
	}
	sql, args = b.ec.render(sql, args)
	return sql, args, nil
}

func updateOrInsert(ctx context.Context, ec execContext, table string, attributes, values map[string]any) error {
	if len(attributes) == 0 {
		return fmt.Errorf("updateOrInsert: at least one attribute is required")
	}
	keys := make([]string, 0, len(attributes))
	for k := range attributes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	existsBuilder := SelectBuilder{ec: ec, data: selectData{columns: []string{"1"}, from: table}}
	for _, k := range keys {
		existsBuilder = existsBuilder.Where(Cond.Eq(k, attributes[k]))
	}
	exists, err := existsBuilder.Exists(ctx)
	if err != nil {
		return err
	}
	if exists {
		if len(values) == 0 {
			return nil
		}
		ub := UpdateBuilder{ec: ec, data: updateData{table: table}}
		for _, k := range keys {
			ub = ub.Where(Cond.Eq(k, attributes[k]))
		}
		_, err := ub.SetMap(values).Exec(ctx)
		return err
	}

	row := make(map[string]any, len(attributes)+len(values))
	for k, v := range attributes {
		row[k] = v
	}
	for k, v := range values {
		row[k] = v
	}
	_, err = (InsertBuilder{ec: ec, data: insertData{table: table}}).SetMap(row).Exec(ctx)
	return err
}

func truncate(ctx context.Context, ec execContext, table string) error {
	if table == "" {
		return fmt.Errorf("truncate: table is required")
	}
	query := "TRUNCATE TABLE " + table
	switch ec.driverName {
	case "postgres":
		query = "TRUNCATE TABLE " + table + " RESTART IDENTITY"
	case "sqlite3":
		query = "DELETE FROM " + table
	}
	ec.log(ctx, "truncate", query, nil)
	if _, err := ec.ext.ExecContext(ctx, query); err != nil {
		return ec.wrapErr("truncate", err, query, nil)
	}
	if ec.driverName == "sqlite3" {
		_, _ = ec.ext.ExecContext(ctx, "DELETE FROM sqlite_sequence WHERE name = ?", table)
	}
	return nil
}
