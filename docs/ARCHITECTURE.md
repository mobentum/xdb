# Architecture

## Overview

xdb is a fluent, immutable SQL query builder for Go. It wraps `sqlx` for execution and struct scanning, providing a builder API over raw SQL.

```
┌─────────────────────────────────────────────────────────────────┐
│  User code                                                      │
│  db.Select("id").From("users").Where(Cond.Eq("id", 1)).All(…)   │
└───────────────┬─────────────────────────────────────────────────┘
                │
┌───────────────▼─────────────────────────────────────────────────┐
│  xdb public API                                                 │
│  DB / TxDB                                                       │
│  SelectBuilder / InsertBuilder / UpdateBuilder / DeleteBuilder   │
│  Cond, Page, PageResult, LockBuilder, CTEBuilder                │
│  DB.New / DB.Wrap / DB.Tx / DB.MigrateUp / MigrateDown          │
└───────┬───────────────────────┬─────────────────────────────────┘
        │                       │
┌───────▼───────────────┐ ┌─────▼─────────────────────────────────┐
│  execContext           │ │  sqlbuilder.go                        │
│  queryExecutor         │ │  selectData / insertData             │
│  (shared by pool & tx) │ │  updateData / deleteData / Window    │
│  log / wrapErr         │ │  strings.Builder ToSQL               │
│  supportsReturning     │ │                                       │
└───────┬───────────────┘ └─────┬─────────────────────────────────┘
        │                       │
┌───────▼──────────────┐  ┌──────▼─────────────────────────────────┐
│  struct.go            │  │  predicate.go                         │
│  columnTags / values  │  │  Predicate interface + 20+           │
│  Insert.Struct        │  │  Cond builder + JSONB/array          │
│  Update.Struct        │  │  operators + WindowBuilder           │
│  (db: tag reflection) │  ├──────────────────────────────────────┤
└───────┬──────────────┘  │  dialect.go                            │
        │                 │  Placeholder: $N or ?                  │
        │                 │  ILike, SupportsReturning,             │
        │                 │  QuoteIdent                            │
        │                 └────────────────────────────────────────┘
        │
┌───────▼─────────────────────────────────────────────────────────┐
│  Execution layer (db.go / select.go / mutate.go / tx.go)        │
│  sqlx: GetContext / SelectContext / ExecContext / BeginTxx      │
│  Observability: slog logging via execContext, QueryError         │
└─────────────────────────────────────────────────────────────────┘
```

## Layers

### 1. Public API (`db.go`, `select.go`, `mutate.go`, `read.go`, `tx.go`, `lock.go`, `cte.go`, `page.go`, `migrate.go`, `gomigrate.go`, `schema.go`, `struct.go`)

Entry points for users. Each builder type uses value receivers for **immutability** — every method returns a new copy, enabling safe fork-and-extend patterns.

