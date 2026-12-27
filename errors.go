package xdb

import (
	"errors"
	"fmt"
	"strings"
)

// Sentinel errors returned by the query builder execution methods.
// Callers use errors.Is() to distinguish them.
var (
	// ErrNotFound is returned when GetContext finds no matching row.
	ErrNotFound = errors.New("not found")

	// ErrNoRows is returned by ExecMustAffect when 0 rows were changed.
	ErrNoRows = errors.New("no rows affected")

	// ErrMultipleRows is returned by Sole when more than one row matches.
	ErrMultipleRows = errors.New("multiple rows returned")

	// ErrDuplicateKey is returned when an insert/update violates a unique constraint.
	ErrDuplicateKey = errors.New("duplicate key")

	// ErrForeignKeyViolation is returned when a reference violates a foreign key constraint.
	ErrForeignKeyViolation = errors.New("foreign key violation")

	// ErrSerialization is returned when a transaction fails due to concurrent access
	// (deadlock, serialization failure, etc.).
	ErrSerialization = errors.New("serialization failure")

	// ErrDeadlock is an alias for ErrSerialization.
	ErrDeadlock = ErrSerialization

	// ErrLockTimeout is returned when a lock wait times out or SQLite reports the database as busy.
	ErrLockTimeout = errors.New("lock timeout")

	// ErrCheckViolation is returned when a check constraint is violated.
	ErrCheckViolation = errors.New("check violation")

	// ErrNotNullViolation is returned when a NOT NULL constraint is violated.
	ErrNotNullViolation = errors.New("not null violation")

	// ErrConnection is returned for connection-level failures such as refused or dropped connections.
	ErrConnection = errors.New("connection failure")

	// ErrMissingWhereClause is returned when a DELETE has no WHERE clause.
	ErrMissingWhereClause = errors.New("missing WHERE clause")
)

// QueryError wraps an error with the query SQL and arguments that caused it.
// Use errors.Is() and errors.As() to inspect the wrapped error.
type QueryError struct {
	Op   string
	SQL  string
	Args []any
	Err  error
}

func (e *QueryError) Error() string {
	return fmt.Sprintf("%s: %v\nquery: %s\nargs: %v", e.Op, e.Err, e.SQL, e.Args)
}

func (e *QueryError) Unwrap() error { return e.Err }

// translateError maps driver-specific error strings to sentinel errors.
// Supported drivers: postgres (lib/pq), mysql, sqlite3.
func translateError(err error) error {
	if err == nil {
		return nil
	}
	s := err.Error()

	// PostgreSQL (lib/pq)
	if containsAny(s, "duplicate key", "duplicate key value", "UNIQUE constraint", "Duplicate entry") {
		return ErrDuplicateKey
	}
	if containsAny(s, "foreign key constraint", "violates foreign key constraint",
		"FOREIGN KEY constraint failed", "a foreign key constraint fails") {
		return ErrForeignKeyViolation
	}
	if containsAny(s, "could not serialize access", "deadlock detected",
		"Deadlock found", "serialization failure") {
		return ErrSerialization
	}
	if containsAny(s, "check constraint", "CHECK constraint failed",
		"violates check constraint") {
		return ErrCheckViolation
	}
	if containsAny(s, "not-null constraint", "NOT NULL constraint failed",
		"cannot be null") {
		return ErrNotNullViolation
	}
	if containsAny(s, "lock timeout", "Lock wait timeout", "canceling statement due to lock timeout",
		"database is locked", "database is busy", "database table is locked") {
		return ErrLockTimeout
	}
	if containsAny(s, "connection refused", "connection reset", "broken pipe",
		"bad connection", "server closed the connection", "connection timed out") {
		return ErrConnection
	}

	return err
}

func containsAny(s string, substrs ...string) bool {
	for _, sub := range substrs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}
