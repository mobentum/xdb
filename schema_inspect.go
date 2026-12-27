package xdb

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// TableInfo describes a table returned by SchemaBuilder.Tables.
type TableInfo struct {
	Name   string `db:"name"`
	Schema string `db:"schema"`
}

// ViewInfo describes a view returned by SchemaBuilder.Views.
type ViewInfo struct {
	Name       string `db:"name"`
	Schema     string `db:"schema"`
	Definition string `db:"definition"`
}

// ColumnInfo describes a column returned by SchemaBuilder.Columns.
type ColumnInfo struct {
	Name          string  `db:"name"`
	Type          string  `db:"type"`
	Nullable      bool    `db:"nullable"`
	Default       *string `db:"default"`
	AutoIncrement bool    `db:"auto_increment"`
	Comment       string  `db:"comment"`
}

// IndexInfo describes an index returned by SchemaBuilder.Indexes.
type IndexInfo struct {
	Name    string   `db:"name"`
	Columns []string `db:"-"`
	Unique  bool     `db:"unique"`
	Primary bool     `db:"primary"`
}

// ForeignKeyInfo describes a foreign key returned by SchemaBuilder.ForeignKeys.
type ForeignKeyInfo struct {
	Name           string   `db:"name"`
	Columns        []string `db:"-"`
	ForeignSchema  string   `db:"foreign_schema"`
	ForeignTable   string   `db:"foreign_table"`
	ForeignColumns []string `db:"-"`
	OnUpdate       string   `db:"on_update"`
	OnDelete       string   `db:"on_delete"`
}

// TypeInfo describes a user-defined PostgreSQL type returned by SchemaBuilder.Types.
type TypeInfo struct {
	Name   string `db:"name"`
	Schema string `db:"schema"`
	Kind   string `db:"kind"`
}

func (s *SchemaBuilder) selectInto(ctx context.Context, op string, dest any, query string, args ...any) error {
	q := s.ec.placeholder()(query)
	s.ec.log(ctx, op, q, args)
	if err := s.ec.ext.SelectContext(ctx, dest, q, args...); err != nil {
		return s.ec.wrapErr(op, err, q, args)
	}
	return nil
}

// Tables returns metadata for every table in the database, ordered by name.
func (s *SchemaBuilder) Tables(ctx context.Context) ([]TableInfo, error) {
	var query string
	switch s.dialect.DriverName() {
	case "mysql":
		query = "SELECT table_name AS `name`, table_schema AS `schema` FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type IN ('BASE TABLE', 'SYSTEM VERSIONED') ORDER BY table_name"
	case "sqlite3":
		query = `SELECT name, schema FROM pragma_table_list WHERE schema = 'main' AND type IN ('table', 'virtual') AND name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY name`
	default:
		query = `SELECT c.relname AS name, n.nspname AS schema FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE c.relkind IN ('r', 'p') AND n.nspname = ANY(current_schemas(false)) ORDER BY n.nspname, c.relname`
	}
	var out []TableInfo
	if err := s.selectInto(ctx, "schema.Tables", &out, query); err != nil {
		return nil, err
	}
	return out, nil
}

// Views returns metadata for every view in the database, ordered by name.
func (s *SchemaBuilder) Views(ctx context.Context) ([]ViewInfo, error) {
	var query string
	switch s.dialect.DriverName() {
	case "mysql":
		query = "SELECT table_name AS `name`, table_schema AS `schema`, view_definition AS `definition` FROM information_schema.views WHERE table_schema = DATABASE() ORDER BY table_name"
	case "sqlite3":
		query = "SELECT name, 'main' AS schema, sql AS definition FROM sqlite_master WHERE type = 'view' ORDER BY name"
	default:
		query = `SELECT viewname AS name, schemaname AS schema, definition FROM pg_views WHERE schemaname = ANY(current_schemas(false)) ORDER BY schemaname, viewname`
	}
	var out []ViewInfo
	if err := s.selectInto(ctx, "schema.Views", &out, query); err != nil {
		return nil, err
	}
	return out, nil
}

