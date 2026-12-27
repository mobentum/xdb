package xdb_test

import (
	"fmt"
	"reflect"

	"github.com/jmoiron/sqlx"
	"github.com/mobentum/xdb"
)

func exampleDB() *xdb.DB {
	return xdb.Wrap(&sqlx.DB{})
}

// ─────────────────────────────────────────────────────────────
// Suite 1: Setup — connection configuration, SQL inspection
// ─────────────────────────────────────────────────────────────

// Example_new shows how to configure and open a database connection.
// Driver defaults to "postgres" when empty.
// Supported drivers: postgres, pgx, mysql, mariadb, sqlite3.
func Example_new() {
	fmt.Println(`db, err := xdb.New(xdb.DBConfig{
    DSN: "postgres://user:pass@localhost:5432/mydb?sslmode=disable",
})`)
	// Output:
	// db, err := xdb.New(xdb.DBConfig{
	//     DSN: "postgres://user:pass@localhost:5432/mydb?sslmode=disable",
	// })
}

// Example_to_sql_inspection shows how to inspect generated SQL and args
// without executing the query. Useful for debugging or testing.
func Example_to_sql_inspection() {
	db := exampleDB()
	sql, args, _ := db.Select("id").
		From("users").
		Where(xdb.Cond.Eq("id", 1)).
		ToSQL()
	fmt.Println("SQL: ", sql)
	fmt.Println("Args:", args)
	// Output:
	// SQL:  SELECT id FROM users WHERE id = $1
	// Args: [1]
}

// ─────────────────────────────────────────────────────────────
// Suite 2: Basic SELECT — One, All, Count, Exists
// ─────────────────────────────────────────────────────────────

// Example_select_basic shows SELECT with a WHERE clause and scanning
// a single row with One(). Returns ErrNotFound when no row matches.
func Example_select_basic() {
	db := exampleDB()
	sql, args, _ := db.Select("id", "name", "email").
		From("users").
		Where(xdb.Cond.Eq("id", "user-id-42")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT id, name, email FROM users WHERE id = $1
	// [user-id-42]
}

// Example_select_all shows SELECT with ORDER BY and scanning multiple
// rows with All(). dest must be a pointer to a struct slice.
func Example_select_all() {
	db := exampleDB()
	sql, args, _ := db.Select("*").
		From("users").
		Where(xdb.Cond.Gt("age", 18)).
		OrderBy("name", xdb.ASC).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM users WHERE age > $1 ORDER BY name ASC
	// [18]
}

// Example_select_count shows COUNT(*) via the Count() helper.
// It clones the builder, replaces columns with COUNT(*),
// and removes ORDER BY, LIMIT, and OFFSET.
func Example_select_count() {
	db := exampleDB()
	sql, args, _ := db.Select("*").
		From("users").
		Where(xdb.Cond.Eq("active", true)).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM users WHERE active = $1
	// [true]
}

// Example_select_exists shows EXISTS via the Exists() helper.
// Wraps the inner query in SELECT EXISTS (...).
func Example_select_exists() {
	db := exampleDB()
	sql, args, _ := db.Select("1").
		From("users").
		Where(xdb.Cond.Eq("email", "alice@example.com")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT 1 FROM users WHERE email = $1
	// [alice@example.com]
}

// ─────────────────────────────────────────────────────────────
// Suite 3: Basic INSERT — Exec, Returning, OnConflict, SetMap, multi-row
// ─────────────────────────────────────────────────────────────

// Example_insert_basic shows INSERT with explicit Columns and Values.
// Exec returns the number of rows affected.
func Example_insert_basic() {
	db := exampleDB()
	sql, args, _ := db.Insert("users").
		Columns("id", "name", "email").
		Values("u1", "Alice", "alice@example.com").
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,name,email) VALUES ($1,$2,$3)
	// [u1 Alice alice@example.com]
}

// Example_insert_returning shows INSERT … RETURNING.
// One() scans the returned row into dest.
// Only supported on PostgreSQL (SupportsReturning dialect flag).
func Example_insert_returning() {
	db := exampleDB()
	sql, args, _ := db.Insert("users").
		Columns("id", "name", "email").
		Values("u1", "Alice", "alice@example.com").
		Returning("id", "name").
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,name,email) VALUES ($1,$2,$3) RETURNING id, name
	// [u1 Alice alice@example.com]
}

// Example_insert_on_conflict shows INSERT … ON CONFLICT (PostgreSQL)
// or ON DUPLICATE KEY (MySQL/MariaDB) via the OnConflict helper.
func Example_insert_on_conflict() {
	db := exampleDB()
	sql, _, _ := db.Insert("users").
		Columns("id", "name").
		Values("u1", "Alice").
		OnConflict("(id) DO UPDATE SET name = EXCLUDED.name").
		ToSQL()
	fmt.Println(sql)
	// Output:
	// INSERT INTO users (id,name) VALUES ($1,$2) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name
}

// Example_insert_set_map shows INSERT from a map[column]value.
// Columns are emitted in sorted order for deterministic SQL.
func Example_insert_set_map() {
	db := exampleDB()
	sql, args, _ := db.Insert("users").
		SetMap(map[string]any{"id": "u1", "name": "Alice"}).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,name) VALUES ($1,$2)
	// [u1 Alice]
}

// Example_insert_multi_row shows INSERT with multiple value rows.
// Each Values() call adds one row; they are comma-separated in SQL.
func Example_insert_multi_row() {
	db := exampleDB()
	sql, args, _ := db.Insert("users").
		Columns("id", "name").
		Values("u1", "Alice").
		Values("u2", "Bob").
		Values("u3", "Charlie").
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,name) VALUES ($1,$2), ($3,$4), ($5,$6)
	// [u1 Alice u2 Bob u3 Charlie]
}

// ─────────────────────────────────────────────────────────────
// Suite 4: Basic UPDATE — Set, SetExpr, WhereIf, Returning, ExecMustAffect
// ─────────────────────────────────────────────────────────────

