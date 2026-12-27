package xdb

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/jmoiron/sqlx/reflectx"
)

// TxDB mirrors *DB but all operations run inside the same transaction.
// Obtained exclusively via DB.Tx().
type TransactionEventKind int

const (
	TransactionBegin TransactionEventKind = iota
	TransactionCommit
	TransactionRollback
	TransactionSavepoint
	TransactionSavepointRelease
	TransactionSavepointRollback
)

// TransactionEvent describes a transaction lifecycle event.
type TransactionEvent struct {
	Kind     TransactionEventKind
	Depth    int
	Err      error
	Duration time.Duration
}

// TransactionObserver receives transaction lifecycle events.
type TransactionObserver func(TransactionEvent)

type TxDB struct {
	tx          *sqlx.Tx
	ec          execContext
	savepoint   int
	depth       int
	ctx         context.Context
	observers   []TransactionObserver
	afterCommit []func(context.Context) error
}

// AfterCommit registers fn to run after the outermost transaction commits.
// Callbacks registered in a nested savepoint are discarded if that savepoint
// rolls back.
func (t *TxDB) AfterCommit(fn func(context.Context) error) {
	t.afterCommit = append(t.afterCommit, fn)
}

func (t *TxDB) notify(kind TransactionEventKind, err error) {
	t.notifyDepth(kind, t.depth, err)
}

func (t *TxDB) notifyDepth(kind TransactionEventKind, depth int, err error) {
	for _, o := range t.observers {
		if o != nil {
			o(TransactionEvent{Kind: kind, Depth: depth, Err: err})
		}
	}
}

// Tx runs fn in a nested savepoint on the transaction, rolling the savepoint back
// on error or panic and releasing it on success.
func (t *TxDB) baseEc() execContext {
	ec := t.ec
	if ec.ext == nil {
		ec.ext = t.tx
	}
	return ec
}

func (t *TxDB) Tx(ctx context.Context, fn func(*TxDB) error) error {
	depth := t.depth
	if depth == 0 {
		depth = 1
	}
	depth++
	t.notifyDepth(TransactionSavepoint, depth, nil)
	t.savepoint++
	name := fmt.Sprintf("xdb_sp_%d", t.savepoint)
	if _, err := t.tx.ExecContext(ctx, "SAVEPOINT "+name); err != nil {
		t.savepoint--
		t.notifyDepth(TransactionSavepointRollback, depth, err)
		return fmt.Errorf("savepoint: %w", err)
	}
	childCtx := t.ctx
	if childCtx == nil {
		childCtx = ctx
	}
	child := &TxDB{tx: t.tx, ec: t.ec, savepoint: t.savepoint, depth: depth, ctx: childCtx, observers: t.observers}
	defer func() {
		if p := recover(); p != nil {
			_, _ = t.tx.ExecContext(context.Background(), "ROLLBACK TO SAVEPOINT "+name)
			_, _ = t.tx.ExecContext(context.Background(), "RELEASE SAVEPOINT "+name)
			child.notify(TransactionSavepointRollback, fmt.Errorf("panic: %v", p))
			panic(p)
		}
	}()
	if err := fn(child); err != nil {
		if _, rbErr := t.tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); rbErr != nil {
			child.notify(TransactionSavepointRollback, rbErr)
			return fmt.Errorf("savepoint rollback (%v) after: %w", rbErr, err)
		}
		_, _ = t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name)
		child.notify(TransactionSavepointRollback, err)
		return err
	}
	if _, err := t.tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name); err != nil {
		child.notify(TransactionSavepointRollback, err)
		return fmt.Errorf("savepoint release: %w", err)
	}
	t.afterCommit = append(t.afterCommit, child.afterCommit...)
	child.notify(TransactionSavepointRelease, nil)
	return nil
}

// Select starts a SELECT builder on the transaction.
func (t *TxDB) Select(cols ...string) SelectBuilder {
	ec := t.baseEc()
	return SelectBuilder{ec: ec, data: selectData{columns: cols}}
}

// CTE starts a CTE builder on the transaction.
func (t *TxDB) CTE() CTEBuilder {
	ec := t.baseEc()
	return CTEBuilder{ec: ec, ctes: []CTE{}}
}

// Insert starts an INSERT builder on the transaction.
func (t *TxDB) Insert(table string) InsertBuilder {
	ec := t.baseEc()
	return InsertBuilder{ec: ec, data: insertData{table: table}}
}

// Update starts an UPDATE builder on the transaction.
func (t *TxDB) Update(table string) UpdateBuilder {
	ec := t.baseEc()
	return UpdateBuilder{ec: ec, data: updateData{table: table}}
}

// Delete starts a DELETE builder on the transaction.
func (t *TxDB) Delete(table string) DeleteBuilder {
	ec := t.baseEc()
	return DeleteBuilder{ec: ec, data: deleteData{table: table}}
}

