# xdb

**xdb** is a fluent, immutable SQL query builder for Go (Go 1.27+). It wraps `sqlx` for execution and struct scanning, with zero reflection in SQL construction and first-class support for PostgreSQL, MySQL, MariaDB, and SQLite.

## Quick start

```go
import "github.com/mobentum/xdb"

db, err := xdb.New(xdb.DBConfig{
    DSN: "postgres://user:pass@localhost:5432/mydb?sslmode=disable",
    // Optional: WriteDSN and ReadDSNs for read/write splitting.
})
defer db.Close()
```

All examples are runnable as Example functions in `example_test.go`:

```
go test -run=Example -v
```

## Features

- **Fluent immutable builders** — every chain method returns a new copy; fork freely
- **Multi-dialect** — PostgreSQL (`$N`), MySQL/SQLite (`?`), dialect-aware ON CONFLICT / ON DUPLICATE KEY, and a dialect-aware render step (ILIKE → `LOWER() LIKE` on MySQL, plain `LIKE` on SQLite)
- **Error translation** — driver errors mapped to sentinels: `ErrDuplicateKey`, `ErrForeignKeyViolation`, `ErrSerialization` / `ErrDeadlock`, `ErrLockTimeout`, `ErrCheckViolation`, `ErrNotNullViolation`, `ErrConnection`, plus `ErrMultipleRows` from `Sole`
- **Observability** — configurable structured logging via `slog`, errors include SQL and args via `QueryError`, optional OpenTelemetry client spans via `WithTracer`, and transaction lifecycle observers via `WithTransactionObserver`
- **Locking** — `ForUpdate().SkipLocked()`, `ForShare().NoWait()`, `Of(tables...)`
- **Pagination** — `Paginate[T]` (2 round-trips), `PaginateWithCount[T]` (1 round-trip via `COUNT(*) OVER()`), `SimplePaginate[T]` (no COUNT; `HasMore`), and keyset `CursorPaginate[T]`
- **Transactions** — `DB.Tx()` with auto-rollback on error or panic, nested `TxDB.Tx()` savepoints, `DB.TxRetry()` retries on serialization/lock timeout, `TxDB.AfterCommit` callbacks, and transaction lifecycle observers
- **Prepared statements** — `DB.PrepareContext` / `TxDB.PrepareContext` return transaction-routed `PreparedStmt` with `Exec`/`One`/`All`/`Queryx`
- **Read replicas** — `DBConfig.WriteDSN` / `ReadDSNs` (or `WrapReplicas`); SELECT/read helpers use a random reader outside transactions, writes/transactions/schema/migrations use the writer, and `Writer()` forces sticky reads
- **CTE** — `CTE().WithCTE()` / `WithSelectCTE()` for common table expressions
- **UNION / INTERSECT / EXCEPT** — `Union()`, `Intersect()`, `Except()` with `All` variants
- **Subquery in FROM** — `FromSubquery(builder, alias)` for nested selects
- **Window functions** — `RowNumber().Over().PartitionBy(...).OrderBy(...).As(alias)` and more
- **JSONB / array operators** — `Cond.JsonContains`, `Cond.JsonHasKey`, `Cond.ArrayOverlaps`, `Cond.ArrayContains`, and cross-dialect `Cond.JsonPath` / `JSONText` expression rewrites for PostgreSQL/MySQL/SQLite
- **Batch inserts** — `InsertBuilder.BatchSize(n)` splits multi-row inserts into chunks
- **Typed conflict helpers** — `OnConflictDoNothing(cols...)` and `OnConflictDoUpdate(conflictCols, updateCols...)` render `ON CONFLICT` on PostgreSQL/SQLite and `INSERT IGNORE` / `ON DUPLICATE KEY UPDATE` on MySQL
- **Generated IDs & update-or-insert** — `InsertGetID()` / `InsertGetIDColumn(col)` and `DB.UpdateOrInsert(ctx, table, attributes, values)`
- **Arithmetic updates** — `UpdateBuilder.Increment(col, by)` and `Decrement(col, by)`
- **Generics** — Go 1.27 generic methods on `SelectBuilder` (`Get[T]`, `First[T]`, `Sole[T]`, `Value[T]`, `Pluck[T]`, `Find[T]`, `FindBy[T]`, `Sum/Avg/Min/Max[T]`, `SimplePaginate[T]`, `CursorPaginate[T]`, `PaginateWithCount[T]`, `Chunk/Lazy/ChunkByID/LazyByID[T]`), `DB.RawSelect[T]`/`RawSelectOne[T]`, `PreparedStmt.Get[T]`/`First[T]`, plus package-level `Value`, `Pluck`, `Sum`, `First`, `Sole`, `Find`, `FindBy`, `Select`, `SelectOne`, `Raw[T]`, `Chunk`, `Lazy`, `ChunkByID`, `LazyByID`
- **Chunked streaming** — `Chunk[T]`/`Lazy[T]` (LIMIT/OFFSET) and `ChunkByID[T]`/`LazyByID[T]` (keyset pagination)
- **Typed & subquery joins** — `JoinOn`, `LeftJoinOn`, `RightJoinOn`, `CrossJoin`, `JoinSub`, `LeftJoinSub`, `RightJoinSub`
- **Subquery predicates** — `Cond.Exists`, `Cond.NotExists`, `Cond.InSubquery`, `Cond.NotInSubquery`
- **More predicates** — `Cond.NotIn`, `Cond.NotLike`, `Cond.NotBetween`, validated `Cond.Column`
- **Select-list control** — `Distinct`, `Columns`, `Reselect`
- **Encrypted columns** — `DB.WithEncrypter`, built-in AES-GCM `NewAESEncrypter`, and `Encrypted[T]` values/fields with transparent bind/scan
- **Full-text search** — `WhereFullText` and `OrderByRelevance` for PostgreSQL (`tsvector`) and MySQL/MariaDB (`MATCH ... AGAINST`) with `Blueprint.FullText`
- **Vectors** — `Vector` type, `WhereVectorSimilarTo`, `OrderByVectorDistance`, and `Blueprint.Vector` for PostgreSQL/pgvector
- **Migrations** — `MigrateUp`, `MigrateDown`, `MigrateTo`, `MigrateStep` via `golang-migrate`, plus Go-defined `Migration` entries and `Migrator` (`Migrate`, `Rollback`, `Applied`)
- **Struct metadata & snake_case** — exported `Fields`, `FieldsSnake`, `ColumnName`; opt-in `DBConfig.SnakeCaseColumns` / `DB.WithSnakeCase(true)` enables snake_case column fallback and sqlx scanning for untagged fields
- **Raw ordering** — `OrderByRaw(sql, args...)` on SELECT, UPDATE, and DELETE builders
- **Returning scans & Truncate** — `One`/`All` scans on `RETURNING` for INSERT/UPDATE/DELETE, plus dialect-aware `DB.Truncate` / `TxDB.Truncate`
- **Schema builder** — `DB.Schema()` / `TxDB.Schema()` with `Blueprint` column types/modifiers/indexes/foreign keys, `Create`, `Alter`, `Drop`, `DropIfExists`, `Rename`, `HasTable`/`HasColumn`/`HasColumns`/`HasView`/`HasIndex`/`HasUnique`, list introspection (`Tables`, `Views`, `Columns`, `Indexes`, `ForeignKeys`, `Types`), and SQL `DumpSchema`/`LoadSchema`
- **Conditional Where** — `WhereIf(cond, pred)` for dynamic filters
- **Sort whitelist** — `AllowSort(cols...)` prevents ORDER BY injection
- **Streaming** — `Each()` avoids loading entire result sets
- **Raw SQL** — `RawOne` / `RawAll` / `RawExec` escape hatches