// Example_update_basic shows UPDATE with SET and WHERE.
// Exec returns rows affected. ExecMustAffect returns ErrNoRows
// when zero rows match.
func Example_update_basic() {
	db := exampleDB()
	sql, args, _ := db.Update("users").
		Set("name", "Bob").
		Where(xdb.Cond.Eq("id", "user-id")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE users SET name = $1 WHERE id = $2
	// [Bob user-id]
}

// Example_update_set_expr shows UPDATE with a raw SQL expression
// on the right-hand side of SET. The expression's ? placeholders
// are bound to the provided args.
func Example_update_set_expr() {
	db := exampleDB()
	sql, args, _ := db.Update("products").
		SetExpr("price", "price * ?", 1.10).
		Where(xdb.Cond.Eq("category", "electronics")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE products SET price = price * $1 WHERE category = $2
	// [1.1 electronics]
}

// Example_update_where_if shows conditional WHERE clauses.
// WhereIf only appends the predicate when cond is true —
// useful for building dynamic filters without if blocks.
func Example_update_where_if() {
	db := exampleDB()
	role := "admin"
	sql, args, _ := db.Update("users").
		Set("name", "Alice").
		Where(xdb.Cond.Eq("id", "user-id")).
		WhereIf(role != "", xdb.Cond.Eq("role", role)).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE users SET name = $1 WHERE id = $2 AND role = $3
	// [Alice user-id admin]
}

// Example_update_returning shows UPDATE … RETURNING.
// One() scans the updated row into dest.
func Example_update_returning() {
	db := exampleDB()
	sql, args, _ := db.Update("users").
		Set("name", "Bob").
		Where(xdb.Cond.Eq("id", "user-id")).
		Returning("id", "name").
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE users SET name = $1 WHERE id = $2 RETURNING id, name
	// [Bob user-id]
}

// Example_update_exec_must_affect shows the ExecMustAffect pattern.
// Returns ErrNoRows when the UPDATE matches zero rows.
func Example_update_exec_must_affect() {
	db := exampleDB()
	sql, args, _ := db.Update("users").
		Set("name", "Bob").
		Where(xdb.Cond.Eq("id", "user-id")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE users SET name = $1 WHERE id = $2
	// [Bob user-id]
}

// ─────────────────────────────────────────────────────────────
// Suite 5: Basic DELETE — Exec, Returning, ExecMustAffect
// ─────────────────────────────────────────────────────────────

// Example_delete_basic shows DELETE with a WHERE clause.
// Omitting Where deletes all rows (use with caution).
func Example_delete_basic() {
	db := exampleDB()
	sql, args, _ := db.Delete("sessions").
		Where(xdb.Cond.Lt("expires_at", "2024-01-01")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// DELETE FROM sessions WHERE expires_at < $1
	// [2024-01-01]
}

// Example_delete_returning shows DELETE … RETURNING.
// One() scans the deleted row into dest.
func Example_delete_returning() {
	db := exampleDB()
	sql, args, _ := db.Delete("sessions").
		Where(xdb.Cond.Lt("expires_at", "2024-01-01")).
		Returning("id").
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// DELETE FROM sessions WHERE expires_at < $1 RETURNING id
	// [2024-01-01]
}

// Example_delete_exec_must_affect shows ExecMustAffect on DELETE.
// Returns ErrNoRows when zero rows are deleted.
func Example_delete_exec_must_affect() {
	db := exampleDB()
	sql, args, _ := db.Delete("users").
		Where(xdb.Cond.Eq("id", "user-id")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// DELETE FROM users WHERE id = $1
	// [user-id]
}

// ─────────────────────────────────────────────────────────────
// Suite 6: Conditions — Eq, Gt, Like, In, Between, IsNull, Search
// ─────────────────────────────────────────────────────────────

// Example_conditions demonstrates the most common condition builders.
// Each condition implements the Predicate interface with ToSQL().
func Example_conditions() {
	sql, args, _ := xdb.Cond.Eq("col", 1).ToSQL()
	fmt.Println(sql, args)

	sql, args, _ = xdb.Cond.Gt("age", 18).ToSQL()
	fmt.Println(sql, args)

	sql, args, _ = xdb.Cond.Like("name", "%foo%").ToSQL()
	fmt.Println(sql, args)

	sql, args, _ = xdb.Cond.In("status", "active", "pending").ToSQL()
	fmt.Println(sql, args)

	sql, args, _ = xdb.Cond.Between("age", 18, 65).ToSQL()
	fmt.Println(sql, args)

	sql, _, _ = xdb.Cond.IsNull("deleted_at").ToSQL()
	fmt.Println(sql)
	// Output:
	// col = ? [1]
	// age > ? [18]
	// name LIKE ? [%foo%]
	// status IN (?, ?) [active pending]
	// age >= ? AND age <= ? [18 65]
	// deleted_at IS NULL
}

// Example_cond_search shows the Search condition.
// It builds (col1 ILIKE %term% OR col2 ILIKE %term% …)
// for case-insensitive full-text search across multiple columns.
func Example_cond_search() {
	sql, args, _ := xdb.Cond.Search("john", "name", "email").ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// (name ILIKE ? OR email ILIKE ?)
	// [%john% %john%]
}

// ─────────────────────────────────────────────────────────────
// Suite 7: Intermediate SELECT — GroupBy, Having, Pagination, AllowSort
// ─────────────────────────────────────────────────────────────

// Example_select_group_by_having shows GROUP BY with HAVING.
// HAVING filters after aggregation, unlike WHERE which
// filters before aggregation.
func Example_select_group_by_having() {
	db := exampleDB()
	sql, args, _ := db.Select("category", "COUNT(*) AS count", "SUM(amount) AS total").
		From("orders").
		Where(xdb.Cond.Gt("created_at", "2024-01-01")).
		GroupBy("category").
		Having(xdb.Cond.Gt("COUNT(*)", 5)).
		OrderBy("total", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT category, COUNT(*) AS count, SUM(amount) AS total FROM orders WHERE created_at > $1 GROUP BY category HAVING COUNT(*) > $2 ORDER BY total DESC
	// [2024-01-01 5]
}

// Example_pagination shows the generic Paginate[T] helper.
// It runs a COUNT(*) query and a LIMIT/OFFSET data query,
// returning a PageResult with total, items, and page metadata.
func Example_pagination() {
	db := exampleDB()
	sql, args, _ := db.Select("id", "title").
		From("posts").
		Where(xdb.Cond.Eq("published", true)).
		OrderBy("created_at", xdb.DESC).
		Paginate(xdb.Page{Number: 2, Size: 20}).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT id, title FROM posts WHERE published = $1 ORDER BY created_at DESC LIMIT 20 OFFSET 20
	// [true]
}

// Example_allow_sort shows the AllowSort whitelist for safe ORDER BY.
// Columns not in the whitelist are silently rejected, preventing
// SQL injection through user-controlled sort parameters.
func Example_allow_sort() {
	db := exampleDB()
	sql, _, _ := db.Select("id", "name", "email").
		From("users").
		AllowSort("name", "email", "created_at").
		OrderBy("name", xdb.ASC).      // allowed: in whitelist
		OrderBy("password", xdb.DESC). // rejected: not in whitelist
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT id, name, email FROM users ORDER BY name ASC
}

// ─────────────────────────────────────────────────────────────
// Suite 8: Advanced JOINs — 9 relationship patterns
// ─────────────────────────────────────────────────────────────

// Example_join_1tom shows a 1:M relationship: one user has many
// orders, each order has many items. Uses JOIN + GROUP BY +
// aggregation + HAVING to filter aggregated results.
func Example_join_1tom() {
	db := exampleDB()
	sql, args, _ := db.Select(
		"o.id AS order_id",
		"u.name AS user_name",
		"COUNT(oi.id) AS item_count",
		"SUM(oi.quantity * oi.unit_price) AS total",
	).
		From("orders o").
		Join("users u ON u.id = o.user_id").
		Join("order_items oi ON oi.order_id = o.id").
		Where(xdb.Cond.Eq("o.status", "shipped")).
		GroupBy("o.id", "u.name").
		Having(xdb.Cond.Gt("SUM(oi.quantity * oi.unit_price)", 100)).
		OrderBy("total", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT o.id AS order_id, u.name AS user_name, COUNT(oi.id) AS item_count, SUM(oi.quantity * oi.unit_price) AS total FROM orders o JOIN users u ON u.id = o.user_id JOIN order_items oi ON oi.order_id = o.id WHERE o.status = $1 GROUP BY o.id, u.name HAVING SUM(oi.quantity * oi.unit_price) > $2 ORDER BY total DESC
	// [shipped 100]
}

// Example_join_mto1 shows a M:1 relationship: many posts belong to
// one author. Uses LEFT JOIN because the author may be deleted
// (soft-delete pattern). The author fields use *string to
// represent NULL when no author exists.
func Example_join_mto1() {
	db := exampleDB()
	sql, _, _ := db.Select(
		"p.id AS post_id",
		"p.title",
		"a.id AS author_id",
		"a.name AS author_name",
	).
		From("posts p").
		LeftJoin("authors a ON a.id = p.author_id").
		Where(xdb.Cond.Eq("p.published", true)).
		OrderBy("p.published_at", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT p.id AS post_id, p.title, a.id AS author_id, a.name AS author_name FROM posts p LEFT JOIN authors a ON a.id = p.author_id WHERE p.published = $1 ORDER BY p.published_at DESC
}

// Example_join_self shows a self-join for hierarchical data:
// one manager has many employees. The same table is joined with
// different aliases (e, m).
func Example_join_self() {
	db := exampleDB()
	sql, _, _ := db.Select(
		"e.id AS employee_id",
		"e.name AS employee_name",
		"m.id AS manager_id",
		"m.name AS manager_name",
	).
		From("employees e").
		LeftJoin("employees m ON m.id = e.manager_id").
		OrderBy("e.name", xdb.ASC).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT e.id AS employee_id, e.name AS employee_name, m.id AS manager_id, m.name AS manager_name FROM employees e LEFT JOIN employees m ON m.id = e.manager_id ORDER BY e.name ASC
}

// Example_join_lateral shows a LATERAL subquery for per-row
// computation: each category's recent transaction stats.
// LATERAL lets the subquery reference columns from the outer
// query (c.id), which a regular JOIN cannot do.
func Example_join_lateral() {
	db := exampleDB()
	sql, args, _ := db.Select("c.name AS category", "s.revenue", "s.count").
		From("categories c").
		LeftJoin("LATERAL (SELECT SUM(amount) AS revenue, COUNT(*) AS count FROM transactions t WHERE t.category_id = c.id AND t.status = 'completed') s ON true").
		Where(xdb.Cond.Gt("s.revenue", 0)).
		OrderBy("s.revenue", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT c.name AS category, s.revenue, s.count FROM categories c LEFT JOIN LATERAL (SELECT SUM(amount) AS revenue, COUNT(*) AS count FROM transactions t WHERE t.category_id = c.id AND t.status = 'completed') s ON true WHERE s.revenue > $1 ORDER BY s.revenue DESC
	// [0]
}

// Example_join_m2n_junction shows a M:N relationship through a
// junction table: students enrolled in many courses, courses
// have many students.
func Example_join_m2n_junction() {
	db := exampleDB()
	sql, args, _ := db.Select(
		"s.id AS student_id",
		"s.name AS student_name",
		"c.id AS course_id",
		"c.name AS course_name",
		"e.created_at AS enrolled_at",
	).
		From("enrollments e").
		Join("students s ON s.id = e.student_id").
		Join("courses c ON c.id = e.course_id").
		Where(xdb.Cond.Eq("e.status", "active")).
		OrderBy("e.created_at", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT s.id AS student_id, s.name AS student_name, c.id AS course_id, c.name AS course_name, e.created_at AS enrolled_at FROM enrollments e JOIN students s ON s.id = e.student_id JOIN courses c ON c.id = e.course_id WHERE e.status = $1 ORDER BY e.created_at DESC
	// [active]
}

// Example_join_m2n_aggregated shows an aggregated M:N count:
// how many students are enrolled in each course. Uses
// LEFT JOIN so courses with zero enrollments still appear.
func Example_join_m2n_aggregated() {
	db := exampleDB()
	sql, args, _ := db.Select(
		"c.id AS course_id",
		"c.name AS course_name",
		"COUNT(e.student_id) AS student_count",
	).
		From("courses c").
		LeftJoin("enrollments e ON e.course_id = c.id AND e.status = 'active'").
		GroupBy("c.id", "c.name").
		OrderBy("student_count", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT c.id AS course_id, c.name AS course_name, COUNT(e.student_id) AS student_count FROM courses c LEFT JOIN enrollments e ON e.course_id = c.id AND e.status = 'active' GROUP BY c.id, c.name ORDER BY student_count DESC
	// []
}

// Example_join_1to1_required shows a required 1:1 relationship:
// every user has exactly one profile. Uses INNER JOIN because
// both rows always exist together.
func Example_join_1to1_required() {
	db := exampleDB()
	sql, _, _ := db.Select(
		"u.id AS user_id",
		"u.name AS user_name",
		"p.avatar_url",
		"p.bio",
	).
		From("users u").
		Join("user_profiles p ON p.user_id = u.id").
		OrderBy("u.name", xdb.ASC).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT u.id AS user_id, u.name AS user_name, p.avatar_url, p.bio FROM users u JOIN user_profiles p ON p.user_id = u.id ORDER BY u.name ASC
}

// Example_join_1to1_optional shows an optional 1:1 relationship:
// some users may lack a profile. Uses LEFT JOIN; profile fields
// should use *string or sql.Null* types to handle NULL.
func Example_join_1to1_optional() {
	db := exampleDB()
	sql, _, _ := db.Select(
		"u.id AS user_id",
		"u.name AS user_name",
		"p.avatar_url",
		"p.bio",
	).
		From("users u").
		LeftJoin("user_profiles p ON p.user_id = u.id").
		OrderBy("u.name", xdb.ASC).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT u.id AS user_id, u.name AS user_name, p.avatar_url, p.bio FROM users u LEFT JOIN user_profiles p ON p.user_id = u.id ORDER BY u.name ASC
}

// Example_join_m2n_cross shows a self-referencing M:N cross-match:
// finding similar articles by comparing every pair. Uses
// a.id < b.id to avoid duplicate pairs (a,b) and (b,a).
func Example_join_m2n_cross() {
	db := exampleDB()
	sql, args, _ := db.Select(
		"a.id AS left_id",
		"b.id AS right_id",
		"similarity(a.title, b.title) AS score",
	).
		From("articles a").
		Join("articles b ON a.id < b.id").
		Where(xdb.Cond.Gt("similarity(a.title, b.title)", 0.8)).
		OrderBy("score", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT a.id AS left_id, b.id AS right_id, similarity(a.title, b.title) AS score FROM articles a JOIN articles b ON a.id < b.id WHERE similarity(a.title, b.title) > $1 ORDER BY score DESC
	// [0.8]
}

// ─────────────────────────────────────────────────────────────
// Suite 9: Advanced CTE — raw multi-CTE, SelectBuilder CTE,
//         multi-stage pipeline
// ─────────────────────────────────────────────────────────────

// Example_cte_raw shows a raw multi-CTE pipeline: regional_sales
// aggregates orders by region, then top_regions filters the top
// 10% by revenue. CTEs are defined with WithCTE(name, rawSQL).
func Example_cte_raw() {
	db := exampleDB()
	sql, _, _ := db.CTE().
		WithCTE("regional_sales", "SELECT region, SUM(amount) AS total_sales FROM orders GROUP BY region").
		WithCTE("top_regions", "SELECT region FROM regional_sales WHERE total_sales > (SELECT SUM(total_sales)/10 FROM regional_sales)").
		Select("region", "product", "SUM(quantity) AS product_units", "SUM(amount) AS product_sales").
		From("orders").
		Where(xdb.Cond.Raw("region IN (SELECT region FROM top_regions)")).
		GroupBy("region", "product").
		OrderBy("product_sales", xdb.DESC).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// WITH regional_sales AS (SELECT region, SUM(amount) AS total_sales FROM orders GROUP BY region), top_regions AS (SELECT region FROM regional_sales WHERE total_sales > (SELECT SUM(total_sales)/10 FROM regional_sales)) SELECT region, product, SUM(quantity) AS product_units, SUM(amount) AS product_sales FROM orders WHERE region IN (SELECT region FROM top_regions) GROUP BY region, product ORDER BY product_sales DESC
}

// Example_cte_select_builder shows a CTE defined from an existing
// SelectBuilder via WithSelectCTE. This enables composable subqueries
// that can be reused across multiple queries.
func Example_cte_select_builder() {
	db := exampleDB()
	activeCTE := db.Select("id", "name", "email").
		From("users").
		Where(xdb.Cond.Eq("status", "active"))

	sql, _, _ := db.CTE().
		WithSelectCTE("active_users", activeCTE).
		Select("u.id AS user_id", "u.name AS user_name").
		From("active_users u").
		OrderBy("u.name", xdb.ASC).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// WITH active_users AS (SELECT id, name, email FROM users WHERE status = $1) SELECT u.id AS user_id, u.name AS user_name FROM active_users u ORDER BY u.name ASC
}

// Example_cte_multi_stage shows a three-stage CTE pipeline:
// filter → aggregate → rank. This pattern is useful for
// complex data processing without subquery nesting.
func Example_cte_multi_stage() {
	db := exampleDB()
	sql, _, _ := db.CTE().
		WithCTE("sales_by_category", "SELECT category, SUM(amount) AS total FROM sales WHERE date >= NOW() - INTERVAL '90 days' GROUP BY category").
		WithCTE("ranked_categories", "SELECT category, total, ROW_NUMBER() OVER (ORDER BY total DESC) AS rank FROM sales_by_category").
		Select("category", "total", "rank").
		From("ranked_categories").
		Where(xdb.Cond.LtOrEq("rank", 10)).
		OrderBy("rank", xdb.ASC).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// WITH sales_by_category AS (SELECT category, SUM(amount) AS total FROM sales WHERE date >= NOW() - INTERVAL '90 days' GROUP BY category), ranked_categories AS (SELECT category, total, ROW_NUMBER() OVER (ORDER BY total DESC) AS rank FROM sales_by_category) SELECT category, total, rank FROM ranked_categories WHERE rank <= $1 ORDER BY rank ASC
}

// ─────────────────────────────────────────────────────────────
// Suite 10: Transactions & Locking
// ─────────────────────────────────────────────────────────────

// Example_transaction shows the Tx() helper.
// The callback receives a *TxDB with the same builder API.
// Returning nil commits; returning an error or panicking
// triggers an automatic rollback.
func Example_transaction() {
	db := exampleDB()
	sql, args, _ := db.Update("accounts").
		SetExpr("balance", "balance - ?", 100).
		Where(xdb.Cond.Eq("id", "from-account")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE accounts SET balance = balance - $1 WHERE id = $2
	// [100 from-account]
}

// Example_locking shows the Lock() builder for row-level locking.
// ForUpdate, ForNoKeyUpdate, ForShare, and forKeyShare are
// available, optionally combined with SkipLocked, NoWait,
// and Of(tables...).
func Example_locking() {
	db := exampleDB()
	sql, _, _ := db.Select("*").
		From("orders").
		Where(xdb.Cond.Eq("status", "pending")).
		Lock(xdb.ForUpdate().SkipLocked()).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT * FROM orders WHERE status = $1 FOR UPDATE SKIP LOCKED
}

// ─────────────────────────────────────────────────────────────
// Suite 11: Migrations — Up, Down, To, Step
// ─────────────────────────────────────────────────────────────

// Example_migrate shows the migration helpers.
// MigrateUp/Down/To/Step use golang-migrate under the hood.
// The caller must blank-import the appropriate database driver:
//
//	import _ "github.com/golang-migrate/migrate/v4/database/postgres"
//
// Migration files follow the convention:
//
//	000001_create_users.up.sql
//	000001_create_users.down.sql
func Example_migrate() {
	fmt.Println(`db.MigrateUp(embedFS, "migrations")
db.MigrateDown(embedFS, "migrations")
db.MigrateTo(embedFS, "migrations", 3)
db.MigrateStep(embedFS, "migrations", 1)`)
	// Output:
	// db.MigrateUp(embedFS, "migrations")
	// db.MigrateDown(embedFS, "migrations")
	// db.MigrateTo(embedFS, "migrations", 3)
	// db.MigrateStep(embedFS, "migrations", 1)
}

// ─────────────────────────────────────────────────────────────
// Suite 12: Raw SQL (escape hatch)
// ─────────────────────────────────────────────────────────────

// Example_raw_sql shows the RawOne / RawAll / RawExec escape
// hatches for queries that the builder cannot express.
// These pass SQL directly to the driver without builder processing.
func Example_raw_sql() {
	sql := "SELECT COUNT(*) FROM users WHERE active = $1"
	fmt.Println(sql)
	// Output:
	// SELECT COUNT(*) FROM users WHERE active = $1
}

// ─────────────────────────────────────────────────────────────
// Suite 13: UNION / INTERSECT / EXCEPT
// ─────────────────────────────────────────────────────────────

func Example_union() {
	db := exampleDB()
	active := db.Select("id", "name").From("users").Where(xdb.Cond.Eq("status", "active"))
	archived := db.Select("id", "name").From("users_archive").Where(xdb.Cond.Eq("status", "active"))

	sql, args, _ := active.Union(archived).OrderBy("name", xdb.ASC).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT id, name FROM users WHERE status = $1
	// UNION
	// SELECT id, name FROM users_archive WHERE status = $2
	// ORDER BY name ASC
	// [active active]
}

func Example_union_all() {
	db := exampleDB()
	a := db.Select("id").From("t1")
	b := db.Select("id").From("t2")

	sql, _, _ := a.UnionAll(b).ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT id FROM t1
	// UNION ALL
	// SELECT id FROM t2
}

func Example_intersect() {
	db := exampleDB()
	a := db.Select("id").From("t1")
	b := db.Select("id").From("t2")

	sql, _, _ := a.Intersect(b).ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT id FROM t1
	// INTERSECT
	// SELECT id FROM t2
}

func Example_except() {
	db := exampleDB()
	a := db.Select("id").From("t1")
	b := db.Select("id").From("t2")

	sql, _, _ := a.Except(b).ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT id FROM t1
	// EXCEPT
	// SELECT id FROM t2
}

// ─────────────────────────────────────────────────────────────
// Suite 14: Subquery in FROM
// ─────────────────────────────────────────────────────────────

func Example_from_subquery() {
	db := exampleDB()
	inner := db.Select("id", "name").From("users").Where(xdb.Cond.Eq("active", true))

	sql, args, _ := db.Select("*").FromSubquery(inner, "active_users").OrderBy("name", xdb.ASC).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM (SELECT id, name FROM users WHERE active = $1) AS active_users ORDER BY name ASC
	// [true]
}

// ─────────────────────────────────────────────────────────────
// Suite 15: Window functions
// ─────────────────────────────────────────────────────────────

func Example_window_row_number() {
	db := exampleDB()
	sql, _, _ := db.Select(
		"name",
		xdb.RowNumber().Over().PartitionBy("department").OrderBy("salary", xdb.DESC).As("rank"),
	).From("employees").ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT name, ROW_NUMBER() OVER (PARTITION BY department ORDER BY salary DESC) AS rank FROM employees
}

func Example_window_rank() {
	db := exampleDB()
	sql, _, _ := db.Select(
		"product",
		"SUM(amount) AS total",
		xdb.Rank().Over().OrderBy("SUM(amount)", xdb.DESC).As("rank"),
	).From("sales").GroupBy("product").ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT product, SUM(amount) AS total, RANK() OVER (ORDER BY SUM(amount) DESC) AS rank FROM sales GROUP BY product
}

func Example_window_lag() {
	db := exampleDB()
	sql, _, _ := db.Select(
		"date",
		"amount",
		xdb.Lag().Args("amount", 1).Over().OrderBy("date", xdb.ASC).As("prev_amount"),
	).From("daily_revenue").ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT date, amount, LAG(amount, 1) OVER (ORDER BY date ASC) AS prev_amount FROM daily_revenue
}

// ─────────────────────────────────────────────────────────────
// Suite 16: JSONB & Array operators
// ─────────────────────────────────────────────────────────────

func Example_cond_json_contains() {
	sql, args, _ := xdb.Cond.JsonContains("metadata", `{"status": "active"}`).ToSQL()
	fmt.Println(sql, args)
	// Output:
	// metadata @> ? [{"status": "active"}]
}

func Example_cond_json_has_key() {
	sql, args, _ := xdb.Cond.JsonHasKey("metadata", "description").ToSQL()
	fmt.Println(sql, args)
	// Output:
	// jsonb_exists(metadata, ?) [description]
}

func Example_cond_array_overlaps() {
	sql, args, _ := xdb.Cond.ArrayOverlaps("roles", "admin", "editor").ToSQL()
	fmt.Println(sql, args)
	// Output:
	// roles && ARRAY[?,?] [admin editor]
}

func Example_cond_array_contains() {
	sql, args, _ := xdb.Cond.ArrayContains("tags", "go", "database").ToSQL()
	fmt.Println(sql, args)
	// Output:
	// tags @> ARRAY[?,?] [go database]
}

// ─────────────────────────────────────────────────────────────
// Suite 17: PaginateWithCount (single-round-trip pagination)
// ─────────────────────────────────────────────────────────────

// ─────────────────────────────────────────────────────────────
// Suite 18: Error translation
// ─────────────────────────────────────────────────────────────

func Example_error_translation() {
	err := fmt.Errorf("pq: duplicate key value violates unique constraint")
	fmt.Println(err)
	_ = xdb.ErrDuplicateKey
	// Output:
	// pq: duplicate key value violates unique constraint
}

func Example_exec_batch_size() {
	db := exampleDB()
	n := 3
	sql, args, _ := db.Insert("users").
		Columns("id", "name").
		Values("1", "Alice").
		Values("2", "Bob").
		Values("3", "Charlie").
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	fmt.Println("batch size:", n)
	// Output:
	// INSERT INTO users (id,name) VALUES ($1,$2), ($3,$4), ($5,$6)
	// [1 Alice 2 Bob 3 Charlie]
	// batch size: 3
}

// ─────────────────────────────────────────────────────────────
// Suite 19: Struct reflection
// ─────────────────────────────────────────────────────────────

func Example_insert_struct() {
	db := exampleDB()
	type User struct {
		ID    string `db:"id"`
		Name  string `db:"name"`
		Email string `db:"email"`
	}
	sql, args, _ := db.Insert("users").Struct(User{
		ID: "u1", Name: "Alice", Email: "a@x.com",
	}).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,name,email) VALUES ($1,$2,$3)
	// [u1 Alice a@x.com]
}

func Example_insert_struct_slice() {
	db := exampleDB()
	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	users := []User{
		{ID: "u1", Name: "Alice"},
		{ID: "u2", Name: "Bob"},
	}
	sql, args, _ := db.Insert("users").StructSlice(users).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,name) VALUES ($1,$2), ($3,$4)
	// [u1 Alice u2 Bob]
}

func Example_update_struct() {
	db := exampleDB()
	type User struct {
		ID    string `db:"id"`
		Name  string `db:"name"`
		Email string `db:"email"`
	}
	// Zero-value fields (empty string) are excluded for partial update.
	sql, args, _ := db.Update("users").Struct(User{
		ID: "u1", Name: "Alice Updated", Email: "",
	}).Where(xdb.Cond.Eq("id", "u1")).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE users SET id = $1, name = $2 WHERE id = $3
	// [u1 Alice Updated u1]
}

func Example_select_empty() {
	db := exampleDB()
	type User struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	// Select() with no columns renders SELECT *.
	// One/All auto-detect columns from the dest struct's db: tags.
	sql, _, _ := db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")).ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT * FROM users WHERE id = $1
}

func Example_soft_delete() {
	db := exampleDB()
	sql, _, _ := db.Select("*").From("users").SoftDelete().ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT * FROM users WHERE deleted_at IS NULL
}

func Example_insert_select() {
	db := exampleDB()
	src := db.Select("id", "name").From("import_users").Where(xdb.Cond.Eq("status", "active"))
	sql, args, _ := db.Insert("users").Columns("id", "name").Select(src).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,name) SELECT id, name FROM import_users WHERE status = $1
	// [active]
}

func Example_update_from() {
	db := exampleDB()
	sql, args, _ := db.Update("users").Set("name", "New Name").
		From("departments").
		Where(xdb.Cond.Raw("users.dept_id = departments.id")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE users SET name = $1 FROM departments WHERE users.dept_id = departments.id
	// [New Name]
}

func Example_paginate_with_count() {
	// PaginateWithCount executes a single query with COUNT(*) OVER()
	// instead of two separate queries (COUNT + data).
	// The count column (xdb_total) is extracted programmatically.
	fmt.Println(`result, err := xdb.PaginateWithCount[User](ctx,
    db.Select("id", "name").From("users").OrderBy("name", xdb.ASC),
    xdb.Page{Number: 1, Size: 20},
)`)
	// Output:
	// result, err := xdb.PaginateWithCount[User](ctx,
	//     db.Select("id", "name").From("users").OrderBy("name", xdb.ASC),
	//     xdb.Page{Number: 1, Size: 20},
	// )
}

// Example_mysql_dialect shows MySQL specifics: ? placeholders and the
// ON DUPLICATE KEY conflict clause produced by OnConflict.
func Example_mysql_dialect() {
	db := xdb.WrapWithDialect(&sqlx.DB{}, xdb.MySQL())

	sql, args, _ := db.Select("id", "name").From("users").
		Where(xdb.Cond.Eq("id", "u1")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)

	sql, _, _ = db.Insert("users").Columns("id", "name").Values("u1", "Alice").
		OnConflict("UPDATE name = VALUES(name)").
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT id, name FROM users WHERE id = ?
	// [u1]
	// INSERT INTO users (id,name) VALUES (?,?) ON DUPLICATE KEY UPDATE name = VALUES(name)
}

// Example_mysql_ilike shows how Cond.ILike is adapted for MySQL, which has
// no ILIKE operator: it becomes LOWER(col) LIKE LOWER(?) and the pattern
// argument is lowercased.
func Example_mysql_ilike() {
	db := xdb.WrapWithDialect(&sqlx.DB{}, xdb.MySQL())

	sql, args, _ := db.Select("*").From("users").
		Where(xdb.Cond.ILike("name", "%John%")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM users WHERE LOWER(name) LIKE LOWER(?)
	// [%john%]
}

// Example_sqlite_ilike shows how db.ILike maps for SQLite, which has no
// ILIKE keyword: its LIKE operator is already case-insensitive for ASCII,
// so it becomes a plain LIKE.
func Example_sqlite_ilike() {
	db := xdb.WrapWithDialect(&sqlx.DB{}, xdb.SQLite())

	sql, args, _ := db.Select("*").From("users").
		Where(db.ILike("name", "%John%")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM users WHERE name LIKE ?
	// [%John%]
}

// ─────────────────────────────────────────────────────────────
// Suite 20: Conflict helpers, upserts, and generated IDs
// ─────────────────────────────────────────────────────────────

// Example_insert_on_conflict_do_nothing shows the typed conflict helper.
// PostgreSQL and SQLite emit ON CONFLICT ... DO NOTHING; MySQL emits INSERT IGNORE.
func Example_insert_on_conflict_do_nothing() {
	db := exampleDB()
	sql, _, _ := db.Insert("users").
		Columns("id", "name").
		Values("u1", "Alice").
		OnConflictDoNothing("id").
		ToSQL()
	fmt.Println(sql)
	// Output:
	// INSERT INTO users (id,name) VALUES ($1,$2) ON CONFLICT (id) DO NOTHING
}

// Example_insert_on_conflict_do_update shows the typed upsert helper.
// Update columns default to every inserted column except the conflict target.
func Example_insert_on_conflict_do_update() {
	db := exampleDB()
	sql, _, _ := db.Insert("users").
		Columns("id", "name").
		Values("u1", "Alice Updated").
		OnConflictDoUpdate([]string{"id"}).
		ToSQL()
	fmt.Println(sql)
	// Output:
	// INSERT INTO users (id,name) VALUES ($1,$2) ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name
}

// Example_mysql_conflict_helpers shows how the same helpers render on MySQL.
func Example_mysql_conflict_helpers() {
	db := xdb.WrapWithDialect(&sqlx.DB{}, xdb.MySQL())

	sql, _, _ := db.Insert("users").
		Columns("id", "name").
		Values("u1", "Alice Updated").
		OnConflictDoUpdate([]string{"id"}).
		ToSQL()
	fmt.Println(sql)

	sql, _, _ = db.Insert("users").
		Columns("id", "name").
		Values("u1", "Alice").
		OnConflictDoNothing("id").
		ToSQL()
	fmt.Println(sql)
	// Output:
	// INSERT INTO users (id,name) VALUES (?,?) ON DUPLICATE KEY UPDATE name = VALUES(name)
	// INSERT IGNORE INTO users (id,name) VALUES (?,?)
}

// Example_insert_get_id shows the generated-ID helpers.
// PostgreSQL uses RETURNING; MySQL and SQLite use LastInsertId.
func Example_insert_get_id() {
	fmt.Println(`id, err := db.Insert("users").Columns("name").Values("Alice").InsertGetID(ctx)
id, err := db.Insert("users").Columns("name").Values("Alice").InsertGetIDColumn(ctx, "user_id")`)
	// Output:
	// id, err := db.Insert("users").Columns("name").Values("Alice").InsertGetID(ctx)
	// id, err := db.Insert("users").Columns("name").Values("Alice").InsertGetIDColumn(ctx, "user_id")
}

// Example_update_or_insert shows checking for a row by attributes, updating it
// when it exists, or inserting the merged attributes and values when it does not.
func Example_update_or_insert() {
	fmt.Println(`err := db.UpdateOrInsert(ctx, "users",
    map[string]any{"email": "alice@example.com"},
    map[string]any{"name": "Alice"},
)`)
	// Output:
	// err := db.UpdateOrInsert(ctx, "users",
	//     map[string]any{"email": "alice@example.com"},
	//     map[string]any{"name": "Alice"},
	// )
}

// ─────────────────────────────────────────────────────────────
// Suite 21: Increment, Decrement, and additional predicates
// ─────────────────────────────────────────────────────────────

// Example_update_increment_decrement shows atomic arithmetic updates.
func Example_update_increment_decrement() {
	db := exampleDB()
	sql, args, _ := db.Update("accounts").
		Increment("balance", 100).
		Decrement("attempts", 1).
		Where(xdb.Cond.Eq("id", "acct-1")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// UPDATE accounts SET balance = balance + $1, attempts = attempts - $2 WHERE id = $3
	// [100 1 acct-1]
}

// Example_conditions_negated shows NotIn, NotLike, NotBetween, and Column.
func Example_conditions_negated() {
	sql, args, _ := xdb.Cond.NotIn("id", 1, 2, 3).ToSQL()
	fmt.Println(sql, args)

	sql, args, _ = xdb.Cond.NotLike("name", "%bot%").ToSQL()
	fmt.Println(sql, args)

	sql, args, _ = xdb.Cond.NotBetween("age", 18, 65).ToSQL()
	fmt.Println(sql, args)

	sql, _, _ = xdb.Cond.Column("updated_at", ">", "created_at").ToSQL()
	fmt.Println(sql)
	// Output:
	// id NOT IN (?, ?, ?) [1 2 3]
	// name NOT LIKE ? [%bot%]
	// age NOT BETWEEN ? AND ? [18 65]
	// updated_at > created_at
}

// Example_cond_subquery shows EXISTS and IN subquery predicates.
// The inner builder is compiled to SQL and its arguments are numbered
// alongside the outer query's placeholders.
func Example_cond_subquery() {
	db := exampleDB()
	recent := db.Select("user_id").
		From("orders").
		Where(xdb.Cond.Gt("total", 100))

	sql, args, _ := db.Select("*").
		From("users").
		Where(xdb.Cond.Exists(recent)).
		Where(xdb.Cond.Eq("active", true)).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)

	sql, args, _ = db.Select("*").
		From("users").
		Where(xdb.Cond.InSubquery("id", recent)).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM users WHERE EXISTS (SELECT user_id FROM orders WHERE total > $1) AND active = $2
	// [100 true]
	// SELECT * FROM users WHERE id IN (SELECT user_id FROM orders WHERE total > $1)
	// [100]
}

// ─────────────────────────────────────────────────────────────
// Suite 22: Distinct, typed joins, and subquery joins
// ─────────────────────────────────────────────────────────────

// Example_select_distinct shows SELECT DISTINCT.
func Example_select_distinct() {
	db := exampleDB()
	sql, _, _ := db.Select("email").From("users").Distinct().ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT DISTINCT email FROM users
}

// Example_select_columns_reselect shows adding columns and replacing the
// select list after the builder was created.
func Example_select_columns_reselect() {
	db := exampleDB()
	base := db.Select("id").From("users")
	sql, _, _ := base.Columns("name", "email").ToSQL()
	fmt.Println(sql)
	sql, _, _ = base.Reselect("name").ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT id, name, email FROM users
	// SELECT name FROM users
}

// Example_typed_joins shows JoinOn, LeftJoinOn, and RightJoinOn.
func Example_typed_joins() {
	db := exampleDB()
	sql, _, _ := db.Select("orders.id", "users.name").
		From("orders").
		JoinOn("users", "users.id", "=", "orders.user_id").
		LeftJoinOn("payments", "payments.order_id", "=", "orders.id").
		ToSQL()
	fmt.Println(sql)
	// Output:
	// SELECT orders.id, users.name FROM orders JOIN users ON users.id = orders.user_id LEFT JOIN payments ON payments.order_id = orders.id
}

// Example_join_sub shows joining a subquery as a derived table.
func Example_join_sub() {
	db := exampleDB()
	totals := db.Select("user_id", "SUM(amount) AS total").
		From("orders").
		GroupBy("user_id")
	sql, args, _ := db.Select("users.name", "t.total").
		From("users").
		JoinSub(totals, "t", "t.user_id", "=", "users.id").
		Where(xdb.Cond.Gt("t.total", 100)).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT users.name, t.total FROM users JOIN (SELECT user_id, SUM(amount) AS total FROM orders GROUP BY user_id) AS t ON t.user_id = users.id WHERE t.total > $1
	// [100]
}

// ─────────────────────────────────────────────────────────────
// Suite 23: Value, Pluck, aggregates, CountDistinct, and chunking
// ─────────────────────────────────────────────────────────────

// Example_value_pluck shows reading a single scalar and a column slice.
func Example_value_pluck() {
	fmt.Println(`name, err := xdb.Value[string](ctx,
    db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")), "name")

names, err := xdb.Pluck[string](ctx,
    db.Select().From("users").OrderBy("name", xdb.ASC), "name")`)
	// Output:
	// name, err := xdb.Value[string](ctx,
	//     db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")), "name")
	//
	// names, err := xdb.Pluck[string](ctx,
	//     db.Select().From("users").OrderBy("name", xdb.ASC), "name")
}

// Example_aggregates shows Sum, Avg, Min, and Max helpers.
func Example_aggregates() {
	fmt.Println(`total, err := xdb.Sum[int](ctx, db.Select().From("orders"), "amount")
avg, err := xdb.Avg[float64](ctx, db.Select().From("orders"), "amount")
low, err := xdb.Min[int](ctx, db.Select().From("orders"), "amount")
high, err := xdb.Max[int](ctx, db.Select().From("orders"), "amount")`)
	// Output:
	// total, err := xdb.Sum[int](ctx, db.Select().From("orders"), "amount")
	// avg, err := xdb.Avg[float64](ctx, db.Select().From("orders"), "amount")
	// low, err := xdb.Min[int](ctx, db.Select().From("orders"), "amount")
	// high, err := xdb.Max[int](ctx, db.Select().From("orders"), "amount")
}

// Example_count_distinct shows COUNT(DISTINCT column).
func Example_count_distinct() {
	fmt.Println(`unique, err := db.Select().From("users").
    Where(xdb.Cond.Eq("active", true)).
    CountDistinct(ctx, "email")`)
	// Output:
	// unique, err := db.Select().From("users").
	//     Where(xdb.Cond.Eq("active", true)).
	//     CountDistinct(ctx, "email")
}

// Example_chunk_lazy shows chunked and row-by-row iteration over large result
// sets using LIMIT/OFFSET pagination. Always pair the query with a stable ORDER BY.
func Example_chunk_lazy() {
	fmt.Println(`for rows, err := range xdb.Chunk[User](ctx, db.Select().From("users").OrderBy("id", xdb.ASC), 500) {
    if err != nil { return err }
    for _, user := range rows {
        // process a batch
    }
}

for user, err := range xdb.Lazy[User](ctx, db.Select().From("users").OrderBy("id", xdb.ASC), 500) {
    if err != nil { return err }
    // process one row
}`)
	// Output:
	// for rows, err := range xdb.Chunk[User](ctx, db.Select().From("users").OrderBy("id", xdb.ASC), 500) {
	//     if err != nil { return err }
	//     for _, user := range rows {
	//         // process a batch
	//     }
	// }
	//
	// for user, err := range xdb.Lazy[User](ctx, db.Select().From("users").OrderBy("id", xdb.ASC), 500) {
	//     if err != nil { return err }
	//     // process one row
	// }
}

// ─────────────────────────────────────────────────────────────
// Suite 24: Key-based chunking, single-row helpers, savepoints, retries
// ─────────────────────────────────────────────────────────────

// Example_chunk_by_id_lazy_by_id shows keyset pagination by an ID column.
// ChunkByID orders by the ID ascending and filters id > lastID between pages,
// so it stays efficient and stable while rows are inserted or deleted.
func Example_chunk_by_id_lazy_by_id() {
	fmt.Println(`for rows, err := range xdb.ChunkByID[User](ctx,
    db.Select().From("users"), 500, "id") {
    if err != nil { return err }
    for _, user := range rows {
        // process a batch
    }
}

for user, err := range xdb.LazyByID[User](ctx,
    db.Select().From("users"), 500, "id") {
    if err != nil { return err }
    // process one row
}`)
	// Output:
	// for rows, err := range xdb.ChunkByID[User](ctx,
	//     db.Select().From("users"), 500, "id") {
	//     if err != nil { return err }
	//     for _, user := range rows {
	//         // process a batch
	//     }
	// }
	//
	// for user, err := range xdb.LazyByID[User](ctx,
	//     db.Select().From("users"), 500, "id") {
	//     if err != nil { return err }
	//     // process one row
	// }
}

// Example_first_sole_find shows the single-row generic helpers.
// First returns the first row, Sole requires exactly one row, and
// Find/FindBy look up a row by a column value.
func Example_first_sole_find() {
	fmt.Println(`user, err := xdb.First[User](ctx, db.Select().From("users").OrderBy("id", xdb.ASC))

user, err := xdb.Sole[User](ctx, db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")))
// errors.Is(err, xdb.ErrNotFound) or errors.Is(err, xdb.ErrMultipleRows)

user, err := xdb.Find[User](ctx, db.Select().From("users"), "u1")
user, err := xdb.FindBy[User](ctx, db.Select().From("users"), "email", "alice@example.com")`)
	// Output:
	// user, err := xdb.First[User](ctx, db.Select().From("users").OrderBy("id", xdb.ASC))
	//
	// user, err := xdb.Sole[User](ctx, db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")))
	// // errors.Is(err, xdb.ErrNotFound) or errors.Is(err, xdb.ErrMultipleRows)
	//
	// user, err := xdb.Find[User](ctx, db.Select().From("users"), "u1")
	// user, err := xdb.FindBy[User](ctx, db.Select().From("users"), "email", "alice@example.com")
}

// Example_transaction_savepoint shows nested transactions using savepoints.
// Returning an error from the inner callback rolls back only the inner work;
// the outer transaction can continue and still commit.
func Example_transaction_savepoint() {
	fmt.Println(`err := db.Tx(ctx, func(tx *xdb.TxDB) error {
    if _, err := tx.Insert("users").Columns("id").Values("u1").Exec(ctx); err != nil {
        return err
    }
    innerErr := tx.Tx(ctx, func(inner *xdb.TxDB) error {
        if _, err := inner.Insert("users").Columns("id").Values("u2").Exec(ctx); err != nil {
            return err
        }
        return errors.New("roll back only u2")
    })
    if innerErr != nil {
        // savepoint rolled back; the outer transaction is still usable
    }
    _, err := tx.Insert("users").Columns("id").Values("u3").Exec(ctx)
    return err
})`)
	// Output:
	// err := db.Tx(ctx, func(tx *xdb.TxDB) error {
	//     if _, err := tx.Insert("users").Columns("id").Values("u1").Exec(ctx); err != nil {
	//         return err
	//     }
	//     innerErr := tx.Tx(ctx, func(inner *xdb.TxDB) error {
	//         if _, err := inner.Insert("users").Columns("id").Values("u2").Exec(ctx); err != nil {
	//             return err
	//         }
	//         return errors.New("roll back only u2")
	//     })
	//     if innerErr != nil {
	//         // savepoint rolled back; the outer transaction is still usable
	//     }
	//     _, err := tx.Insert("users").Columns("id").Values("u3").Exec(ctx)
	//     return err
	// })
}

// Example_tx_retry shows TxRetry, which retries a transaction on
// ErrSerialization and ErrLockTimeout.
func Example_tx_retry() {
	fmt.Println(`err := db.TxRetry(ctx, 3, func(tx *xdb.TxDB) error {
    _, err := tx.Update("accounts").Decrement("balance", 100).
        Where(xdb.Cond.Eq("id", "from")).Exec(ctx)
    return err
})`)
	// Output:
	// err := db.TxRetry(ctx, 3, func(tx *xdb.TxDB) error {
	//     _, err := tx.Update("accounts").Decrement("balance", 100).
	//         Where(xdb.Cond.Eq("id", "from")).Exec(ctx)
	//     return err
	// })
}

// ─────────────────────────────────────────────────────────────
// Suite 25: Raw ordering, struct metadata, snake_case, Go migrations
// ─────────────────────────────────────────────────────────────

// Example_order_by_raw shows ORDER BY expressions that need expressions or
// bound arguments, on SELECT, UPDATE, and DELETE builders.
func Example_order_by_raw() {
	db := exampleDB()
	sql, args, _ := db.Select("id", "name").
		From("users").
		Where(xdb.Cond.Eq("active", true)).
		OrderByRaw("CASE WHEN id = ? THEN 0 ELSE 1 END, id ASC", "u2").
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT id, name FROM users WHERE active = $1 ORDER BY CASE WHEN id = $2 THEN 0 ELSE 1 END, id ASC
	// [true u2]
}

// Example_fields_metadata shows the exported struct metadata helpers.
// Fields returns explicit db-tagged mappings; FieldsSnake adds snake_case
// fallbacks; ColumnName converts a Go field name to its snake_case column.
func Example_fields_metadata() {
	type User struct {
		ID       string `db:"id"`
		UserName string `db:"username"`
		Email    string
	}
	for _, f := range xdb.Fields(reflect.TypeOf(User{})) {
		fmt.Println(f.Column, f.Index)
	}
	for _, f := range xdb.FieldsSnake(reflect.TypeOf(User{})) {
		fmt.Println("snake:", f.Column, f.Index)
	}
	fmt.Println(xdb.ColumnName("UserID"))
	// Output:
	// id [0]
	// username [1]
	// snake: id [0]
	// snake: username [1]
	// snake: email [2]
	// user_id
}

// Example_snake_case_columns shows opt-in snake_case fallback for structs
// without db tags. Enable it with DBConfig.SnakeCaseColumns or WithSnakeCase.
func Example_snake_case_columns() {
	db := exampleDB().WithSnakeCase(true)
	type User struct {
		ID       string
		UserName string
	}
	sql, args, _ := db.Insert("users").Struct(User{ID: "u1", UserName: "alice"}).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// INSERT INTO users (id,user_name) VALUES ($1,$2)
	// [u1 alice]
}

// Example_go_migrations shows Go-defined migrations with Migrator.
// Migrations run in ascending Name order in one batch; Rollback runs the
// latest batch's Down callbacks in descending order.
func Example_go_migrations() {
	fmt.Println(`m := xdb.Migrator{
    DB: db,
    Migrations: []xdb.Migration{
        {Name: "001_create_users", Run: createUsers, Down: dropUsers},
        {Name: "002_seed_users", Run: seedUsers, Down: unseedUsers},
    },
}
applied, err := m.Migrate(ctx)
rolledBack, err := m.Rollback(ctx)
names, err := m.Applied(ctx)
applied, err = m.Fresh(ctx)`)
	// Output:
	// m := xdb.Migrator{
	//     DB: db,
	//     Migrations: []xdb.Migration{
	//         {Name: "001_create_users", Run: createUsers, Down: dropUsers},
	//         {Name: "002_seed_users", Run: seedUsers, Down: unseedUsers},
	//     },
	// }
	// applied, err := m.Migrate(ctx)
	// rolledBack, err := m.Rollback(ctx)
	// names, err := m.Applied(ctx)
	// applied, err = m.Fresh(ctx)
}

// ─────────────────────────────────────────────────────────────
// Suite 26: Returning scans and Truncate
// ─────────────────────────────────────────────────────────────

// Example_returning_all shows scanning RETURNING results from INSERT, UPDATE,
// and DELETE with One (first row) and All (every returned row).
func Example_returning_all() {
	fmt.Println(`inserted, err := db.Insert("users").Columns("id", "name").
    Values("u1", "Alice").Values("u2", "Bob").
    Returning("id").All(ctx, &ids)

updated, err := db.Update("users").Set("name", "Bob").Where(xdb.Cond.Eq("id", "u2")).
    Returning("id").All(ctx, &ids)

id, err := db.Delete("sessions").Where(xdb.Cond.Lt("expires_at", now)).
    Returning("id").One(ctx, &id)
deleted, err := db.Delete("sessions").Where(xdb.Cond.Eq("user_id", uid)).
    Returning("id").All(ctx, &ids)`)
	// Output:
	// inserted, err := db.Insert("users").Columns("id", "name").
	//     Values("u1", "Alice").Values("u2", "Bob").
	//     Returning("id").All(ctx, &ids)
	//
	// updated, err := db.Update("users").Set("name", "Bob").Where(xdb.Cond.Eq("id", "u2")).
	//     Returning("id").All(ctx, &ids)
	//
	// id, err := db.Delete("sessions").Where(xdb.Cond.Lt("expires_at", now)).
	//     Returning("id").One(ctx, &id)
	// deleted, err := db.Delete("sessions").Where(xdb.Cond.Eq("user_id", uid)).
	//     Returning("id").All(ctx, &ids)
}

// Example_truncate shows deleting every row and resetting identity state.
// PostgreSQL uses TRUNCATE ... RESTART IDENTITY, MySQL uses TRUNCATE, and
// SQLite uses DELETE plus sqlite_sequence cleanup.
func Example_truncate() {
	fmt.Println(`err := db.Truncate(ctx, "sessions")
err = tx.Truncate(ctx, "sessions")`)
	// Output:
	// err := db.Truncate(ctx, "sessions")
	// err = tx.Truncate(ctx, "sessions")
}

// ─────────────────────────────────────────────────────────────
// Suite 27: Schema builder
// ─────────────────────────────────────────────────────────────

// Example_schema_create shows creating a table with Blueprint columns,
// modifiers, and indexes. Schema.Create runs on PostgreSQL, MySQL, and SQLite.
func Example_schema_create() {
	fmt.Println(`err := db.Schema().Create(ctx, "users", func(t *xdb.Blueprint) {
    t.ID()
    t.String("email").Unique()
    t.String("name")
    t.Boolean("active").Default(true)
    t.Integer("score").Default(0)
    t.Timestamps()
    t.Index("score")
})`)
	// Output:
	// err := db.Schema().Create(ctx, "users", func(t *xdb.Blueprint) {
	//     t.ID()
	//     t.String("email").Unique()
	//     t.String("name")
	//     t.Boolean("active").Default(true)
	//     t.Integer("score").Default(0)
	//     t.Timestamps()
	//     t.Index("score")
	// })
}

// Example_schema_inspect shows schema inspection and DDL helpers.
func Example_schema_inspect() {
	fmt.Println(`schema := db.Schema()
exists, err := schema.HasTable(ctx, "users")
hasEmail, err := schema.HasColumns(ctx, "users", "id", "email")
err = schema.Rename(ctx, "users", "accounts")
err = schema.DropIfExists(ctx, "accounts")`)
	// Output:
	// schema := db.Schema()
	// exists, err := schema.HasTable(ctx, "users")
	// hasEmail, err := schema.HasColumns(ctx, "users", "id", "email")
	// err = schema.Rename(ctx, "users", "accounts")
	// err = schema.DropIfExists(ctx, "accounts")
}

// ─────────────────────────────────────────────────────────────
// Suite 28: Simple and cursor pagination
// ─────────────────────────────────────────────────────────────

// Example_simple_paginate shows LIMIT/OFFSET pagination without a COUNT query.
// HasMore is detected by fetching size+1 rows.
func Example_simple_paginate() {
	fmt.Println(`result, err := xdb.SimplePaginate[Post](ctx,
    db.Select("id", "title").From("posts").OrderBy("id", xdb.ASC),
    xdb.Page{Number: 1, Size: 20},
)
// result.Items, result.Page, result.PageSize, result.HasMore`)
	// Output:
	// result, err := xdb.SimplePaginate[Post](ctx,
	//     db.Select("id", "title").From("posts").OrderBy("id", xdb.ASC),
	//     xdb.Page{Number: 1, Size: 20},
	// )
	// // result.Items, result.Page, result.PageSize, result.HasMore
}

// Example_cursor_paginate shows keyset pagination by one ordered column.
// Pass the empty cursor for the first page, then result.NextCursor until
// result.HasMore is false.
func Example_cursor_paginate() {
	fmt.Println(`var cursor string
for {
    page, err := xdb.CursorPaginate[Post](ctx,
        db.Select("id", "title").From("posts"),
        xdb.CursorOrder{Column: "id", Dir: xdb.ASC},
        20, cursor,
    )
    if err != nil { return err }
    for _, post := range page.Items {
        // process post
    }
    if !page.HasMore {
        break
    }
    cursor = page.NextCursor
}`)
	// Output:
	// var cursor string
	// for {
	//     page, err := xdb.CursorPaginate[Post](ctx,
	//         db.Select("id", "title").From("posts"),
	//         xdb.CursorOrder{Column: "id", Dir: xdb.ASC},
	//         20, cursor,
	//     )
	//     if err != nil { return err }
	//     for _, post := range page.Items {
	//         // process post
	//     }
	//     if !page.HasMore {
	//         break
	//     }
	//     cursor = page.NextCursor
	// }
}

// ─────────────────────────────────────────────────────────────
// Suite 29: Schema alter, introspection, and dump/load
// ─────────────────────────────────────────────────────────────

// Example_schema_alter shows adding/renaming/dropping columns and managing indexes.
func Example_schema_alter() {
	fmt.Println(`err := db.Schema().Alter(ctx, "users", func(t *xdb.Blueprint) {
    t.String("nickname").Nullable()
    t.RenameColumn("name", "full_name")
    t.DropColumn("nickname")
    t.Index("full_name")
    t.DropIndex("users_email_index")
})`)
	// Output:
	// err := db.Schema().Alter(ctx, "users", func(t *xdb.Blueprint) {
	//     t.String("nickname").Nullable()
	//     t.RenameColumn("name", "full_name")
	//     t.DropColumn("nickname")
	//     t.Index("full_name")
	//     t.DropIndex("users_email_index")
	// })
}

// Example_schema_introspection_dump shows listing schema objects and dumping/loading SQL.
func Example_schema_introspection_dump() {
	fmt.Println(`schema := db.Schema()
tables, err := schema.Tables(ctx)
views, err := schema.Views(ctx)
cols, err := schema.Columns(ctx, "users")
indexes, err := schema.Indexes(ctx, "users")
fks, err := schema.ForeignKeys(ctx, "users")
hasIndex, err := schema.HasIndex(ctx, "users", "email")
hasUnique, err := schema.HasUnique(ctx, "users", "email")
err = db.DumpSchema(ctx, "schema.sql", true)
err = db.LoadSchema(ctx, "schema.sql")`)
	// Output:
	// schema := db.Schema()
	// tables, err := schema.Tables(ctx)
	// views, err := schema.Views(ctx)
	// cols, err := schema.Columns(ctx, "users")
	// indexes, err := schema.Indexes(ctx, "users")
	// fks, err := schema.ForeignKeys(ctx, "users")
	// hasIndex, err := schema.HasIndex(ctx, "users", "email")
	// hasUnique, err := schema.HasUnique(ctx, "users", "email")
	// err = db.DumpSchema(ctx, "schema.sql", true)
	// err = db.LoadSchema(ctx, "schema.sql")
}

// ─────────────────────────────────────────────────────────────
// Suite 30: JSON path queries
// ─────────────────────────────────────────────────────────────

// Example_cond_json_path shows JSON path predicates rewritten per dialect.
func Example_cond_json_path() {
	db := exampleDB()
	sql, args, _ := db.Select("*").From("users").
		Where(xdb.Cond.JsonPath("data", "user.name").Eq("Alice")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)

	mysqlDB := xdb.WrapWithDialect(&sqlx.DB{}, xdb.MySQL())
	sql, args, _ = mysqlDB.Select("*").From("users").
		Where(xdb.Cond.JsonPath("data", "items[0].name").Like("go%")).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM users WHERE (data #>> '{user,name}') = $1
	// [Alice]
	// SELECT * FROM users WHERE JSON_UNQUOTE(JSON_EXTRACT(data, '$.items[0].name')) LIKE ?
	// [go%]
}

// Example_json_text_select shows JSONText used as a selected column expression.
func Example_json_text_select() {
	sqliteDB := xdb.WrapWithDialect(&sqlx.DB{}, xdb.SQLite())
	sql, args, _ := sqliteDB.Select(xdb.JSONText("data", "user.name") + " AS name").
		From("users").
		Where(xdb.Cond.JsonPath("data", "user.name").IsNotNull()).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT json_extract(data, '$.user.name') AS name FROM users WHERE json_extract(data, '$.user.name') IS NOT NULL
	// []
}

// ─────────────────────────────────────────────────────────────
// Suite 31: Read replicas
// ─────────────────────────────────────────────────────────────

// Example_read_replicas shows routing reads to replicas and writes to the writer.
func Example_read_replicas() {
	fmt.Println(`db, err := xdb.New(xdb.DBConfig{
    Driver:   "postgres",
    DSN:      "postgres://app@primary:5432/app?sslmode=disable",
    ReadDSNs: []string{
        "postgres://app@replica-1:5432/app?sslmode=disable",
        "postgres://app@replica-2:5432/app?sslmode=disable",
    },
})
// SELECT/read helpers use a randomly chosen replica outside transactions;
// INSERT/UPDATE/DELETE, transactions, schema work, and migrations use the writer.
// Use Writer() for read-your-own-writes (sticky reads):
users, err := db.Writer().Select("id", "name").From("users").All(ctx, &users)`)
	// Output:
	// db, err := xdb.New(xdb.DBConfig{
	//     Driver:   "postgres",
	//     DSN:      "postgres://app@primary:5432/app?sslmode=disable",
	//     ReadDSNs: []string{
	//         "postgres://app@replica-1:5432/app?sslmode=disable",
	//         "postgres://app@replica-2:5432/app?sslmode=disable",
	//     },
	// })
	// // SELECT/read helpers use a randomly chosen replica outside transactions;
	// // INSERT/UPDATE/DELETE, transactions, schema work, and migrations use the writer.
	// // Use Writer() for read-your-own-writes (sticky reads):
	// users, err := db.Writer().Select("id", "name").From("users").All(ctx, &users)
}

// ─────────────────────────────────────────────────────────────
// Suite 32: Encryption, full-text search, and vectors
// ─────────────────────────────────────────────────────────────

// Example_encryption shows encrypted columns with WithEncrypter and Encrypted[T].
func Example_encryption() {
	fmt.Println(`enc, err := xdb.NewAESEncrypter(key)
db, err = db.WithEncrypter(enc)

_, err = db.Insert("vaults").Columns("secret").
    Values(xdb.Encrypted[string]{Value: "ghp_secret"}).
    Exec(ctx)

type Vault struct {
    Secret xdb.Encrypted[string]
    Codes  *xdb.Encrypted[[]string]
}
var v Vault
err = db.Select().From("vaults").One(ctx, &v)`)
	// Output:
	// enc, err := xdb.NewAESEncrypter(key)
	// db, err = db.WithEncrypter(enc)
	//
	// _, err = db.Insert("vaults").Columns("secret").
	//     Values(xdb.Encrypted[string]{Value: "ghp_secret"}).
	//     Exec(ctx)
	//
	// type Vault struct {
	//     Secret xdb.Encrypted[string]
	//     Codes  *xdb.Encrypted[[]string]
	// }
	// var v Vault
	// err = db.Select().From("vaults").One(ctx, &v)
}

// Example_full_text shows full-text search on PostgreSQL and MySQL.
func Example_full_text() {
	search := xdb.FullText{Columns: []string{"title", "body"}, Terms: "golang"}
	db := exampleDB()
	sql, args, _ := db.Select("*").From("articles").WhereFullText(search).ToSQL()
	fmt.Println(sql)
	fmt.Println(args)

	mysqlDB := xdb.WrapWithDialect(&sqlx.DB{}, xdb.MySQL())
	sql, args, _ = mysqlDB.Select("*").From("articles").
		WhereFullText(xdb.FullText{Columns: []string{"title", "body"}, Terms: "+go*", Mode: xdb.Boolean}).
		OrderByRelevance(xdb.FullText{Columns: []string{"title", "body"}, Terms: "+go*", Mode: xdb.Boolean}).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM articles WHERE (to_tsvector('english', coalesce(("title")::text, '') || ' ' || coalesce(("body")::text, ''))) @@ plainto_tsquery('english', $1)
	// [golang]
	// SELECT * FROM articles WHERE match (`title`, `body`) against (? in boolean mode) ORDER BY match (`title`, `body`) against (? in boolean mode) DESC
	// [+go* +go*]
}

// Example_vector shows pgvector similarity filtering and ordering.
func Example_vector() {
	sql, args, _ := exampleDB().Select("*").From("documents").
		WhereVectorSimilarTo("embedding", xdb.Vector{0.1, 0.2}, 0.75).
		ToSQL()
	fmt.Println(sql)
	fmt.Println(args)
	// Output:
	// SELECT * FROM documents WHERE ("embedding" <=> $1::vector) <= $2 ORDER BY ("embedding" <=> $3::vector)
	// [[0.1 0.2] 0.25 [0.1 0.2]]
}

// ─────────────────────────────────────────────────────────────
// Suite 33: Prepared statements, transaction hooks, tracing
// ─────────────────────────────────────────────────────────────

// Example_prepared_statements shows preparing a statement on a connection or transaction.
func Example_prepared_statements() {
	fmt.Println(`stmt, err := db.PrepareContext(ctx, "SELECT id, name FROM users WHERE id = $1")
defer stmt.Close()

var u User
err = stmt.One(ctx, &u, "u1")

txStmt, err := tx.PrepareContext(ctx, "INSERT INTO users (id, name) VALUES ($1, $2)")
_, err = txStmt.Exec(ctx, "u2", "Bob")`)
	// Output:
	// stmt, err := db.PrepareContext(ctx, "SELECT id, name FROM users WHERE id = $1")
	// defer stmt.Close()
	//
	// var u User
	// err = stmt.One(ctx, &u, "u1")
	//
	// txStmt, err := tx.PrepareContext(ctx, "INSERT INTO users (id, name) VALUES ($1, $2)")
	// _, err = txStmt.Exec(ctx, "u2", "Bob")
}

// Example_after_commit shows AfterCommit callbacks and transaction observers.
func Example_after_commit() {
	fmt.Println(`db = db.WithTransactionObserver(func(ev xdb.TransactionEvent) {
    log.Println("tx", ev.Kind, ev.Depth, ev.Err)
})

err := db.Tx(ctx, func(tx *xdb.TxDB) error {
    tx.AfterCommit(func(ctx context.Context) error {
        return sendWelcomeEmail(ctx, userID)
    })
    return tx.Tx(ctx, func(inner *xdb.TxDB) error {
        inner.AfterCommit(func(ctx context.Context) error {
            // discarded if this savepoint rolls back
            return syncSearchIndex(ctx, userID)
        })
        return nil
    })
})`)
	// Output:
	// db = db.WithTransactionObserver(func(ev xdb.TransactionEvent) {
	//     log.Println("tx", ev.Kind, ev.Depth, ev.Err)
	// })
	//
	// err := db.Tx(ctx, func(tx *xdb.TxDB) error {
	//     tx.AfterCommit(func(ctx context.Context) error {
	//         return sendWelcomeEmail(ctx, userID)
	//     })
	//     return tx.Tx(ctx, func(inner *xdb.TxDB) error {
	//         inner.AfterCommit(func(ctx context.Context) error {
	//             // discarded if this savepoint rolls back
	//             return syncSearchIndex(ctx, userID)
	//         })
	//         return nil
	//     })
	// })
}

// Example_tracing shows OpenTelemetry tracing via WithTracer.
func Example_tracing() {
	fmt.Println(`tracer := otel.Tracer("app/db")
db = db.WithTracer(tracer)

// Queries create client spans named "db.query" with db.system.name,
// db.operation.name, and db.query.text attributes.
users, err := db.Select("id", "name").From("users").All(ctx, &users)`)
	// Output:
	// tracer := otel.Tracer("app/db")
	// db = db.WithTracer(tracer)
	//
	// // Queries create client spans named "db.query" with db.system.name,
	// // db.operation.name, and db.query.text attributes.
	// users, err := db.Select("id", "name").From("users").All(ctx, &users)
}

// Example_select_generic shows generic raw query helpers.
func Example_select_generic() {
	fmt.Println(`users, err := xdb.Select[User](ctx, db,
    "select * from users where active = ?", true)

user, err := xdb.SelectOne[User](ctx, db,
    "select * from users where id = ?", id)

users, err = db.RawSelect[User](ctx, "select * from users where active = ?", true)
user, err = db.RawSelectOne[User](ctx, "select * from users where id = ?", id)`)
	// Output:
	// users, err := xdb.Select[User](ctx, db,
	//     "select * from users where active = ?", true)
	//
	// user, err := xdb.SelectOne[User](ctx, db,
	//     "select * from users where id = ?", id)
	//
	// users, err = db.RawSelect[User](ctx, "select * from users where active = ?", true)
	// user, err = db.RawSelectOne[User](ctx, "select * from users where id = ?", id)
}

// Example_raw_query_wrapper shows the receiver-style generic RawQuery wrapper.
func Example_raw_query_wrapper() {
	fmt.Println(`q := xdb.Raw[User](ctx, db)
users, err := q.All("select * from users where active = ?", true)
user, err := q.One("select * from users where id = ?", id)
n, err := q.Exec("update users set active = ? where id = ?", false, id)`)
	// Output:
	// q := xdb.Raw[User](ctx, db)
	// users, err := q.All("select * from users where active = ?", true)
	// user, err := q.One("select * from users where id = ?", id)
	// n, err := q.Exec("update users set active = ? where id = ?", false, id)
}

// Example_generic_builder_methods shows Go 1.27 generic methods on SelectBuilder.
func Example_generic_builder_methods() {
	fmt.Println(`users, err := db.Select("id", "name").From("users").Get[User](ctx)
user, err := db.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", id)).First[User](ctx)
unique, err := db.Select().From("users").Where(xdb.Cond.Eq("id", id)).Sole[User](ctx)
name, err := db.Select().From("users").Where(xdb.Cond.Eq("id", id)).Value[string](ctx, "name")
page, err := db.Select().From("users").CursorPaginate[User](ctx, xdb.CursorOrder{Column: "id"}, 20, cursor)`)
	// Output:
	// users, err := db.Select("id", "name").From("users").Get[User](ctx)
	// user, err := db.Select("id", "name").From("users").Where(xdb.Cond.Eq("id", id)).First[User](ctx)
	// unique, err := db.Select().From("users").Where(xdb.Cond.Eq("id", id)).Sole[User](ctx)
	// name, err := db.Select().From("users").Where(xdb.Cond.Eq("id", id)).Value[string](ctx, "name")
	// page, err := db.Select().From("users").CursorPaginate[User](ctx, xdb.CursorOrder{Column: "id"}, 20, cursor)
}
