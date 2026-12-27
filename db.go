// Package xdb provides a SQL query builder.
//
// Cond is the global condition builder for constructing WHERE predicates.
//
// Usage:
//
//	db.Select("*").From("users").Where(Cond.Eq("id", 1)).All(ctx, &users)
package xdb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/jmoiron/sqlx/reflectx"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// DBConfig holds connection-pool settings passed to New.
type DBConfig struct {
	Driver           string // "postgres" (default), "mysql", "sqlite3"
	DSN              string
	WriteDSN         string   // optional writer DSN; overrides DSN for writes/transactions/schema
	ReadDSNs         []string // optional read replica DSNs for SELECT/read helpers
	MaxOpenConns     int
	MaxIdleConns     int
	ConnMaxLifetime  time.Duration
	ConnMaxIdleTime  time.Duration
	Logger           *slog.Logger // optional; defaults to slog.Default()
	LogQueries       bool         // log all generated queries at Debug level
	SnakeCaseColumns bool         // infer snake_case column names for untagged struct fields
}

// queryExecutor is satisfied by both *sqlx.DB and *sqlx.Tx.
type queryExecutor interface {
	GetContext(ctx context.Context, dest any, query string, args ...any) error
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error)
	PrepareContext(ctx context.Context, query string) (*sql.Stmt, error)
}

// execContext carries the execution dependencies shared by all builders.
// Both *sqlx.DB (pool) and *sqlx.Tx (transaction) implement queryExecutor,
// so the same builder types work for both.
type execContext struct {
	ext        queryExecutor
	pf         placeholderFormat
	driverName string // "postgres", "mysql", "sqlite3"
	dialect    Dialect
	snakeCase  bool
	encrypter  Encrypter
	logfn      func(ctx context.Context, op, query string, args []any)
	errfn      func(op string, err error, query string, args []any) error
}

func (ec execContext) placeholder() placeholderFormat {
	if ec.pf != nil {
		return ec.pf
	}
	return questionPlaceholder
}

func (ec execContext) log(ctx context.Context, op, query string, args []any) {
	if ec.logfn != nil {
		ec.logfn(ctx, op, query, args)
	}
}

func (ec execContext) wrapErr(op string, err error, query string, args []any) error {
	translated := translateError(err)
	if ec.errfn != nil {
		return ec.errfn(op, translated, query, args)
	}
	return fmt.Errorf("%s: %w", op, translated)
}

func (ec execContext) supportsReturning() bool {
	return ec.dialect.SupportsReturning()
}

func (ec execContext) conflictKeyword() string {
	if ec.driverName == "mysql" || ec.driverName == "mariadb" {
		return "ON DUPLICATE KEY"
	}
	return "ON CONFLICT"
}

// render applies dialect-specific post-processing to builder-generated SQL,
// then substitutes placeholders. It is the single point where dialect
// differences are applied to generated queries. Raw SQL helpers (RawOne,
// RawAll, RawExec) intentionally bypass this — the caller is responsible
// for dialect-correct SQL there.
func (ec execContext) render(sql string, args []any) (string, []any) {
	switch ec.driverName {
	case "mysql", "mariadb":
		sql, args = rewriteILike(sql, args, true)
	case "sqlite3":
		// SQLite's LIKE is case-insensitive for ASCII by default and has no
		// ILIKE keyword, so the predicate's ILIKE maps to a plain LIKE.
		sql, args = rewriteILike(sql, args, false)
	}
	if strings.Contains(sql, "xdb_json_text(") {
		sql = rewriteJSONText(sql, ec.driverName)
	}
	return ec.placeholder()(sql), args
}