| Type | File | Purpose |
|---|---|---|---|
| `DB` | `db.go` | Writer pool + optional read replicas, builder constructors, `Tx`, `TxRetry`, `UpdateOrInsert`, `Truncate`, `WithSnakeCase`, `WithEncrypter`, `WithTracer`, `WithTransactionObserver`, `PrepareContext`, `Writer`, raw SQL |
| `TxDB` | `tx.go` | Transaction handle; same builders as `DB`, plus nested `Tx` savepoints, `AfterCommit`, `UpdateOrInsert`, `Truncate`, and `PrepareContext` |
| `SelectBuilder` | `select.go` | SELECT query builder: typed joins, subquery joins, `OrderByRaw`, `Distinct`, `Columns`/`Reselect`, `Count`/`CountDistinct`, `Exists`, and Go 1.27 generic methods (`Get[T]`, `First[T]`, pagination/chunk helpers) |
| `InsertBuilder` | `mutate.go` | INSERT query builder: `BatchSize`, `Returning` with `One`/`All`, `OnConflict`, `OnConflictDoNothing`, `OnConflictDoUpdate`, `InsertGetID` |
| `UpdateBuilder` | `mutate.go` | UPDATE query builder: `Set`, `SetExpr`, `Increment`, `Decrement`, `From`, `OrderBy`/`OrderByRaw`, `Limit`, `Returning` with `One`/`All` |
| `DeleteBuilder` | `mutate.go` | DELETE query builder: `OrderBy`/`OrderByRaw`, `Limit`, `Returning` with `One`/`All` |
| `CTEBuilder` | `cte.go` | Common Table Expression builder; `compileSubSelect` shared by join and predicate subqueries |
| `LockBuilder` | `lock.go` | FOR UPDATE / FOR SHARE builder |
| `Page` / `PageResult` | `page.go` | Pagination types + generic helpers (`Paginate`, `PaginateWithCount`, `SimplePaginate`, `CursorPaginate`, `CursorOrder`, `CursorResult`) |
| `Value`, `Pluck`, `Sum`, `Avg`, `Min`, `Max`, `First`, `Sole`, `Find`, `FindBy`, `Select`, `SelectOne`, `Raw`, `RawQuery`, `Chunk`, `Lazy`, `ChunkByID`, `LazyByID` | `read.go`, `select.go`, `page.go`, `prepared.go` | Generic read helpers/functions and generic methods colocated with their builder/helper types |
| `Field`, `Fields`, `FieldsSnake`, `ColumnName` | `struct.go` | Exported struct column metadata and snake_case helpers |
| `JsonPathExpr`, `JSONText` | `jsonpath.go` | Cross-dialect JSON path predicates and expression rendering (`#>>`/`JSON_EXTRACT`/`json_extract` rewrite) |
| `Encrypter`, `AESEncrypter`, `Encrypted[T]` | `encryption.go` | AES-GCM encrypter plus transparent argument encryption and destination decryption wrapper |
| `FullText`, `SearchMode` | `search.go` | Full-text search predicates and relevance ordering for PostgreSQL/MySQL |
| `Vector` | `vector.go` | pgvector value/scan, similarity filtering, and distance ordering |
| `PreparedStmt` | `prepared.go` | Prepared statement wrapper with `Exec`/`One`/`All`/`Queryx` and encryption support |
| `TransactionObserver`, `TransactionEvent` | `tx.go` | Observer hooks for begin/commit/rollback/savepoint events |
| `tracingExecutor` | `tracing.go` | OpenTelemetry client span wrapper for query executor methods |
| `Migration`, `Migrator` | `gomigrate.go` | Go-defined migrations with `Migrate`, `Rollback`, and `Applied`; independent of golang-migrate SQL files |
| `SchemaBuilder`, `Blueprint`, `Column`, `ForeignKey` | `schema.go` | Create/alter/drop/rename/inspect tables with dialect-aware column types, modifiers, unique/primary constraints, indexes, and foreign keys; `schema_inspect.go` lists tables/views/columns/indexes/FKs/types; `schema_dump.go` dumps/loads SQL |

`DBConfig.SnakeCaseColumns` (or `DB.WithSnakeCase(true)`) opts into snake_case fallback for untagged struct fields in `Struct`/`StructSlice`/auto-column `SELECT`/`ChunkByID`, and swaps in a snake_case `sqlx` mapper so scanning matches. `OrderByRaw(expr, args...)` is supported on SELECT, UPDATE, and DELETE; its arguments are rendered through the dialect placeholder formatter.

### 2. Internal SQL builder (`sqlbuilder.go`)

The core types `selectData`, `insertData`, `updateData`, `deleteData` generate SQL using `strings.Builder` — no reflection, no intermediate tree structures.

```
SELECT cols FROM table
  JOIN / LEFT JOIN
  WHERE pred1 AND pred2 ...
  GROUP BY cols
  HAVING pred
  ORDER BY cols
  LIMIT n OFFSET m
  suffixes (RETURNING, FOR UPDATE, etc.)
  prefixes (WITH clauses)
```

### 3. Predicate system (`predicate.go`)

The `Predicate` interface renders SQL conditions from the `Cond` builder: comparisons, `In`/`NotIn`, `Between`/`NotBetween`, `Like`/`ILike`/`NotLike`, `IsNull`, `Search`, `Raw`, JSONB/array operators, `Column` comparisons, and `Exists`/`InSubquery` (with `Not` variants). Subquery predicates are compiled through `compileSubSelect` so nested builders and their `WITH` clauses and arguments are flattened into the outer query with correct placeholder ordering. All predicate types are plain structs — zero reflection. `Cond.JsonPath` and `JSONText` emit a canonical `xdb_json_text(column, path)` marker that `execContext.render` rewrites to `(column #>> '{a,b}')` on PostgreSQL, `JSON_UNQUOTE(JSON_EXTRACT(..., '$.a.b'))` on MySQL, or `json_extract(..., '$.a.b')` on SQLite.

### 4. Conflict helpers and update-or-insert (`mutate.go`, `db.go`, `tx.go`)

