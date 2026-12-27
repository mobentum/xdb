# Limitations

## Execution & scanning

- **sqlx dependency required** — struct scanning, transactions, and `Rows` iteration are delegated to `github.com/jmoiron/sqlx`. xdb cannot execute queries without it.
- **`One()` / `All()` / `Each()` need a real DB** — `ToSQL()` works without a connection, but execution methods require a live `*sqlx.DB`.
- **Error translation is best-effort** — driver error matching uses string patterns and may miss edge cases or future driver versions. Unmatched errors are returned as-is.
- **`InsertGetID` is single-row** — it does not use `BatchSize`; PostgreSQL uses `RETURNING column` (default `id`), while MySQL/SQLite use `LastInsertId`. Use `InsertGetIDColumn` when the key column is not `id`.
- **`UpdateOrInsert` is not atomic** — it checks existence, then updates or inserts. Concurrent callers can both insert a matching row. Use `OnConflictDoUpdate` against a unique index when concurrent deduplication is required; at least one lookup attribute is required.
- **`Chunk` / `Lazy` use OFFSET pagination** — they add `LIMIT`/`OFFSET` to each page and overwrite any existing limit/offset. Always pair them with a deterministic `ORDER BY`; `size` must be positive.
- **`ChunkByID` / `LazyByID` use keyset pagination** — they replace the query's `ORDER BY` with `idColumn ASC` and add `idColumn > lastID` between pages. The ID column must be selected explicitly or present as a `db:`-tagged field on the destination struct (a scalar destination must select only the ID column). They do not support descending traversal or composite keys, and text keys compare using the database collation. One extra empty page query runs when the last page is full.
- **`First` / `Sole` / `Find` assumptions** — `First` sets `LIMIT 1`, `Sole` sets `LIMIT 2` and scans up to two rows to detect `ErrMultipleRows`, and `Find` assumes an `id` column (use `FindBy` for another column). All return `ErrNotFound` when no row matches.
- **Nested transactions use savepoints** — `TxDB.Tx` emits internal savepoint names (`xdb_sp_N`). Panics roll back the savepoint and re-panic. On MySQL/MariaDB, DDL inside a transaction still commits implicitly and is not protected by savepoints.
- **`TxRetry` only retries known retryable errors** — it retries `ErrSerialization` and `ErrLockTimeout` up to `attempts` times (minimum 1). The callback must be idempotent and must not perform non-transactional side effects; context cancellation stops retries.
- **Conflict helper dialects differ** — `OnConflictDoNothing` renders `ON CONFLICT ... DO NOTHING` on PostgreSQL/SQLite and `INSERT IGNORE` on MySQL. MySQL's `INSERT IGNORE` also ignores some other errors (for example invalid values and foreign-key failures), so it is broader than a unique conflict. `OnConflictDoUpdate` requires `conflictCols` on PostgreSQL/SQLite, and deriving update columns needs inserted columns via `Columns`/`Values` or `SetMap`; pass explicit `updateCols` otherwise.
- **Read replicas are best-effort** — reader selection is random with no health checks, failover, lag awareness, or automatic sticky reads. Use `Writer()` for read-your-writes after non-transactional writes, or `kxdb` middleware for request-scoped context injection. Replicas inherit the same driver, pool settings, logger, and snake_case mapper as the writer; `RawOne`/`RawAll` read from replicas while `RawExec`, `Underlying()`, transactions, schema work, and migrations always use the writer.
- **Typed joins trust identifiers** — `JoinOn`/`LeftJoinOn`/`RightJoinOn` compose table/column strings without quoting or operator validation. `Cond.Column` validates its comparison operator, but identifiers remain caller-controlled.

## Generics

