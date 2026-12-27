package xdb

import (
	"context"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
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