// Types returns metadata for user-defined PostgreSQL types; other dialects return an error.
func (s *SchemaBuilder) Types(ctx context.Context) ([]TypeInfo, error) {
	if s.dialect.DriverName() != "postgres" {
		return nil, fmt.Errorf("schema types: only PostgreSQL has user-defined types")
	}
	query := `SELECT t.typname AS name, n.nspname AS schema,
		CASE t.typtype WHEN 'b' THEN 'base' WHEN 'c' THEN 'composite' WHEN 'd' THEN 'domain' WHEN 'e' THEN 'enum' WHEN 'r' THEN 'range' ELSE 'multirange' END AS kind
		FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace LEFT JOIN pg_class c ON c.oid = t.typrelid
		WHERE (t.typrelid = 0 OR c.relkind = 'c') AND t.typtype <> 'p'
		  AND NOT (t.typinput = 'array_in'::regproc AND t.typoutput = 'array_out'::regproc)
		  AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.objid = t.oid AND d.deptype = 'e')
		  AND n.nspname = ANY(current_schemas(false)) ORDER BY n.nspname, t.typname`
	var out []TypeInfo
	if err := s.selectInto(ctx, "schema.Types", &out, query); err != nil {
		return nil, err
	}
	return out, nil
}

// HasView reports whether view exists.
func (s *SchemaBuilder) HasView(ctx context.Context, view string) (bool, error) {
	if _, err := quoteIdentPath(s.dialect, view); err != nil {
		return false, err
	}
	name := unqualified(view)
	switch s.dialect.DriverName() {
	case "mysql":
		return s.exists(ctx, "schema.HasView",
			"SELECT EXISTS (SELECT 1 FROM information_schema.views WHERE table_schema = DATABASE() AND table_name = ?)", name)
	case "sqlite3":
		return s.exists(ctx, "schema.HasView",
			"SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'view' AND name = ?)", name)
	default:
		return s.exists(ctx, "schema.HasView",
			"SELECT EXISTS (SELECT 1 FROM information_schema.views WHERE table_schema = current_schema() AND table_name = ?)", name)
	}
}

// Columns returns metadata for every column of table in table order.
func (s *SchemaBuilder) Columns(ctx context.Context, table string) ([]ColumnInfo, error) {
	if _, err := quoteIdentPath(s.dialect, table); err != nil {
		return nil, err
	}
	name := unqualified(table)
	var query string
	var args []any
	switch s.dialect.DriverName() {
	case "mysql":
		query = "SELECT column_name AS `name`, column_type AS `type`, (is_nullable = 'YES') AS `nullable`, nullif(column_default, 'NULL') AS `default`, (extra LIKE '%auto_increment%') AS `auto_increment`, column_comment AS `comment` FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? ORDER BY ordinal_position"
		args = []any{name}
	case "sqlite3":
		query = `SELECT name, type, ("notnull" = 0) AS nullable, dflt_value AS "default",
			(pk = 1 AND lower(type) = 'integer' AND (SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ? COLLATE NOCASE) LIKE '%autoincrement%') AS auto_increment,
			'' AS comment FROM pragma_table_xinfo(?) WHERE hidden <> 1 ORDER BY cid`
		args = []any{name, name}
	default:
		query = `SELECT a.attname AS name, format_type(a.atttypid, a.atttypmod) AS type,
			NOT a.attnotnull AS nullable, CASE WHEN a.attgenerated = '' THEN pg_get_expr(d.adbin, d.adrelid) END AS "default",
			(a.attidentity <> '' OR COALESCE(pg_get_expr(d.adbin, d.adrelid) LIKE 'nextval(%', false)) AS auto_increment,
			COALESCE(col_description(a.attrelid, a.attnum), '') AS comment
			FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
			WHERE a.attrelid = to_regclass(?) AND a.attnum > 0 AND NOT a.attisdropped ORDER BY a.attnum`
		args = []any{quoteQualified(s.dialect, table)}
	}
	var out []ColumnInfo
	if err := s.selectInto(ctx, "schema.Columns", &out, query, args...); err != nil {
		return nil, err
	}
	return out, nil
}

func quoteQualified(d Dialect, name string) string {
	q, err := quoteIdentPath(d, name)
	if err != nil {
		return name
	}
	return q
}

type indexRow struct {
	Name    string `db:"name"`
	Columns string `db:"columns"`
	Unique  bool   `db:"unique"`
	Primary bool   `db:"primary"`
}

func splitList(list string) []string {
	if list == "" {
		return nil
	}
	return strings.Split(list, ",")
}