// rewriteILike converts `X ILIKE ?` predicates to dialect-compatible forms.
// MySQL has no ILIKE: it becomes LOWER(X) LIKE LOWER(?) and the pattern
// argument is lowercased. SQLite keeps a plain LIKE (already case-insensitive
// for ASCII). Dialects with a native ILIKE (PostgreSQL) never call this.
func rewriteILike(sql string, args []any, mysql bool) (string, []any) {
	if !strings.Contains(strings.ToUpper(sql), "ILIKE") {
		return sql, args
	}

	var buf strings.Builder
	pos := 0
	for {
		idx := indexILike(sql, pos)
		if idx < 0 {
			buf.WriteString(sql[pos:])
			break
		}

		// The column expression is the identifier immediately before ILIKE
		// (skipping the whitespace between them).
		exprEnd := idx
		for exprEnd > 0 && sql[exprEnd-1] == ' ' {
			exprEnd--
		}
		exprStart := exprEnd
		for exprStart > 0 && isIdentChar(sql[exprStart-1]) {
			exprStart--
		}
		col := sql[exprStart:exprEnd]
		buf.WriteString(sql[pos:exprStart])

		// The pattern is the ? placeholder right after ILIKE.
		q := idx + 5
		for q < len(sql) && sql[q] == ' ' {
			q++
		}
		if q >= len(sql) || sql[q] != '?' {
			buf.WriteString(sql[exprStart:q])
			pos = q
			continue
		}

		if mysql {
			argIdx := strings.Count(sql[:q+1], "?") - 1
			if argIdx >= 0 && argIdx < len(args) {
				if s, ok := args[argIdx].(string); ok {
					args[argIdx] = strings.ToLower(s)
				}
			}
			buf.WriteString("LOWER(" + col + ") LIKE LOWER(?)")
		} else {
			buf.WriteString(col + " LIKE ?")
		}
		pos = q + 1
	}
	return buf.String(), args
}

// indexILike finds the next ILIKE keyword (case-insensitive, word-bounded).
func indexILike(s string, from int) int {
	upper := strings.ToUpper(s)
	for {
		i := strings.Index(upper[from:], "ILIKE")
		if i < 0 {
			return -1
		}
		i += from
		if isWordBoundary(upper, i-1) && isWordBoundary(upper, i+5) {
			return i
		}
		from = i + 1
	}
}

func isWordBoundary(s string, i int) bool {
	if i < 0 || i >= len(s) {
		return true
	}
	return !isIdentChar(s[i])
}