- **Generic methods require Go 1.27+** — `SelectBuilder` exposes `Get[T]`, `First[T]`, `Sole[T]`, `Value[T]`, `Pluck[T]`, `Find[T]`, `FindBy[T]`, `Sum/Avg/Min/Max[T]`, `SimplePaginate[T]`, `CursorPaginate[T]`, `PaginateWithCount[T]`, `Chunk[T]`, `Lazy[T]`, `ChunkByID[T]`, `LazyByID[T]`; `DB`/`TxDB` expose `RawSelect[T]`/`RawSelectOne[T]`; `PreparedStmt` exposes `Get[T]`/`First[T]`; `Raw[T](ctx, db)` provides receiver-style raw queries. The exact `db.Select[T](ctx, rawSQL, args...)` form is not possible without breaking the existing `db.Select(cols...)` builder entry point (Go has no method overloading); use `db.Select(...).Get[T](ctx)` or `db.RawSelect[T](ctx, query, args...)`.

## Struct reflection

- **Reflection overhead** — `InsertBuilder.Struct`, `UpdateBuilder.Struct`, and auto-columns in `Select` use `reflect` at call time. For record counts above 10k per request, prefer the explicit `.Columns("...")` / `.Set()` chain for zero overhead.
- **No field-name fallback by default** — unlike GORM, xdb skips untagged exported fields unless `DBConfig.SnakeCaseColumns` (or `DB.WithSnakeCase(true)`) is enabled, which uses `ColumnName` for generated columns and a snake_case sqlx mapper for scanning. `Fields`/`FieldsSnake` expose the mapping explicitly; `sqlx` scanning of an externally supplied transaction (`WithTx`) uses the transaction's mapper unless created through `DB.Tx`.

## SQL coverage

- **Full-text search scope** — `WhereFullText`/`OrderByRelevance` support PostgreSQL (`to_tsvector`/`tsquery`) and MySQL/MariaDB only (not SQLite), with modes `NaturalLanguage`, `Phrase`/`WebSearch` (PostgreSQL), and `Boolean`/`Expanded` (MySQL). `Blueprint.FullText` creates indexes on `Create` only (not `Alter`) using the `english` configuration/columns; SQLite FTS virtual tables are not supported.
- **Vector scope** — `Vector`, `WhereVectorSimilarTo`, `OrderByVectorDistance`, and `Blueprint.Vector` support PostgreSQL with the pgvector extension only (no MariaDB or other dialects), and do not support automatic text embedding/`TextEmbedder` or vector index DDL. Cast the parameter as `?::vector`; pgvector must be installed and the column created as `vector(n)`.
- **JSON path queries are text-extraction only** — `Cond.JsonPath` and `JSONText` rewrite simple dot/bracket paths (`user.name`, `$.items[0].name`); keys containing dots/commas/quotes need bracket syntax, PostgreSQL `#>>` returns text so numeric/boolean comparisons are textual unless cast, SQLite requires JSON1 (included in bundled go-sqlite3), and cross-dialect JSON containment/modification helpers are not provided. Existing `Cond.JsonContains`/`JsonHasKey` remain PostgreSQL JSONB-specific.
- **Prepared statements** — `PrepareContext` logs and wraps errors and supports encrypted arguments/fields, but statement `Exec`/`One`/`All`/`Queryx` calls do not create separate OpenTelemetry spans (only preparation is traced). A statement prepared on a transaction is valid only for that transaction; `Queryx` streams are not automatically decrypted.
- **AfterCommit and observers** — `AfterCommit` callbacks run only after the outermost commit; failures are logged and not returned from `Tx` or `Rollback` (matching Laravel semantics). Callbacks registered inside a savepoint are discarded if it rolls back. Observers receive events synchronously on the transaction goroutine; nested savepoint event durations are zeroed.
- **OpenTelemetry tracing** — `WithTracer` creates client spans for `GetContext`/`SelectContext`/`ExecContext`/`QueryxContext`/`PrepareContext` through the executor wrapper. `QueryxContext` spans end when the call returns rather than when rows close, prepared statement executions are not separately spanned, and raw SQL text is attached as `db.query.text` without literal redaction (builder queries contain only placeholders).
- **Encrypted column scope** — `Encrypted[T]` is encrypted/decrypted through `GetContext`/`SelectContext` (including `One`/`All`/`First`/`Sole`/`Find`/`Pluck`/`RawOne`/`RawAll`), while streaming `QueryxContext` paths (`Each`, `PaginateWithCount`, raw `QueryxContext`) return ciphertext. Non-string values are JSON-encoded before encryption; use a pointer field to represent NULL. Reading encrypted fields without `WithEncrypter` returns an error naming `WithEncrypter`. Built-in AES-GCM has no key rotation or envelope encryption.
- **`OrderByRaw` trusts expressions** — `OrderByRaw(expr, args...)` inlines `expr` verbatim and binds `args` through the dialect placeholder formatter. Never pass untrusted input as `expr`; whitelist or use `OrderBy`/`AllowSort`.
- **No RETURNING on DELETE/UPDATE for MySQL** — the `SupportsReturning` flag is `false` for MySQL; `One()`/`All()` on INSERT/UPDATE/DELETE return an error.
- **`Returning` + `All` does not batch** — `InsertBuilder.All` executes a single INSERT statement (it does not apply `BatchSize`), matching `One`.
- **`Truncate` dialect semantics** — PostgreSQL uses `TRUNCATE TABLE ... RESTART IDENTITY` (foreign-key-referenced tables need `CASCADE`, which xdb does not add), MySQL uses `TRUNCATE TABLE` (implicit commit, even inside a transaction), and SQLite uses `DELETE FROM` plus best-effort `sqlite_sequence` cleanup. Table names are interpolated verbatim, like other builder table names.
- **Subquery helper scope** — `Cond.Exists` / `InSubquery` and `JoinSub` compile the inner builder (including its CTEs) with canonical `?` placeholders and flatten arguments into the outer query. They do not validate that the subquery returns exactly one column for `IN`, or that column counts align in joins.