// Indexes returns metadata for every index and primary key of table, ordered by name.
func (s *SchemaBuilder) Indexes(ctx context.Context, table string) ([]IndexInfo, error) {
	if _, err := quoteIdentPath(s.dialect, table); err != nil {
		return nil, err
	}
	name := unqualified(table)
	var query string
	var args []any
	switch s.dialect.DriverName() {
	case "mysql":
		query = "SELECT index_name AS `name`, group_concat(column_name ORDER BY seq_in_index SEPARATOR ',') AS `columns`, (min(non_unique) = 0) AS `unique`, (index_name = 'PRIMARY') AS `primary` FROM information_schema.statistics WHERE table_schema = DATABASE() AND table_name = ? GROUP BY index_name ORDER BY index_name"
		args = []any{name}
	case "sqlite3":
		query = `SELECT l.name AS name, COALESCE((SELECT group_concat(name, ',') FROM (SELECT name FROM pragma_index_info(l.name) ORDER BY seqno)), '') AS columns, l."unique" AS "unique", (l.origin = 'pk') AS "primary" FROM pragma_index_list(?) l ORDER BY l.name`
		args = []any{name}
	default:
		query = `SELECT ic.relname AS name, COALESCE((SELECT string_agg(a.attname, ',' ORDER BY k.position)
			FROM unnest(i.indkey::int2[]) WITH ORDINALITY AS k(attnum, position)
			JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum), '') AS columns,
			i.indisunique AS unique, i.indisprimary AS primary
			FROM pg_index i JOIN pg_class ic ON ic.oid = i.indexrelid WHERE i.indrelid = to_regclass(?) ORDER BY ic.relname`
		args = []any{quoteQualified(s.dialect, table)}
	}
	var rows []indexRow
	if err := s.selectInto(ctx, "schema.Indexes", &rows, query, args...); err != nil {
		return nil, err
	}
	indexes := make([]IndexInfo, len(rows))
	for i, row := range rows {
		indexes[i] = IndexInfo{Name: row.Name, Columns: splitList(row.Columns), Unique: row.Unique, Primary: row.Primary}
	}
	if s.dialect.DriverName() == "sqlite3" && !slices.ContainsFunc(indexes, func(idx IndexInfo) bool { return idx.Primary }) {
		var keys []string
		if err := s.selectInto(ctx, "schema.Indexes", &keys, "SELECT name FROM pragma_table_xinfo(?) WHERE pk > 0 ORDER BY pk", name); err != nil {
			return nil, err
		}
		if len(keys) > 0 {
			indexes = append(indexes, IndexInfo{Name: "primary", Columns: keys, Unique: true, Primary: true})
		}
	}
	return indexes, nil
}

// HasIndex reports whether table has an index matching an index name or ordered column list.
func (s *SchemaBuilder) HasIndex(ctx context.Context, table string, nameOrColumns ...string) (bool, error) {
	return s.hasIndex(ctx, table, nameOrColumns, false)
}

// HasUnique reports whether table has a unique index matching an index name or ordered column list.
func (s *SchemaBuilder) HasUnique(ctx context.Context, table string, nameOrColumns ...string) (bool, error) {
	return s.hasIndex(ctx, table, nameOrColumns, true)
}

func (s *SchemaBuilder) hasIndex(ctx context.Context, table string, nameOrColumns []string, unique bool) (bool, error) {
	indexes, err := s.Indexes(ctx, table)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(indexes, func(idx IndexInfo) bool {
		named := len(nameOrColumns) == 1 && strings.EqualFold(idx.Name, nameOrColumns[0])
		return (named || slices.Equal(idx.Columns, nameOrColumns)) && (idx.Unique || !unique)
	}), nil
}

type fkRow struct {
	Name           string `db:"name"`
	Columns        string `db:"columns"`
	ForeignSchema  string `db:"foreign_schema"`
	ForeignTable   string `db:"foreign_table"`
	ForeignColumns string `db:"foreign_columns"`
	OnUpdate       string `db:"on_update"`
	OnDelete       string `db:"on_delete"`
}