// UpdateOrInsert runs DB.UpdateOrInsert on the transaction.
func (t *TxDB) UpdateOrInsert(ctx context.Context, table string, attributes, values map[string]any) error {
	ec := t.baseEc()
	return updateOrInsert(ctx, ec, table, attributes, values)
}

// Truncate runs DB.Truncate on the transaction.
func (t *TxDB) Truncate(ctx context.Context, table string) error {
	ec := t.baseEc()
	return truncate(ctx, ec, table)
}

// RawOne executes rawSQL on the transaction and scans a single row into dest.
func (t *TxDB) RawOne(ctx context.Context, dest any, rawSQL string, args ...any) error {
	ec := t.baseEc()
	return rawOne(ctx, ec, dest, rawSQL, args...)
}

// RawAll executes rawSQL on the transaction and scans all rows into dest.
func (t *TxDB) RawAll(ctx context.Context, dest any, rawSQL string, args ...any) error {
	ec := t.baseEc()
	return rawAll(ctx, ec, dest, rawSQL, args...)
}

// RawExec executes rawSQL on the transaction and returns rows affected.
func (t *TxDB) RawExec(ctx context.Context, rawSQL string, args ...any) (int64, error) {
	ec := t.baseEc()
	return rawExec(ctx, ec, rawSQL, args...)
}

// PreparedStmt is a prepared statement bound to the connection or transaction
// that prepared it.
type PreparedStmt struct {
	stmt  *sqlx.Stmt
	ec    execContext
	query string
}

func prepareStmt(ctx context.Context, ec execContext, query string) (*PreparedStmt, error) {
	ec.log(ctx, "prepare", query, nil)
	stmt, err := ec.ext.PrepareContext(ctx, query)
	if err != nil {
		return nil, ec.wrapErr("prepare", err, query, nil)
	}
	mapper := reflectx.NewMapperFunc("db", sqlx.NameMapper)
	if ec.snakeCase {
		mapper = snakeMapper()
	}
	return &PreparedStmt{
		stmt:  &sqlx.Stmt{Stmt: stmt, Mapper: mapper},
		ec:    ec,
		query: query,
	}, nil
}

// PrepareContext prepares query on the writer pool (or the active transaction
// when DB was created with WithTx).
func (d *DB) PrepareContext(ctx context.Context, query string) (*PreparedStmt, error) {
	return prepareStmt(ctx, d.ec(), query)
}

// PrepareContext prepares query on the transaction.
func (t *TxDB) PrepareContext(ctx context.Context, query string) (*PreparedStmt, error) {
	return prepareStmt(ctx, t.baseEc(), query)
}

func (s *PreparedStmt) execArgs(args []any) ([]any, error) {
	return encryptArgs(args, s.ec.encrypter)
}

// Exec executes the prepared statement.
func (s *PreparedStmt) Exec(ctx context.Context, args ...any) (sql.Result, error) {
	a, err := s.execArgs(args)
	if err != nil {
		return nil, err
	}
	s.ec.log(ctx, "prepared.Exec", s.query, args)
	res, err := s.stmt.ExecContext(ctx, a...)
	if err != nil {
		return nil, s.ec.wrapErr("prepared.Exec", err, s.query, args)
	}
	return res, nil
}

// One executes the prepared statement and scans one row into dest.
func (s *PreparedStmt) One(ctx context.Context, dest any, args ...any) error {
	a, err := s.execArgs(args)
	if err != nil {
		return err
	}
	s.ec.log(ctx, "prepared.One", s.query, args)
	if err := s.stmt.GetContext(ctx, dest, a...); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return s.ec.wrapErr("prepared.One", err, s.query, args)
	}
	return decryptDestination(dest, s.ec.encrypter)
}

// All executes the prepared statement and scans every row into dest.
func (s *PreparedStmt) All(ctx context.Context, dest any, args ...any) error {
	a, err := s.execArgs(args)
	if err != nil {
		return err
	}
	s.ec.log(ctx, "prepared.All", s.query, args)
	if err := s.stmt.SelectContext(ctx, dest, a...); err != nil {
		return s.ec.wrapErr("prepared.All", err, s.query, args)
	}
	return decryptDestination(dest, s.ec.encrypter)
}

// Queryx executes the prepared statement and returns sqlx rows.
func (s *PreparedStmt) Queryx(ctx context.Context, args ...any) (*sqlx.Rows, error) {
	a, err := s.execArgs(args)
	if err != nil {
		return nil, err
	}
	s.ec.log(ctx, "prepared.Queryx", s.query, args)
	rows, err := s.stmt.QueryxContext(ctx, a...)
	if err != nil {
		return nil, s.ec.wrapErr("prepared.Queryx", err, s.query, args)
	}
	return rows, nil
}

// Close closes the prepared statement.
func (s *PreparedStmt) Close() error {
	if s == nil || s.stmt == nil {
		return nil
	}
	if err := s.stmt.Close(); err != nil {
		return fmt.Errorf("prepared.Close: %w", err)
	}
	return nil
}

var _ = sql.ErrNoRows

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
