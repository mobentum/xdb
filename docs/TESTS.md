# Tests

xdb has three test tiers, each with a different dependency profile.

## Tier 1: Unit tests

```
go test ./... -count=1
```

- **411 tests** (no build tag)
- No external dependencies
- Test the builder chain methods, predicate rendering (including `NotIn`/`NotLike`/`NotBetween`/`Column`, `Exists`/`InSubquery`), conflict helpers, typed/subquery joins, `OrderByRaw`, placeholder formatting, immutability, error wrapping and sentinel translation, window functions, UNION/INTERSECT/EXCEPT, JSONB/array operators, JSON path rewriting across dialects, struct reflection (`Fields`/`FieldsSnake`/`ColumnName`, db: tag extraction, snake_case opt-in, Insert.Struct, Update.Struct, auto-columns in Select), Go migration validation, schema DDL generation/alter/foreign keys/dump parsing for all dialects, and the **dialect-aware render step** (ILIKE → LOWER() LIKE for MySQL, ILIKE → LIKE for SQLite)
- Run on every `make test`

## Tier 2: sqlmock integration tests

```
go test ./... -count=1 -tags=integration
```

or:

```
make test-integration
```

- **104 tests** across `db_integration_test.go` and `db_mysql_integration_test.go` (module root, build tag: `integration`)
- Uses `github.com/DATA-DOG/go-sqlmock` to simulate a PostgreSQL driver
- `db_mysql_integration_test.go` wraps the same mock with `xdb.MySQL()` via `WrapWithDialect` and verifies MySQL-specific behavior: `?` placeholders, `ON DUPLICATE KEY`, the LOWER() ILIKE rewrite, backtick identifier quoting, and the RETURNING guard errors
- Verifies actual SQL generation against expected patterns: placeholders, column order, clause ordering
- Covers: SELECT (One, All, Count, CountDistinct, Exists, Each, Value, Pluck, Sum/Avg/Min/Max, First, Sole, Find, FindBy, OrderByRaw), INSERT (Exec, One/All Returning, InsertGetID), UPDATE (Exec, ExecMustAffect, One/All Returning), DELETE (Exec, ExecMustAffect, One/All Returning), `Truncate` (PostgreSQL/MySQL/SQLite), transactions (commit, rollback, panic recovery, nested savepoints, `TxRetry`), `UpdateOrInsert`, `Chunk`/`Lazy`/`ChunkByID`/`LazyByID`, snake_case auto-columns, Go `Migrator` (migrate/rollback/applied/fresh/errors), `SchemaBuilder` create/alter/inspect/DDL/transaction/dump/load, JSON path queries, full-text SQL, vectors, encryption, prepared/transaction hooks/tracing, read-replica routing, generic builder/raw methods, raw SQL helpers, pagination (Paginate/PaginateWithCount/SimplePaginate/CursorPaginate), CTE, and MySQL dialect rendering
- Included in `make verify` alongside unit tests

## Tier 3: Real database tests

```
make test-realdb              # defaults to SQLite :memory:
XDB_TEST_DRIVER=postgres make test-realdb   # against local PostgreSQL
XDB_TEST_DRIVER=mysql make test-realdb      # against local MySQL
```

- **52 tests** in `tests/realdb_test.go` and `tests/mysql_test.go`
- Requires a real database driver:
  - SQLite: `_ "github.com/mattn/go-sqlite3"` (CGO required)
  - PostgreSQL: `_ "github.com/lib/pq"` (Docker Compose or local install)
  - MySQL: `_ "github.com/go-sql-driver/mysql"` (Docker Compose or local install)
- Build tag: `realdb` (excluded from `go test ./...`)
- Generic CRUD tests run against the configured driver (sqlite3/postgres/mysql), including typed conflict helpers, `InsertGetID`, `UpdateOrInsert`, `Increment`/`Decrement`, `Value`/`Pluck`/aggregates/`CountDistinct`, `Chunk`/`Lazy`/`ChunkByID`/`LazyByID`, `First`/`Sole`/`Find`/`FindBy`, nested savepoints, `TxRetry`, snake_case columns, `OrderByRaw`, Go `Migrator`, `Returning` One/All scans, `Truncate`, schema creation/alter/introspection/foreign keys/dump/load/fresh, JSON path queries, full-text/vector/SQL encryption, prepared/transaction hooks/tracing, read-replica routing, simple/cursor pagination, typed/subquery joins, and negated predicates
- `tests/mysql_test.go` adds MySQL/MariaDB-only coverage (skipped unless `XDB_TEST_DRIVER=mysql`): `ON DUPLICATE KEY` upsert, duplicate-key → `ErrDuplicateKey`, `db.ILike` / `Cond.ILike` case-insensitive search, `PaginateWithCount` window function, CTE, and migrations (up, down)

### PostgreSQL & MySQL with Docker

```bash
make docker-up     # docker compose -f tests/docker-compose.yml up -d --wait  (postgres + mysql)
make test-realdb   # XDB_TEST_DRIVER defaults to sqlite3, set explicitly:
XDB_TEST_DRIVER=postgres make test-realdb
make test-realdb-mysql   # MySQL with the default DSN
make docker-down
```

### CI matrix

`.github/workflows/test.yml` runs a 4-dialect realdb matrix on every PR:
`realdb-sqlite3` (no service), `realdb-postgres` (postgres:16 service container),
`realdb-mysql` (mysql:8 service container), and `realdb-mariadb` (mariadb:11 service container,
`XDB_TEST_DRIVER=mariadb`). Locally run `make test-realdb-mariadb` against the compose Mariadb service on port 3307.

## Coverage

```
go test -count=1 -tags=integration -coverprofile=coverage.out .
go tool cover -func=coverage.out
```

Current: **80.4%** statement coverage.

| Package | Files | Coverage |
|---|---|---|
| Root (xdb) | predicate.go, sqlbuilder.go, struct.go, db.go, select.go, mutate.go, read.go, tx.go, lock.go, cte.go, page.go, migrate.go, gomigrate.go, schema.go, schema_inspect.go, schema_dump.go, jsonpath.go, encryption.go, search.go, vector.go, prepared.go, tracing.go, generic_methods.go, errors.go, dialect.go | 80.4% |

Remaining uncovered lines are real-DB-only (`New`, `Ping`, `Migrate*`) or intentionally unexported (`forKeyShare`).

## Example functions

`example_test.go` contains **109 Example functions** that are compiled and verified by `go test`. They demonstrate every major API surface using `xdb.Wrap(&sqlx.DB{})` (no real connection needed) and verify the generated SQL and args match expected output. New examples cover conflict helpers, MySQL conflict rendering, increment/decrement, negated and subquery predicates, distinct/reselect, typed and subquery joins, generic read/chunk helpers, keyset chunking, single-row helpers, savepoints, transaction retries, raw ordering, struct metadata, snake_case columns, Go migrations, RETURNING scans, Truncate, the schema builder, schema alter/introspection/dump, simple/cursor pagination, JSON path queries, read replica configuration, encrypted columns, full-text search, vectors, prepared statements, transaction hooks/observers, OpenTelemetry tracing, and generic builder/raw methods, Select/SelectOne/RawQuery, and Go 1.27 generic methods.

These examples also appear in the `go doc` output and on `pkg.go.dev`.