// ForeignKeys returns metadata for every foreign key constraint on table.
func (s *SchemaBuilder) ForeignKeys(ctx context.Context, table string) ([]ForeignKeyInfo, error) {
	if _, err := quoteIdentPath(s.dialect, table); err != nil {
		return nil, err
	}
	name := unqualified(table)
	var query string
	var args []any
	switch s.dialect.DriverName() {
	case "mysql":
		query = "SELECT kc.constraint_name AS `name`, group_concat(kc.column_name ORDER BY kc.ordinal_position SEPARATOR ',') AS `columns`, kc.referenced_table_schema AS `foreign_schema`, kc.referenced_table_name AS `foreign_table`, group_concat(kc.referenced_column_name ORDER BY kc.ordinal_position SEPARATOR ',') AS `foreign_columns`, lower(rc.update_rule) AS `on_update`, lower(rc.delete_rule) AS `on_delete` FROM information_schema.key_column_usage kc JOIN information_schema.referential_constraints rc ON rc.constraint_schema = kc.constraint_schema AND rc.constraint_name = kc.constraint_name WHERE kc.table_schema = DATABASE() AND kc.table_name = ? AND kc.referenced_table_name IS NOT NULL GROUP BY kc.constraint_name, kc.referenced_table_schema, kc.referenced_table_name, rc.update_rule, rc.delete_rule ORDER BY kc.constraint_name"
		args = []any{name}
	case "sqlite3":
		query = `SELECT '' AS name, group_concat("from", ',') AS columns, 'main' AS foreign_schema, "table" AS foreign_table, group_concat("to", ',') AS foreign_columns, lower(on_update) AS on_update, lower(on_delete) AS on_delete FROM (SELECT * FROM pragma_foreign_key_list(?) ORDER BY id DESC, seq) GROUP BY id, "table", on_update, on_delete ORDER BY id DESC`
		args = []any{name}
	default:
		action := func(column string) string {
			return "CASE " + column + " WHEN 'r' THEN 'restrict' WHEN 'c' THEN 'cascade' WHEN 'n' THEN 'set null' WHEN 'd' THEN 'set default' ELSE 'no action' END"
		}
		query = `SELECT c.conname AS name, string_agg(la.attname, ',' ORDER BY k.ord) AS columns,
			fn.nspname AS foreign_schema, fc.relname AS foreign_table, string_agg(fa.attname, ',' ORDER BY k.ord) AS foreign_columns,
			` + action("c.confupdtype") + ` AS on_update, ` + action("c.confdeltype") + ` AS on_delete
			FROM pg_constraint c JOIN pg_class fc ON fc.oid = c.confrelid JOIN pg_namespace fn ON fn.oid = fc.relnamespace
			JOIN LATERAL unnest(c.conkey) WITH ORDINALITY AS k(num, ord) ON true
			JOIN pg_attribute la ON la.attrelid = c.conrelid AND la.attnum = k.num
			JOIN pg_attribute fa ON fa.attrelid = c.confrelid AND fa.attnum = c.confkey[k.ord]
			WHERE c.contype = 'f' AND c.conrelid = to_regclass(?)
			GROUP BY c.conname, fn.nspname, fc.relname, c.confupdtype, c.confdeltype ORDER BY c.conname`
		args = []any{quoteQualified(s.dialect, table)}
	}
	var rows []fkRow
	if err := s.selectInto(ctx, "schema.ForeignKeys", &rows, query, args...); err != nil {
		return nil, err
	}
	out := make([]ForeignKeyInfo, len(rows))
	for i, row := range rows {
		out[i] = ForeignKeyInfo{
			Name: row.Name, Columns: splitList(row.Columns),
			ForeignSchema: row.ForeignSchema, ForeignTable: row.ForeignTable, ForeignColumns: splitList(row.ForeignColumns),
			OnUpdate: row.OnUpdate, OnDelete: row.OnDelete,
		}
	}
	return out, nil
}

func unqualified(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i+1:]
	}
	return name
}

// DropAllTables drops every table and view in the current schema/database.
func (s *SchemaBuilder) DropAllTables(ctx context.Context) error {
	tables, err := s.Tables(ctx)
	if err != nil {
		return err
	}
	views, err := s.Views(ctx)
	if err != nil {
		return err
	}
	driver := s.dialect.DriverName()
	var errs []error
	if driver == "mysql" {
		if err := s.exec(ctx, "schema.DropAllTables", "SET FOREIGN_KEY_CHECKS = 0"); err != nil {
			return err
		}
	}
	if driver == "sqlite3" {
		if err := s.exec(ctx, "schema.DropAllTables", "PRAGMA foreign_keys = OFF"); err != nil {
			return err
		}
	}
	for _, v := range views {
		qv, err := quoteIdentPath(s.dialect, v.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := s.exec(ctx, "schema.DropAllTables", "DROP VIEW IF EXISTS "+qv); err != nil {
			errs = append(errs, err)
		}
	}
	for _, t := range tables {
		qt, err := quoteIdentPath(s.dialect, t.Name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		stmt := "DROP TABLE IF EXISTS " + qt
		if driver == "postgres" {
			stmt += " CASCADE"
		}
		if err := s.exec(ctx, "schema.DropAllTables", stmt); err != nil {
			errs = append(errs, err)
		}
	}
	if driver == "mysql" {
		if err := s.exec(ctx, "schema.DropAllTables", "SET FOREIGN_KEY_CHECKS = 1"); err != nil {
			errs = append(errs, err)
		}
	}
	if driver == "sqlite3" {
		if err := s.exec(ctx, "schema.DropAllTables", "PRAGMA foreign_keys = ON"); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("schema drop all tables: %w", errs[0])
	}
	return nil
}