`OnConflictDoNothing(cols...)` and `OnConflictDoUpdate(conflictCols, updateCols...)` are dialect-aware shorthands over the raw `OnConflict` escape hatch: PostgreSQL/SQLite emit `ON CONFLICT ... DO NOTHING` / `DO UPDATE SET col = EXCLUDED.col`, while MySQL emits `INSERT IGNORE` / `ON DUPLICATE KEY UPDATE col = VALUES(col)`. When `updateCols` is omitted, `OnConflictDoUpdate` derives update columns from the inserted columns excluding the conflict target. `InsertGetID` uses `RETURNING` on PostgreSQL and `LastInsertId` on MySQL/SQLite. `UpdateOrInsert` is an explicit exists-check followed by update or insert (attribute keys sorted for deterministic SQL); it is not atomic under concurrent writers.

### 5. Transactions (`tx.go`, `db.go`)

`DB.Tx` begins a transaction and commits or rolls back automatically on return, error, or panic. `TxDB.Tx` creates nested savepoints (`SAVEPOINT xdb_sp_N`, `RELEASE SAVEPOINT`, `ROLLBACK TO SAVEPOINT`) so a failed inner callback rolls back only its own work. `DB.TxRetry` reruns the entire callback when it fails with `ErrSerialization` or `ErrLockTimeout`.

### 5b. Read replicas (`db.go`)

`New` opens a writer pool from `WriteDSN`/`DSN` and optional reader pools from `ReadDSNs`; `WrapReplicas` accepts existing pools. `Select`, `CTE`, and read helpers (`RawOne`, `RawAll`, pagination, chunking, read helpers) choose a random reader when outside a transaction, while `Insert`/`Update`/`Delete`, `Tx`, `Schema`, migrations, `Truncate`, and `UpdateOrInsert` use the writer. `Writer()` returns a copy that forces all reads to the writer for sticky/read-your-writes behavior. `WithSnakeCase` applies the mapper to all pools.

### 6. Shared execution context (`db.go`)

The `execContext` struct carries all execution dependencies shared by every builder:

```go
type execContext struct {
    ext        queryExecutor    // *sqlx.DB or *sqlx.Tx
    pf         placeholderFormat
    driverName string           // "postgres", "mysql", "sqlite3"
    logfn, errfn func(...)
}
```

A single set of methods (`log`, `wrapErr`, `supportsReturning`, `conflictKeyword`) lives on `execContext` instead of being duplicated across every builder type. Both `DB` and `TxDB` create an `execContext` and pass it to the builders, with `ext` pointing to the pool (`*sqlx.DB`) or the transaction (`*sqlx.Tx`).

```go
// DB.Select uses the pool.
func (d *DB) Select(cols ...string) SelectBuilder {
    return SelectBuilder{ec: d.ec(), data: selectData{columns: cols}}
}

// TxDB.Select uses the same builder type, wired to the transaction.
func (t *TxDB) Select(cols ...string) SelectBuilder {
    ec := t.ec
    ec.ext = t.tx
    return SelectBuilder{ec: ec, data: selectData{columns: cols}}
}
```

### 7. Dialect system (`dialect.go`)

Each dialect implements `Placeholder()` (dollar vs question), `ILike` (native vs LOWER()), `SupportsReturning`, `SupportsOnConflict`, and `QuoteIdent`. Currently supports **PostgreSQL**, **MySQL/MariaDB**, and **SQLite** (`SupportsOnConflict` is true for all three).

### 8. Dialect-aware render step (`db.go`)

Builder `ToSQL()` calls produce canonical `?`-placeholder SQL. The `execContext.render` step then applies dialect-specific rewrites before placeholder substitution: MySQL rewrites `X ILIKE ?` to `LOWER(X) LIKE LOWER(?)` (pattern lowercased), SQLite rewrites it to a plain `LIKE` (case-insensitive for ASCII), and PostgreSQL is untouched (native `ILIKE`). This is what makes `Cond.ILike` / `Cond.Search` portable across dialects.

### 9. Go-defined migrations (`gomigrate.go`)

`Migration{Name, Run, Down}` entries are sorted by name and recorded in a bookkeeping table (`xdb_migrations` by default, configurable via `Migrator.Table`). `Migrator.Migrate` runs pending entries in ascending name order and assigns one batch number; `Rollback` runs `Down` for the latest batch in descending order; `Applied` lists recorded names. Each `Run`/`Down` receives the `*DB` directly; wrap inside `db.Tx` for transactional behavior.

### 9b. Encryption, full-text, and vectors (`encryption.go`, `search.go`, `vector.go`)