## Schema builder

- **Alter is limited** — `Alter` adds/renames/drops columns, adds/drops indexes, and adds foreign keys (not on SQLite). There is no column type/default `Change`/`Using`, SQLite table rebuild, dropping/renaming foreign keys or unique/primary constraints, rename index, morphs, or full-text/spatial/vector index helpers. `RENAME COLUMN` requires MySQL 8+ and SQLite 3.25+; `DROP COLUMN` requires SQLite 3.35+; adding `NOT NULL` columns without a default to a non-empty SQLite table fails.
- **Running multiple statements is not transactional** — `Create`, `Alter`, `DropAllTables`, and `LoadSchema` execute statements separately; a later failure leaves earlier statements applied. Wrap in an explicit transaction when the dialect supports transactional DDL.
- **Identifier rules** — table and column identifiers are validated as dot-separated `[A-Za-z_][A-Za-z0-9_]*` segments and quoted by the dialect. Index names are generated as `<table>_<columns>_index`.
- **Introspection scope** — introspection targets the current schema/database (`current_schemas(false)` on PostgreSQL, `DATABASE()` on MySQL, `main` on SQLite). `Types` is PostgreSQL-only. Foreign key constraint names are empty on SQLite. MySQL defaults are returned as stored by `information_schema`.
- **Portable dump is best-effort** — `Dump`/`DumpSchema` renders tables, columns, primary/unique constraints, indexes, foreign keys, views, and optionally `xdb_migrations` rows from introspection; it is not byte-identical to `pg_dump`/`mysqldump`. Sequences, triggers, stored procedures, extensions, user-defined types, column comments, and expression indexes are not dumped, and defaults are approximated from metadata. `Load` splits on semicolons outside single/double/quote literals, so function bodies/dollar-quoted PostgreSQL code are not supported.

## Migrations

