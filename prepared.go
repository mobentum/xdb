package xdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/jmoiron/sqlx/reflectx"
)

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