`WithEncrypter` installs an `Encrypter` on the execution wrapper: `Encrypted[T]` arguments are encrypted before binding, and `Encrypted[T]` destination fields are decrypted after scanning by a cached reflection walk. `NewAESEncrypter` provides AES-GCM with random nonces and base64 text. `WhereFullText`/`OrderByRelevance` render PostgreSQL `to_tsvector`/`tsquery` or MySQL `MATCH ... AGAINST` SQL at builder time; `Blueprint.FullText` creates matching indexes. Vector helpers support PostgreSQL pgvector (`<=>`, `?::vector`) with `Vector` implementing `driver.Valuer`/`sql.Scanner`; `Blueprint.Vector` renders `vector(n)`.

### 9c. Prepared statements, transaction hooks, and tracing (`prepared.go`, `tx.go`, `tracing.go`)

`PrepareContext` prepares statements through the active executor (writer pool or transaction) and returns a `PreparedStmt` whose `Exec`/`One`/`All`/`Queryx` methods log and wrap errors and participate in encryption. `TxDB.AfterCommit` queues callbacks for successful root commits (nested savepoints merge on release and discard on rollback). `WithTransactionObserver` reports lifecycle events with depth/duration/error, and `WithTracer` wraps the executor with OpenTelemetry client spans carrying `db.system.name`, `db.operation.name`, and `db.query.text`.

### 10. Schema builder, introspection, and dump (`schema.go`, `schema_inspect.go`, `schema_dump.go`)

`DB.Schema()` and `TxDB.Schema()` return a `SchemaBuilder`. `Create` collects `Blueprint` columns, indexes, unique/primary constraints, and foreign keys, validates identifiers, and renders dialect-specific DDL: `SERIAL`/`BIGSERIAL` and `BOOLEAN` on PostgreSQL, `AUTO_INCREMENT` and `TINYINT(1)` on MySQL, and `INTEGER PRIMARY KEY AUTOINCREMENT` on SQLite. `Alter` adds/renames/drops columns, adds/drops indexes, and adds foreign keys (except SQLite), and `Drop`, `DropIfExists`, and `Rename` emit quoted DDL. `Tables`, `Views`, `Columns`, `Indexes`, `ForeignKeys`, and PostgreSQL `Types` introspect the dialect catalogs; `HasTable`, `HasColumn`, `HasColumns`, `HasView`, `HasIndex`, and `HasUnique` check existence; `DropAllTables` clears the schema. `DumpSchema`/`LoadSchema` produce and replay portable SQL dumps (best-effort; see limitations).

## Immutability

Every builder method uses value receivers:

```go
func (b SelectBuilder) Where(pred Predicate) SelectBuilder {
    b.data = b.data.Where(pred)  // modifies the copy
    return b
}
```

This guarantees that a base query can be forked:

```go
base := db.Select("*").From("users")
admins := base.Where(Cond.Eq("role", "admin"))   // original unchanged
active := base.Where(Cond.Eq("active", true))    // original unchanged
```

## Error handling

Execution errors are wrapped in `QueryError` which includes the SQL and args. `translateError` maps driver-specific error strings to sentinels: `ErrDuplicateKey`, `ErrForeignKeyViolation`, `ErrSerialization` / `ErrDeadlock`, `ErrLockTimeout`, `ErrCheckViolation`, `ErrNotNullViolation`, and `ErrConnection`.

```go
type QueryError struct {
    Op   string
    SQL  string
    Args []any
    Err  error
}
```

Always use `errors.Is`/`errors.As` to inspect. `ErrNotFound` (One/First/Find finds no row), `ErrNoRows` (ExecMustAffect hits zero rows), and `ErrMultipleRows` (Sole matches more than one row) are direct sentinel comparisons; driver-originated errors are matched to sentinels by `translateError` and wrapped in `QueryError`.

## Dependencies

| Dependency | Why |
|---|---|
| `github.com/jmoiron/sqlx` | Struct scanning, `queryExecutor` interface shared by pool & tx |
| `github.com/golang-migrate/migrate/v4` | Migration engine (optional, only when calling Migrate*) |

## Design principles

1. **Explicit over magic** — no callbacks, hooks, auto-migrate, or implicit joins
2. **Immutable builders** — safe to fork, no shared mutable state
3. **Zero reflection** in SQL construction — all builder methods are plain struct manipulations
4. **Small core** — the library provides query building + execution; migrations, validation, metrics are extension concerns
5. **Dialect-aware** — same code works on PostgreSQL, MySQL, and SQLite