## Documentation

| File | Description |
|---|---|
| `docs/ARCHITECTURE.md` | Design philosophy, layers, immutability, dependencies |
| `docs/TESTS.md` | Test tiers, coverage, how to run |
| `docs/LIMITATIONS.md` | Known limitations |
| `example_test.go` | 109 runnable examples covering every API surface, verified by `go test` |
| `examples/basic/` | Full SQLite example with migrations, CRUD, pagination |
| `examples/addressbook/` | HTTP API server using `kern` + `xdb` |

## Dependencies

- `github.com/jmoiron/sqlx` — execution and struct scanning
- `github.com/golang-migrate/migrate/v4` — migration engine (optional)

No ORM, no reflection-based cloning, no implicit database driver imports.

## Kern integration

For kern applications, [`kxdb`](https://github.com/mobentum/kern/tree/main/extensions/kxdb) provides named connections, request-scoped context injection, and per-request transaction middleware on top of xdb.

## Design notes

- **Same builders in transactions** — `TxDB.Select()` / `Insert()` / `Update()` / `Delete()` return the exact same builder types as `DB`. No separate `Tx*Builder` types to learn. Nested `TxDB.Tx()` calls use savepoints; `DB.TxRetry()` retries serialization/deadlock failures.
- **Immutability** — every chain method returns a new copy; fork freely.
- **Dialect-aware** — PostgreSQL (`$N`), MySQL/SQLite (`?`), `ON CONFLICT` vs `ON DUPLICATE KEY`.
- **Observability** — errors include SQL and args via `QueryError`; optional `slog` logging; driver errors translated to sentinels.

## Struct reflection

xdb can derive columns and values from your struct's `db:` tags — the same tags used by `sqlx` for struct scanning.

### INSERT from struct

```go
type User struct {
    ID    string `db:"id"`
    Name  string `db:"name"`
    Email string `db:"email"`
}

user := User{ID: "u1", Name: "Alice", Email: "a@x.com"}
db.Insert("users").Struct(&user).Exec(ctx)
// → INSERT INTO users (id,name,email) VALUES ($1,$2,$3)
```

### Batch INSERT from slice

```go
users := []User{{ID: "u1", Name: "Alice"}, {ID: "u2", Name: "Bob"}}
db.Insert("users").StructSlice(users).Exec(ctx)
// → INSERT INTO users (id,name) VALUES ($1,$2), ($3,$4)
```

### Partial UPDATE from struct

Zero-value fields are excluded so you can pass a partial struct safely:

```go
db.Update("users").Struct(User{ID: "u1", Name: "New Name"}).
    Where(Cond.Eq("id", "u1")).Exec(ctx)
// → UPDATE users SET id = $1, name = $2 WHERE id = $3
//   email is "" → zero → excluded
```

### Auto-columns in SELECT

When you call `Select()` without columns, `One`/`All` infer them from the destination struct:

```go
var u User   // has db:"id, name, email" tags
db.Select().From("users").Where(Cond.Eq("id", "u1")).One(ctx, &u)
// → SELECT id, name, email FROM users WHERE id = $1
```

### Struct metadata and snake_case

`Fields`, `FieldsSnake`, and `ColumnName` expose struct-to-column metadata:

```go
xdb.Fields(reflect.TypeOf(User{}))       // explicit db tags only
xdb.FieldsSnake(reflect.TypeOf(User{}))  // also untagged fields via xdb.ColumnName
xdb.ColumnName("UserID")                 // "user_id"
```

Set `DBConfig.SnakeCaseColumns: true` (or call `db.WithSnakeCase(true)`) to fall back to snake_case for exported fields without a `db:` tag in `Struct`, `StructSlice`, auto-column `SELECT`, `ChunkByID` lookup, and `sqlx` scanning.

### Tag rules

Consistent with `sqlx`/`gorm` conventions.

| Tag / state | Behaviour |
|---|---|
| `db:"col"` | Column included |
| `db:"-"` | Column skipped |
| No `db:` tag | Column skipped by default; `ColumnName(field)` when `SnakeCaseColumns` is enabled |
| Unexported field | Column skipped |
| Embedded struct | Recurse (multi-level support) |
| `sql.Scanner` types | Treated as leaf (not recursed) |

## Quick reference

```go
// SELECT
db.Select("id", "name").From("users").Where(Cond.Eq("id", id)).One(ctx, &user)
user, _ := db.Select("id", "name").From("users").Where(Cond.Eq("id", id)).First[User](ctx)
users, _ := db.Select("id", "name").From("users").OrderBy("name", ASC).Get[User](ctx)
db.Select("*").From("users").OrderBy("name", ASC).All(ctx, &users)
db.Select("*").From("users").Count(ctx)
db.Select("1").From("users").Where(Cond.Eq("email", e)).Exists(ctx)
db.Select("*").FromSubquery(inner, "sub").All(ctx, &results)
db.Select("email").From("users").Distinct().All(ctx, &results)
db.Select("id").From("users").Columns("name", "email").Reselect("name").All(ctx, &results)
db.Select("*").From("orders").
    JoinOn("users", "users.id", "=", "orders.user_id").
    LeftJoinSub(totals, "t", "t.user_id", "=", "users.id").All(ctx, &orders)
active.Union(archived).OrderBy("name", ASC).All(ctx, &results)

// INSERT
db.Insert("users").Columns("id", "name").Values(id, name).Exec(ctx)
db.Insert("users").Columns("id", "name").Values(id, name).Returning("id").One(ctx, &u)
ids, err := db.Insert("users").Columns("id", "name").Values(id, name).Returning("id").All(ctx, &ids)
db.Insert("users").Columns("id", "name").Values(id, name).InsertGetID(ctx)
db.Insert("users").SetMap(m).OnConflict("(id) DO UPDATE SET name = EXCLUDED.name").Exec(ctx)
db.Insert("users").Columns("id", "name").Values(id, name).OnConflictDoNothing("id").Exec(ctx)
db.Insert("users").Columns("id", "name").Values(id, name).OnConflictDoUpdate([]string{"id"}).Exec(ctx)
db.Insert("users").Values("1", "A").Values("2", "B").BatchSize(100).Exec(ctx)
db.UpdateOrInsert(ctx, "users", map[string]any{"email": e}, map[string]any{"name": "Alice"})

// UPDATE
db.Update("users").Set("name", "Bob").Where(Cond.Eq("id", id)).Exec(ctx)
db.Update("users").Set("name", "Bob").ExecMustAffect(ctx)
db.Update("products").SetExpr("price", "price * ?", 1.10).Exec(ctx)
db.Update("accounts").Increment("balance", 100).Where(Cond.Eq("id", id)).Exec(ctx)
db.Update("accounts").Decrement("attempts", 1).Where(Cond.Eq("id", id)).Exec(ctx)

// DELETE
db.Delete("users").Where(Cond.Eq("id", id)).Exec(ctx)
deleted, err := db.Delete("sessions").Where(Cond.Lt("expires_at", t)).Returning("id").One(ctx, &id)
deletedIDs, err := db.Delete("sessions").Where(Cond.Eq("user_id", uid)).Returning("id").All(ctx, &ids)
db.Truncate(ctx, "sessions")

// Transactions
db.Tx(ctx, func(tx *xdb.TxDB) error {
    tx.Update("accounts").SetExpr("balance", "balance - ?", 100).Where(Cond.Eq("id", a)).ExecMustAffect(ctx)
    tx.Update("accounts").SetExpr("balance", "balance + ?", 100).Where(Cond.Eq("id", b)).ExecMustAffect(ctx)
    return nil
})
db.Tx(ctx, func(tx *xdb.TxDB) error {
    return tx.Tx(ctx, func(inner *xdb.TxDB) error { // nested savepoint
        _, err := inner.Insert("users").Columns("id").Values("u2").Exec(ctx)
        return err
    })
})
err := db.TxRetry(ctx, 3, func(tx *xdb.TxDB) error { /* retried on ErrSerialization/ErrLockTimeout */ return nil })
db.Tx(ctx, func(tx *xdb.TxDB) error {
    tx.AfterCommit(func(ctx context.Context) error { /* runs after outermost commit */ return nil })
    return nil
})
db = db.WithTransactionObserver(func(ev xdb.TransactionEvent) { /* Begin/Commit/Rollback/Savepoint */ })
db = db.WithTracer(otel.Tracer("app/db"))
stmt, err := db.PrepareContext(ctx, "SELECT name FROM users WHERE id = $1")

// Pagination
result, _ := xdb.Paginate[Post](ctx, db.Select("id", "title").From("posts"), Page{Number: 1, Size: 20})
result, _ := xdb.PaginateWithCount[Post](ctx, db.Select("id", "title").From("posts"), Page{Number: 1, Size: 20})
simple, _ := xdb.SimplePaginate[Post](ctx, db.Select("id", "title").From("posts"), Page{Number: 1, Size: 20})
cursorPage, _ := xdb.CursorPaginate[Post](ctx, db.Select("id", "title").From("posts"), xdb.CursorOrder{Column: "id", Dir: ASC}, 20, cursor)

// Read helpers & chunking
name, _ := xdb.Value[string](ctx, db.Select().From("users").Where(Cond.Eq("id", id)), "name")
names, _ := xdb.Pluck[string](ctx, db.Select().From("users").OrderBy("name", ASC), "name")
total, _ := xdb.Sum[int](ctx, db.Select().From("orders"), "amount")
unique, _ := db.Select().From("users").CountDistinct(ctx, "email")
user, _ := xdb.First[User](ctx, db.Select().From("users").OrderBy("id", ASC))
user, _ = xdb.Sole[User](ctx, db.Select().From("users").Where(Cond.Eq("id", id))) // ErrNotFound / ErrMultipleRows
user, _ = xdb.Find[User](ctx, db.Select().From("users"), id)
user, _ = xdb.FindBy[User](ctx, db.Select().From("users"), "email", e)
for rows, err := range xdb.Chunk[User](ctx, db.Select().From("users").OrderBy("id", ASC), 500) {
    _ = rows; _ = err
}
for user, err := range xdb.Lazy[User](ctx, db.Select().From("users").OrderBy("id", ASC), 500) {
    _ = user; _ = err
}
for rows, err := range xdb.ChunkByID[User](ctx, db.Select().From("users"), 500, "id") {
    _ = rows; _ = err
}
for user, err := range xdb.LazyByID[User](ctx, db.Select().From("users"), 500, "id") {
    _ = user; _ = err
}

// Locking
db.Select("*").From("orders").Lock(ForUpdate().SkipLocked()).All(ctx, &orders)

// CTE
db.CTE().WithCTE("recent", `SELECT * FROM orders WHERE created_at > NOW() - INTERVAL '7 days'`).
    Select("id", "total").From("recent").All(ctx, &results)

// Window functions
db.Select("name", RowNumber().Over().PartitionBy("dept").OrderBy("salary", DESC).As("rank")).
    From("employees").All(ctx, &results)

// Migrations
db.MigrateUp(embedFS, "migrations")
applied, err := xdb.Migrator{DB: db, Migrations: []xdb.Migration{
    {Name: "001_create_users", Run: createUsers, Down: dropUsers},
}}.Migrate(ctx)
applied, err = m.Fresh(ctx)

// Raw ordering
db.Select("id").From("users").OrderByRaw("CASE WHEN id = ? THEN 0 ELSE 1 END, id ASC", id).All(ctx, &users)

// Schema
err := db.Schema().Create(ctx, "users", func(t *xdb.Blueprint) {
    t.ID()
    t.String("email").Unique()
    t.Boolean("active").Default(true)
    t.Timestamps()
})
err = db.Schema().Alter(ctx, "users", func(t *xdb.Blueprint) {
    t.String("nickname").Nullable()
    t.Index("nickname")
})
ok, err := db.Schema().HasTable(ctx, "users")
tables, err := db.Schema().Tables(ctx)
cols, err := db.Schema().Columns(ctx, "users")
fks, err := db.Schema().ForeignKeys(ctx, "users")
err = db.DumpSchema(ctx, "schema.sql", true)
err = db.LoadSchema(ctx, "schema.sql")

// Conditions
Cond.Eq, Cond.NotEq, Cond.Gt, Cond.Lt, Cond.GtOrEq, Cond.LtOrEq
Cond.Like, Cond.ILike, Cond.NotLike, Cond.IsNull, Cond.IsNotNull
Cond.In, Cond.NotIn, Cond.Between, Cond.NotBetween, Cond.Search, Cond.Raw
Cond.Column("updated_at", ">", "created_at")
Cond.Exists(sub), Cond.NotExists(sub), Cond.InSubquery("id", sub), Cond.NotInSubquery("id", sub)
Cond.JsonPath("data", "user.name").Eq("Alice"), Cond.JsonPath("data", "items[0].name").Like("go%")
xdb.JSONText("data", "user.name") // select/order expression rewritten per dialect
Cond.JsonContains, Cond.JsonHasKey
Cond.ArrayOverlaps, Cond.ArrayContains
Cond.And(preds...), Cond.Or(preds...)

// Error handling
err := db.Insert("users").Columns("email").Values("dupe@x.com").Exec(ctx)
if errors.Is(err, xdb.ErrDuplicateKey) { /* handle gracefully */ }
if errors.Is(err, xdb.ErrForeignKeyViolation) { /* handle gracefully */ }
if errors.Is(err, xdb.ErrSerialization) { /* retry */ }
if errors.Is(err, xdb.ErrLockTimeout) { /* retry */ }
if errors.Is(err, xdb.ErrCheckViolation) { /* handle constraint */ }
if errors.Is(err, xdb.ErrNotNullViolation) { /* handle constraint */ }
if errors.Is(err, xdb.ErrMultipleRows) { /* Sole matched more than one row */ }

// Raw SQL
db.RawOne(ctx, &count, "SELECT COUNT(*) FROM users WHERE active = $1", true)
users, err := xdb.Select[User](ctx, db, "SELECT * FROM users WHERE active = $1", true)
user, err := xdb.SelectOne[User](ctx, db, "SELECT * FROM users WHERE id = $1", id)
users, err = db.RawSelect[User](ctx, "SELECT * FROM users WHERE active = $1", true)
user, err = db.RawSelectOne[User](ctx, "SELECT * FROM users WHERE id = $1", id)
q := xdb.Raw[User](ctx, db)
users, err = q.All("SELECT * FROM users WHERE active = $1", true)
user, err = q.One("SELECT * FROM users WHERE id = $1", id)
n, err := q.Exec("UPDATE users SET active = $1 WHERE id = $2", false, id)
```

## Database support

| Database | Placeholder | RETURNING | Driver |
|---|---|---|---|
| PostgreSQL | `$N` | ✅ | `lib/pq` or `pgx` |
| MySQL / MariaDB | `?` | ❌ (< 8.0.21) | `go-sql-driver/mysql` |
| SQLite | `?` | ✅ (≥ 3.35) | `mattn/go-sqlite3` or `modernc.org/sqlite` |

All dialects are exercised against real databases in CI (sqlite3, postgres:16, mysql:8, mariadb:11) and locally via `tests/docker-compose.yml`. `Driver: "mariadb"` is accepted as an alias for the MySQL driver. See `make test-realdb-mariadb`. MySQL migrations via golang-migrate require a DSN with `multiStatements=true`; see `make test-realdb-mysql`. For the `WrapWithDialect` escape hatch, use the exported dialect constructors `xdb.Postgres()`, `xdb.MySQL()`, `xdb.SQLite()`.

`InsertGetID` uses `RETURNING id` on PostgreSQL and `LastInsertId` on MySQL/SQLite; use `InsertGetIDColumn(ctx, column)` when the generated key is not named `id`. `UpdateOrInsert` checks existence before writing, so concurrent callers can race; prefer `OnConflictDoUpdate` with a unique index when atomic deduplication is required.