- **Go-defined migrations (`Migrator`)** — `Migrator.Migrate` runs each `Run` directly without an outer transaction (wrap in `db.Tx` inside `Run` if needed), does not take a database advisory lock (concurrent deployments can race), orders entries lexically by `Name`, `Rollback` only rolls back the latest batch, and `Fresh` drops all tables/views before rerunning. It is independent of the `golang-migrate` SQL-file helpers and uses its own `xdb_migrations` table by default.
- **DSN required** — `MigrateUp`/`MigrateDown` etc. fail if the DB was created via `Wrap()` (no stored DSN).
- **Separate connection** — golang-migrate opens its own database connection; for SQLite `:memory:` this creates an isolated database invisible to xdb.
- **Blank import required** — the caller must import the golang-migrate database driver (`_ "github.com/golang-migrate/migrate/v4/database/postgres"` etc.).

## ORM features (intentionally absent)

- **No auto-migrate from structs** — no `db.AutoMigrate(&User{})`; create tables explicitly with `SchemaBuilder` or migrations.
- **No associations** — no `HasMany`, `BelongsTo`, `Preload`, or eager loading.
- **No hooks / callbacks** — no `BeforeCreate`, `AfterUpdate`, etc.
- **No optimistic locking** — no automatic version increment or `ErrConflict`.
- **No audit columns** — no auto-population of `created_at`/`updated_at`.
- **No multi-tenant helpers** — no automatic tenant ID injection.
- **No encrypted columns** — no transparent encryption/decryption.

## Database coverage

- **No SQL Server** — no `@pN` placeholder or `OUTPUT INSERTED.*` support.
- **No CockroachDB / YugabyteDB** — should work via `pgx`/`lib/pq` but not tested.
- **MySQL RETURNING** — not supported by MySQL < 8.0.21; xdb returns an error.
- **ILIKE** — PostgreSQL predicates render native `ILIKE`. On MySQL the dialect-aware render step rewrites it to `LOWER(col) LIKE LOWER(?)` (pattern lowercased); on SQLite it becomes a plain `LIKE` (case-insensitive for ASCII). Calling `Cond.ILike(...).ToSQL()` directly (without a `DB`) always shows the semantic `ILIKE` form.

## Performance

- **Allocations per chain call** — immutability copies the entire builder struct on every method call (by design).
- **`ToSQL()` regenerates every call** — value receivers prevent caching the result on the builder. The `strings.Builder` implementation is fast (~800ns for a 5-call chain).
- **`Paginate[T]` runs 2 round-trips** — uses separate COUNT and data queries. Use `PaginateWithCount[T]` for a single-round-trip alternative with `COUNT(*) OVER()`, or `SimplePaginate[T]` for LIMIT/OFFSET without a total count (`HasMore` from size+1).
- **`CursorPaginate` limits** — supports one order column (`CursorOrder{Column, Dir}`), overrides ORDER BY, and clears any existing LIMIT/OFFSET. The order column should be unique and non-null; duplicate values can be skipped. Cursors are opaque base64-encoded JSON values decoded using the destination struct's `db:`-tagged field type (or the scalar type for scalar destinations), so renaming the column/field or changing its type invalidates existing cursors. There is no previous/backwards cursor or multi-column cursor support.
- **`PaginateWithCount` uses reflection** — the single-query optimization scans result columns programmatically for struct mapping. Overhead is negligible for pagination (one call per request).

## Testing

- **`&sqlx.DB{}` in unit tests** — tests construct a bare `sqlx.DB` with nil internal state; works only because no methods are called on it.
- **Real DB tests need drivers** — SQLite requires CGO (`mattn/go-sqlite3`); PostgreSQL needs `lib/pq` or `pgx`; MySQL needs `go-sql-driver/mysql` (the golang-migrate MySQL driver additionally requires `multiStatements=true` in the DSN).
- **SQLite `:memory:` + migrations** — file-based SQLite required for `MigrateUp`/`MigrateDown` tests (golang-migrate uses a separate connection).