func isIdentChar(c byte) bool {
	return c == '_' || c == '.' || c == '`' || c == '"' ||
		(c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// DB is the unified entry point: it wraps sqlx for execution and
// exposes builder methods for constructing queries.
type DB struct {
	db          *sqlx.DB
	readers     []*sqlx.DB
	dialect     Dialect
	pf          placeholderFormat
	logger      *slog.Logger
	logQueries  bool
	snakeCase   bool
	encrypter   Encrypter
	tracer      trace.Tracer
	observers   []TransactionObserver
	dsn         string   // stored for migration support
	txOverride  *sqlx.Tx // when set, queries use this tx instead of the pool
	forceWriter bool
}

func snakeMapper() *reflectx.Mapper {
	return reflectx.NewMapperFunc("db", ColumnName)
}

func sqlxWithMapper(db *sqlx.DB, snake bool) *sqlx.DB {
	if db == nil {
		return nil
	}
	wrapped := sqlx.NewDb(db.DB, db.DriverName())
	if snake {
		wrapped.Mapper = snakeMapper()
	} else {
		wrapped.Mapper = db.Mapper
	}
	return wrapped
}

// WithTx returns a copy of DB that routes all queries through the given transaction.
func (d *DB) WithTx(tx *sqlx.Tx) *DB {
	cp := *d
	if d.snakeCase && tx != nil {
		txCopy := *tx
		txCopy.Mapper = snakeMapper()
		tx = &txCopy
	}
	cp.txOverride = tx
	return &cp
}

func (d *DB) ecFor(ext queryExecutor) execContext {
	var wrapped queryExecutor = encryptingExecutor{inner: ext, encrypter: d.encrypter}
	if d.tracer != nil {
		wrapped = tracingExecutor{inner: wrapped, tracer: d.tracer, system: dbSystem(d.dialect.DriverName())}
	}
	return execContext{
		ext:        wrapped,
		pf:         d.pf,
		driverName: d.dialect.DriverName(),
		dialect:    d.dialect,
		snakeCase:  d.snakeCase,
		encrypter:  d.encrypter,
		logfn:      d.logQuery,
		errfn:      d.wrapErr,
	}
}

func (d *DB) ec() execContext {
	if d.txOverride != nil {
		return d.ecFor(d.txOverride)
	}
	return d.ecFor(d.db)
}

func (d *DB) readEc() execContext {
	if d.txOverride != nil || d.forceWriter || len(d.readers) == 0 {
		return d.ec()
	}
	return d.ecFor(d.readers[rand.IntN(len(d.readers))])
}

// Writer returns a copy of DB that sends every query, including SELECT/raw reads,
// to the writer pool. Use it when reading your own writes after a write outside a
// transaction (sticky reads).
func (d *DB) Writer() *DB {
	cp := *d
	cp.forceWriter = true
	return &cp
}

func openPool(driver, dsn string, cfg DBConfig) (*sqlx.DB, error) {
	db, err := sqlx.Connect(driver, dsn)
	if err != nil {
		return nil, err
	}
	if cfg.SnakeCaseColumns {
		db.Mapper = snakeMapper()
	}
	if cfg.MaxOpenConns > 0 {
		db.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		db.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime > 0 {
		db.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)
	}
	return db, nil
}

// New connects to the database specified by cfg and returns a ready *DB.
// WriteDSN overrides DSN for writes, transactions, schema work, and migrations;
// ReadDSNs open read replicas selected randomly for SELECT/read helpers outside
// a transaction. The caller must import the appropriate database driver
// (e.g. _ "github.com/lib/pq", _ "github.com/go-sql-driver/mysql", _ "github.com/mattn/go-sqlite3").
func New(cfg DBConfig) (*DB, error) {
	driver := cfg.Driver
	if driver == "" {
		driver = "postgres"
	}
	sqlDriver := driver
	if driver == "mariadb" {
		sqlDriver = "mysql"
	}
	dialect := resolveDialect(driver)
	writerDSN := cfg.DSN
	if cfg.WriteDSN != "" {
		writerDSN = cfg.WriteDSN
	}

	db, err := openPool(sqlDriver, writerDSN, cfg)
	if err != nil {
		return nil, fmt.Errorf("xdb.New: %w", err)
	}
	readers := make([]*sqlx.DB, 0, len(cfg.ReadDSNs))
	for _, dsn := range cfg.ReadDSNs {
		reader, err := openPool(sqlDriver, dsn, cfg)
		if err != nil {
			_ = db.Close()
			for _, r := range readers {
				_ = r.Close()
			}
			return nil, fmt.Errorf("xdb.New reader: %w", err)
		}
		readers = append(readers, reader)
	}

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &DB{
		db:         db,
		readers:    readers,
		dialect:    dialect,
		pf:         dialect.Placeholder(),
		logger:     logger,
		logQueries: cfg.LogQueries,
		snakeCase:  cfg.SnakeCaseColumns,
		dsn:        writerDSN,
	}, nil
}

// Wrap creates a *DB from an existing *sqlx.DB using the PostgreSQL dialect.
func Wrap(db *sqlx.DB) *DB { return WrapWithDialect(db, postgresDialect{}) }

// WrapWithDialect creates a *DB from an existing *sqlx.DB with the given Dialect.
func WrapWithDialect(db *sqlx.DB, d Dialect) *DB {
	return &DB{
		db:      db,
		dialect: d,
		pf:      d.Placeholder(),
		logger:  slog.Default(),
	}
}

// WrapReplicas creates a *DB from existing writer and reader pools.
func WrapReplicas(writer *sqlx.DB, readers []*sqlx.DB, d Dialect) *DB {
	return &DB{
		db:      writer,
		readers: append([]*sqlx.DB(nil), readers...),
		dialect: d,
		pf:      d.Placeholder(),
		logger:  slog.Default(),
	}
}

// WithTransactionObserver returns a copy of DB that reports transaction events
// to fn for every transaction and nested savepoint.
func (d *DB) WithTransactionObserver(fn TransactionObserver) *DB {
	cp := *d
	cp.observers = append(append([]TransactionObserver(nil), d.observers...), fn)
	return &cp
}

// WithTracer returns a copy of DB that creates OpenTelemetry client spans for
// queries with db.system.name, db.operation.name, and db.query.text attributes.
func (d *DB) WithTracer(tracer trace.Tracer) *DB {
	cp := *d
	cp.tracer = tracer
	return &cp
}

// WithEncrypter returns a copy of DB that encrypts Encrypted[...] arguments and
// decrypts Encrypted[...] destination fields using encrypter.
func (d *DB) WithEncrypter(encrypter Encrypter) *DB {
	cp := *d
	cp.encrypter = encrypter
	return &cp
}

// WithSnakeCase returns a copy of DB that falls back to snake_case column names
// for exported struct fields without a db tag, including sqlx scanning.
func (d *DB) WithSnakeCase(enabled bool) *DB {
	cp := *d
	cp.snakeCase = enabled
	if d.db != nil {
		cp.db = sqlxWithMapper(d.db, enabled)
	}
	cp.readers = make([]*sqlx.DB, len(d.readers))
	for i, r := range d.readers {
		cp.readers[i] = sqlxWithMapper(r, enabled)
	}
	return &cp
}

// Close closes the writer pool and all reader pools.
func (d *DB) Close() error {
	var first error
	if d.db != nil {
		if err := d.db.Close(); err != nil {
			first = err
		}
	}
	for _, r := range d.readers {
		if r != nil {
			if err := r.Close(); err != nil && first == nil {
				first = err
			}
		}
	}
	return first
}

// Ping verifies the writer and all reader connections are alive.
func (d *DB) Ping(ctx context.Context) error {
	if d.db != nil {
		if err := d.db.PingContext(ctx); err != nil {
			return err
		}
	}
	for _, r := range d.readers {
		if r != nil {
			if err := r.PingContext(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// Underlying returns the raw *sqlx.DB for escape-hatch use (e.g. named queries).
func (d *DB) Underlying() *sqlx.DB { return d.db }

// ILike builds a case-insensitive LIKE predicate compatible with the database dialect.
func (d *DB) ILike(col, pattern string) Predicate { return d.dialect.ILike(col, pattern) }

// ── Observability helpers ─────────────────────────────────

func (d *DB) logQuery(ctx context.Context, op, query string, args []any) {
	if d.logQueries && d.logger != nil {
		d.logger.LogAttrs(ctx, slog.LevelDebug, op,
			slog.String("query", query),
			slog.Any("args", args),
		)
	}
}

func (d *DB) wrapErr(op string, err error, query string, args []any) error {
	return &QueryError{Op: op, SQL: query, Args: args, Err: err}
}

// ── Builder entry points ─────────────────────────────────────

// Select starts a SELECT builder, routed to a read replica when configured and
// not inside a transaction.
func (d *DB) Select(cols ...string) SelectBuilder {
	return SelectBuilder{ec: d.readEc(), data: selectData{columns: cols}}
}

// CTE starts a CTE builder to define Common Table Expressions.
// Chain WithCTE calls to add CTEs, then call Select to begin the query.
func (d *DB) CTE() CTEBuilder {
	return CTEBuilder{ec: d.readEc(), ctes: []CTE{}}
}

// Insert starts an INSERT builder for the given table.
func (d *DB) Insert(table string) InsertBuilder {
	return InsertBuilder{ec: d.ec(), data: insertData{table: table}}
}

// Update starts an UPDATE builder for the given table.
func (d *DB) Update(table string) UpdateBuilder {
	return UpdateBuilder{ec: d.ec(), data: updateData{table: table}}
}

// Delete starts a DELETE builder for the given table.
func (d *DB) Delete(table string) DeleteBuilder {
	return DeleteBuilder{ec: d.ec(), data: deleteData{table: table}}
}

// TxRetry runs fn in a transaction and retries up to attempts when it fails with
// ErrSerialization or ErrLockTimeout. Callbacks must be safe to repeat.
func (d *DB) TxRetry(ctx context.Context, attempts int, fn func(*TxDB) error) error {
	if attempts < 1 {
		attempts = 1
	}
	var err error
	for range attempts {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		err = d.Tx(ctx, fn)
		if err == nil {
			return nil
		}
		if !errors.Is(err, ErrSerialization) && !errors.Is(err, ErrLockTimeout) {
			return err
		}
	}
	return err
}

// UpdateOrInsert updates the row matching attributes with values, or inserts the
// merged attributes and values when no row matches. It checks existence first, so
// concurrent callers can race; use OnConflictDoUpdate for atomic upserts.
// Truncate removes every row from table and resets auto-increment sequences
// where supported: RESTART IDENTITY on PostgreSQL, TRUNCATE on MySQL, and
// DELETE plus sqlite_sequence cleanup on SQLite.
func (d *DB) Truncate(ctx context.Context, table string) error {
	return truncate(ctx, d.ec(), table)
}

func (d *DB) UpdateOrInsert(ctx context.Context, table string, attributes, values map[string]any) error {
	return updateOrInsert(ctx, d.ec(), table, attributes, values)
}

// ── Transaction ──────────────────────────────────────────────

// Tx begins a transaction, calls fn with a *TxDB that exposes the same
// builder API, then commits or rolls back automatically.
//
// If fn returns an error the transaction is rolled back.
// If fn panics the transaction is rolled back and the panic is re-raised.
func (d *DB) Tx(ctx context.Context, fn func(*TxDB) error) error {
	start := time.Now()
	notify := func(kind TransactionEventKind, err error) {
		for _, o := range d.observers {
			if o != nil {
				o(TransactionEvent{Kind: kind, Depth: 1, Err: err, Duration: time.Since(start)})
			}
		}
	}
	notify(TransactionBegin, nil)
	tx, err := d.db.BeginTxx(ctx, nil)
	if err != nil {
		notify(TransactionRollback, err)
		return fmt.Errorf("begin tx: %w", err)
	}
	tdb := &TxDB{tx: tx, ec: d.ecFor(tx), depth: 1, observers: d.observers, ctx: ctx}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			notify(TransactionRollback, fmt.Errorf("panic: %v", p))
			panic(p)
		}
	}()
	if err := fn(tdb); err != nil {
		notify(TransactionRollback, err)
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("rollback (%v) after: %w", rbErr, err)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		notify(TransactionRollback, err)
		return err
	}
	notify(TransactionCommit, nil)
	d.runAfterCommit(ctx, tdb.afterCommit)
	return nil
}

func (d *DB) runAfterCommit(ctx context.Context, fns []func(context.Context) error) {
	for _, fn := range fns {
		if fn == nil {
			continue
		}
		if err := fn(ctx); err != nil {
			logger := d.logger
			if logger == nil {
				logger = slog.Default()
			}
			logger.ErrorContext(ctx, "xdb: after-commit callback failed", slog.Any("error", err))
		}
	}
}

// ── Raw escape hatches ───────────────────────────────────────

// RawOne executes rawSQL with args and scans a single row into dest.
// RawOne and RawAll run on a read replica when configured; use Writer() for
// raw statements that must run on the writer.
func (d *DB) RawOne(ctx context.Context, dest any, rawSQL string, args ...any) error {
	return rawOne(ctx, d.readEc(), dest, rawSQL, args...)
}

// RawAll executes rawSQL with args and scans all rows into dest.
func (d *DB) RawAll(ctx context.Context, dest any, rawSQL string, args ...any) error {
	return rawAll(ctx, d.readEc(), dest, rawSQL, args...)
}

// RawExec executes rawSQL and returns the number of rows affected.
func (d *DB) RawExec(ctx context.Context, rawSQL string, args ...any) (int64, error) {
	return rawExec(ctx, d.ec(), rawSQL, args...)
}

// ── Internal helpers ─────────────────────────────────────────

func isNoRows(err error) bool {
	return err != nil && (errors.Is(err, sql.ErrNoRows) ||
		strings.Contains(err.Error(), "no rows in result set"))
}

func rawOne(ctx context.Context, ec execContext, dest any, rawSQL string, args ...any) error {
	ec.log(ctx, "RawOne", rawSQL, args)
	if err := ec.ext.GetContext(ctx, dest, rawSQL, args...); err != nil {
		if isNoRows(err) {
			return ErrNotFound
		}
		return ec.wrapErr("RawOne", err, rawSQL, args)
	}
	return nil
}

func rawAll(ctx context.Context, ec execContext, dest any, rawSQL string, args ...any) error {
	ec.log(ctx, "RawAll", rawSQL, args)
	if err := ec.ext.SelectContext(ctx, dest, rawSQL, args...); err != nil {
		return ec.wrapErr("RawAll", err, rawSQL, args)
	}
	return nil
}

func rawExec(ctx context.Context, ec execContext, rawSQL string, args ...any) (int64, error) {
	ec.log(ctx, "RawExec", rawSQL, args)
	res, err := ec.ext.ExecContext(ctx, rawSQL, args...)
	if err != nil {
		return 0, ec.wrapErr("RawExec", err, rawSQL, args)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func dbSystem(driver string) string {
	switch driver {
	case "postgres", "pgx":
		return "postgresql"
	case "mysql", "mariadb":
		return "mysql"
	case "sqlite3":
		return "sqlite"
	default:
		return driver
	}
}

func queryOperation(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return ""
	}
	end := strings.IndexAny(q, " \t\r\n")
	if end < 0 {
		end = len(q)
	}
	return strings.ToUpper(q[:end])
}

type tracingExecutor struct {
	inner  queryExecutor
	tracer trace.Tracer
	system string
}

func (e tracingExecutor) start(ctx context.Context, query string) (context.Context, trace.Span) {
	if e.tracer == nil {
		return ctx, nil
	}
	attrs := []attribute.KeyValue{
		attribute.String("db.system.name", e.system),
		attribute.String("db.query.text", query),
	}
	if op := queryOperation(query); op != "" {
		attrs = append(attrs, attribute.String("db.operation.name", op))
	}
	return e.tracer.Start(ctx, "db.query",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attrs...),
	)
}

func finishSpan(span trace.Span, err error) {
	if span == nil {
		return
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

func (e tracingExecutor) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	ctx, span := e.start(ctx, query)
	err := e.inner.GetContext(ctx, dest, query, args...)
	finishSpan(span, err)
	return err
}

func (e tracingExecutor) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	ctx, span := e.start(ctx, query)
	err := e.inner.SelectContext(ctx, dest, query, args...)
	finishSpan(span, err)
	return err
}

func (e tracingExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	ctx, span := e.start(ctx, query)
	res, err := e.inner.ExecContext(ctx, query, args...)
	finishSpan(span, err)
	return res, err
}

func (e tracingExecutor) QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error) {
	ctx, span := e.start(ctx, query)
	rows, err := e.inner.QueryxContext(ctx, query, args...)
	finishSpan(span, err)
	return rows, err
}

func (e tracingExecutor) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	ctx, span := e.start(ctx, query)
	stmt, err := e.inner.PrepareContext(ctx, query)
	finishSpan(span, err)
	return stmt, err
}
