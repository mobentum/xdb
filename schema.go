package xdb

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// SchemaBuilder creates, drops, renames, and inspects tables across dialects.
type SchemaBuilder struct {
	ec      execContext
	dialect Dialect
}

// Schema returns a SchemaBuilder bound to d's pool or active transaction.
func (d *DB) Schema() *SchemaBuilder {
	return &SchemaBuilder{ec: d.ec(), dialect: d.dialect}
}

// Schema returns a SchemaBuilder bound to the transaction.
func (t *TxDB) Schema() *SchemaBuilder {
	ec := t.ec
	ec.ext = t.tx
	return &SchemaBuilder{ec: ec, dialect: ec.dialect}
}

type columnKind int

const (
	colIncrements columnKind = iota
	colBigIncrements
	colInteger
	colBigInteger
	colSmallInteger
	colTinyInteger
	colBoolean
	colString
	colChar
	colText
	colMediumText
	colLongText
	colDecimal
	colFloat
	colDouble
	colDate
	colDateTime
	colTimestamp
	colTimestampTZ
	colTime
	colJSON
	colJSONB
	colUUID
	colBinary
	colVector
)

// Column describes a column in a Blueprint and supports fluent modifiers.
type Column struct {
	bp          *Blueprint
	name        string
	kind        columnKind
	length      int
	total       int
	places      int
	nullable    bool
	hasDefault  bool
	defaultVal  any
	defaultExpr string
	autoInc     bool
	primary     bool
	unique      bool
	index       bool
	useCurrent  bool
	unsigned    bool
	dimensions  int
}

// Constrained starts a foreign key constraint for this column.
func (c *Column) Constrained() *ForeignKey {
	return c.bp.Foreign(c.name)
}

// ForeignKey describes a foreign key constraint in a Blueprint.
type ForeignKey struct {
	columns    []string
	refTable   string
	refColumns []string
	onDelete   string
	onUpdate   string
}

// Foreign registers a foreign key constraint over columns.
func (b *Blueprint) Foreign(columns ...string) *ForeignKey {
	fk := &ForeignKey{columns: columns}
	b.foreignKeys = append(b.foreignKeys, fk)
	return fk
}

// ForeignID adds a big integer column used as a foreign key.
// On MySQL it is unsigned to match BigIncrements primary keys.
func (b *Blueprint) ForeignID(name string) *Column {
	c := b.BigInteger(name)
	c.unsigned = true
	return c
}

// References sets the referenced table and columns.
func (f *ForeignKey) References(table string, columns ...string) *ForeignKey {
	f.refTable = table
	f.refColumns = columns
	if len(f.refColumns) == 0 {
		f.refColumns = []string{"id"}
	}
	return f
}

// OnDelete sets the ON DELETE action.
func (f *ForeignKey) OnDelete(action string) *ForeignKey { f.onDelete = action; return f }

// OnUpdate sets the ON UPDATE action.
func (f *ForeignKey) OnUpdate(action string) *ForeignKey { f.onUpdate = action; return f }

var fkActions = map[string]bool{
	"CASCADE": true, "SET NULL": true, "RESTRICT": true, "NO ACTION": true, "SET DEFAULT": true,
}

func (f *ForeignKey) sql(d Dialect, table string) (string, error) {
	if len(f.columns) == 0 {
		return "", fmt.Errorf("foreign key columns are required")
	}
	if f.refTable == "" {
		return "", fmt.Errorf("foreign key referenced table is required")
	}
	if len(f.columns) != len(f.refColumns) {
		return "", fmt.Errorf("foreign key column count does not match referenced columns")
	}
	cols, err := quoteIdentList(d, f.columns)
	if err != nil {
		return "", err
	}
	refTable, err := quoteIdentPath(d, f.refTable)
	if err != nil {
		return "", err
	}
	refCols, err := quoteIdentList(d, f.refColumns)
	if err != nil {
		return "", err
	}
	clause := "FOREIGN KEY (" + cols + ") REFERENCES " + refTable + " (" + refCols + ")"
	if f.onDelete != "" {
		action := strings.ToUpper(f.onDelete)
		if !fkActions[action] {
			return "", fmt.Errorf("invalid ON DELETE action %q", f.onDelete)
		}
		clause += " ON DELETE " + action
	}
	if f.onUpdate != "" {
		action := strings.ToUpper(f.onUpdate)
		if !fkActions[action] {
			return "", fmt.Errorf("invalid ON UPDATE action %q", f.onUpdate)
		}
		clause += " ON UPDATE " + action
	}
	return clause, nil
}

func (f *ForeignKey) constraintName(table string) string {
	name := strings.ReplaceAll(table, ".", "_") + "_" + strings.Join(f.columns, "_") + "_foreign"
	return name
}

// Nullable marks the column as NULLable.
func (c *Column) Nullable() *Column { c.nullable = true; return c }

// Default sets a literal default value for the column.
func (c *Column) Default(value any) *Column {
	c.hasDefault = true
	c.defaultVal = value
	return c
}

// DefaultExpr sets a raw SQL default expression for the column.
func (c *Column) DefaultExpr(expr string) *Column { c.defaultExpr = expr; return c }

// Unique adds a UNIQUE constraint to the column.
func (c *Column) Unique() *Column { c.unique = true; return c }

// Primary adds a PRIMARY KEY constraint to the column.
func (c *Column) Primary() *Column { c.primary = true; return c }

// Index adds an index on the column.
func (c *Column) Index() *Column { c.index = true; return c }

// AutoIncrement marks an integer column as auto-incrementing.
func (c *Column) AutoIncrement() *Column { c.autoInc = true; return c }

// UseCurrent sets DEFAULT CURRENT_TIMESTAMP.
func (c *Column) UseCurrent() *Column { c.useCurrent = true; return c }

// Length sets the length for string and char columns.
func (c *Column) Length(n int) *Column { c.length = n; return c }

// Unsigned marks an integer column as unsigned on MySQL/MariaDB.
func (c *Column) Unsigned() *Column { c.unsigned = true; return c }

// Blueprint records columns and indexes while Create builds a table.
type Blueprint struct {
	dialect     Dialect
	table       string
	columns     []*Column
	primaries   [][]string
	uniques     [][]string
	indexes     [][]string
	fullTexts   [][]string
	foreignKeys []*ForeignKey
	renames     [][2]string
	drops       []string
	dropIndexes []string
	err         error
}

func (b *Blueprint) add(c *Column) *Column {
	c.bp = b
	b.columns = append(b.columns, c)
	return c
}

func (b *Blueprint) fail(err error) {
	if b.err == nil {
		b.err = err
	}
}

// ID adds a big auto-incrementing primary key named id.
func (b *Blueprint) ID() *Column { return b.BigIncrements("id") }

// Increments adds an auto-incrementing primary key.
func (b *Blueprint) Increments(name string) *Column {
	c := b.add(&Column{name: name, kind: colIncrements})
	c.autoInc = true
	c.primary = true
	return c
}

// BigIncrements adds a bigint auto-incrementing primary key.
func (b *Blueprint) BigIncrements(name string) *Column {
	c := b.add(&Column{name: name, kind: colBigIncrements})
	c.autoInc = true
	c.primary = true
	return c
}

// Integer adds an integer column.
func (b *Blueprint) Integer(name string) *Column { return b.add(&Column{name: name, kind: colInteger}) }

// BigInteger adds a bigint column.
func (b *Blueprint) BigInteger(name string) *Column {
	return b.add(&Column{name: name, kind: colBigInteger})
}

// SmallInteger adds a smallint column.
func (b *Blueprint) SmallInteger(name string) *Column {
	return b.add(&Column{name: name, kind: colSmallInteger})
}

// TinyInteger adds a tinyint column.
func (b *Blueprint) TinyInteger(name string) *Column {
	return b.add(&Column{name: name, kind: colTinyInteger})
}

// Boolean adds a boolean column.
func (b *Blueprint) Boolean(name string) *Column { return b.add(&Column{name: name, kind: colBoolean}) }

// String adds a VARCHAR column (default length 255).
func (b *Blueprint) String(name string) *Column { return b.add(&Column{name: name, kind: colString}) }

// Char adds a CHAR column.
func (b *Blueprint) Char(name string) *Column {
	return b.add(&Column{name: name, kind: colChar, length: 255})
}

// Text adds a TEXT column.
func (b *Blueprint) Text(name string) *Column { return b.add(&Column{name: name, kind: colText}) }

// MediumText adds a medium TEXT column.
func (b *Blueprint) MediumText(name string) *Column {
	return b.add(&Column{name: name, kind: colMediumText})
}

// LongText adds a long TEXT column.
func (b *Blueprint) LongText(name string) *Column {
	return b.add(&Column{name: name, kind: colLongText})
}

// Decimal adds a DECIMAL/NUMERIC column.
func (b *Blueprint) Decimal(name string, total, places int) *Column {
	return b.add(&Column{name: name, kind: colDecimal, total: total, places: places})
}

// Float adds a float column.
func (b *Blueprint) Float(name string) *Column { return b.add(&Column{name: name, kind: colFloat}) }

// Double adds a double column.
func (b *Blueprint) Double(name string) *Column { return b.add(&Column{name: name, kind: colDouble}) }

// Date adds a DATE column.
func (b *Blueprint) Date(name string) *Column { return b.add(&Column{name: name, kind: colDate}) }

// DateTime adds a DATETIME/TIMESTAMP column.
func (b *Blueprint) DateTime(name string) *Column {
	return b.add(&Column{name: name, kind: colDateTime})
}

// Timestamp adds a TIMESTAMP column.
func (b *Blueprint) Timestamp(name string) *Column {
	return b.add(&Column{name: name, kind: colTimestamp})
}

// TimestampTZ adds a timezone-aware TIMESTAMP column.
func (b *Blueprint) TimestampTZ(name string) *Column {
	return b.add(&Column{name: name, kind: colTimestampTZ})
}

// Time adds a TIME column.
func (b *Blueprint) Time(name string) *Column { return b.add(&Column{name: name, kind: colTime}) }

// JSON adds a JSON column.
func (b *Blueprint) JSON(name string) *Column { return b.add(&Column{name: name, kind: colJSON}) }

// JSONB adds a JSONB column (JSON on MySQL/SQLite).
func (b *Blueprint) JSONB(name string) *Column { return b.add(&Column{name: name, kind: colJSONB}) }

// UUID adds a UUID column.
func (b *Blueprint) UUID(name string) *Column { return b.add(&Column{name: name, kind: colUUID}) }

// Binary adds a binary column.
func (b *Blueprint) Binary(name string) *Column { return b.add(&Column{name: name, kind: colBinary}) }

// Vector adds a pgvector vector(dimensions) column (PostgreSQL only).
func (b *Blueprint) Vector(name string, dimensions int) *Column {
	return b.add(&Column{name: name, kind: colVector, dimensions: dimensions})
}

// FullText adds a full-text index over columns created after the table.
func (b *Blueprint) FullText(columns ...string) {
	b.fullTexts = append(b.fullTexts, columns)
}

// Timestamps adds NULLable created_at and updated_at timestamp columns.
func (b *Blueprint) Timestamps() {
	b.Timestamp("created_at").Nullable()
	b.Timestamp("updated_at").Nullable()
}

// TimestampsTZ adds NULLable timezone-aware created_at and updated_at columns.
func (b *Blueprint) TimestampsTZ() {
	b.TimestampTZ("created_at").Nullable()
	b.TimestampTZ("updated_at").Nullable()
}

// SoftDeletes adds a NULLable deleted_at timestamp column.
func (b *Blueprint) SoftDeletes() { b.Timestamp("deleted_at").Nullable() }

// RememberToken adds a NULLable remember_token string column.
func (b *Blueprint) RememberToken() { b.String("remember_token").Length(100).Nullable() }

// Primary adds a table-level primary key constraint.
func (b *Blueprint) Primary(columns ...string) { b.primaries = append(b.primaries, columns) }

// Unique adds a table-level unique constraint.
func (b *Blueprint) Unique(columns ...string) { b.uniques = append(b.uniques, columns) }

// Index adds an index to create after the table.
func (b *Blueprint) Index(columns ...string) { b.indexes = append(b.indexes, columns) }

// RenameColumn renames an existing column during Alter.
func (b *Blueprint) RenameColumn(from, to string) { b.renames = append(b.renames, [2]string{from, to}) }

// DropColumn drops existing columns during Alter.
func (b *Blueprint) DropColumn(columns ...string) { b.drops = append(b.drops, columns...) }

// DropIndex drops an existing index by name during Alter.
func (b *Blueprint) DropIndex(name string) { b.dropIndexes = append(b.dropIndexes, name) }

func quoteIdentPath(d Dialect, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty identifier")
	}
	parts := strings.Split(name, ".")
	for i, part := range parts {
		if !validIdentifier(part) {
			return "", fmt.Errorf("invalid identifier %q", name)
		}
		parts[i] = d.QuoteIdent(part)
	}
	return strings.Join(parts, "."), nil
}

func (b *Blueprint) columnType(c *Column) (string, error) {
	driver := b.dialect.DriverName()
	mysql := driver == "mysql"
	sqlite := driver == "sqlite3"
	switch c.kind {
	case colIncrements:
		switch {
		case mysql:
			return "INT UNSIGNED", nil
		case sqlite:
			return "INTEGER", nil
		default:
			return "SERIAL", nil
		}
	case colBigIncrements:
		switch {
		case mysql:
			return "BIGINT UNSIGNED", nil
		case sqlite:
			return "INTEGER", nil
		default:
			return "BIGSERIAL", nil
		}
	case colInteger:
		if mysql {
			if c.unsigned {
				return "INT UNSIGNED", nil
			}
			return "INT", nil
		}
		return "INTEGER", nil
	case colBigInteger:
		if sqlite {
			return "INTEGER", nil
		}
		if mysql && c.unsigned {
			return "BIGINT UNSIGNED", nil
		}
		return "BIGINT", nil
	case colSmallInteger:
		if sqlite {
			return "INTEGER", nil
		}
		if mysql && c.unsigned {
			return "SMALLINT UNSIGNED", nil
		}
		return "SMALLINT", nil
	case colTinyInteger:
		switch {
		case mysql:
			if c.unsigned {
				return "TINYINT UNSIGNED", nil
			}
			return "TINYINT", nil
		case sqlite:
			return "INTEGER", nil
		default:
			return "SMALLINT", nil
		}
	case colBoolean:
		switch {
		case mysql:
			return "TINYINT(1)", nil
		case sqlite:
			return "INTEGER", nil
		default:
			return "BOOLEAN", nil
		}
	case colString:
		n := c.length
		if n <= 0 {
			n = 255
		}
		return fmt.Sprintf("VARCHAR(%d)", n), nil
	case colChar:
		n := c.length
		if n <= 0 {
			n = 255
		}
		return fmt.Sprintf("CHAR(%d)", n), nil
	case colText:
		return "TEXT", nil
	case colMediumText:
		if mysql {
			return "MEDIUMTEXT", nil
		}
		return "TEXT", nil
	case colLongText:
		if mysql {
			return "LONGTEXT", nil
		}
		return "TEXT", nil
	case colDecimal:
		base := "NUMERIC"
		if mysql {
			base = "DECIMAL"
		}
		if c.total > 0 {
			return fmt.Sprintf("%s(%d, %d)", base, c.total, c.places), nil
		}
		return base, nil
	case colFloat:
		if mysql {
			return "FLOAT", nil
		}
		return "REAL", nil
	case colDouble:
		switch {
		case mysql:
			return "DOUBLE", nil
		case sqlite:
			return "REAL", nil
		default:
			return "DOUBLE PRECISION", nil
		}
	case colDate:
		return "DATE", nil
	case colDateTime:
		switch {
		case mysql:
			return "DATETIME", nil
		case sqlite:
			return "DATETIME", nil
		default:
			return "TIMESTAMP", nil
		}
	case colTimestamp:
		if sqlite {
			return "DATETIME", nil
		}
		return "TIMESTAMP", nil
	case colTimestampTZ:
		switch {
		case mysql, sqlite:
			return "TIMESTAMP", nil
		default:
			return "TIMESTAMPTZ", nil
		}
	case colTime:
		return "TIME", nil
	case colJSON:
		if sqlite {
			return "TEXT", nil
		}
		return "JSON", nil
	case colJSONB:
		switch {
		case sqlite:
			return "TEXT", nil
		case mysql:
			return "JSON", nil
		default:
			return "JSONB", nil
		}
	case colUUID:
		if mysql {
			return "CHAR(36)", nil
		}
		if sqlite {
			return "TEXT", nil
		}
		return "UUID", nil
	case colBinary:
		switch {
		case mysql:
			return "BLOB", nil
		case sqlite:
			return "BLOB", nil
		default:
			return "BYTEA", nil
		}
	case colVector:
		if b.dialect.DriverName() != "postgres" {
			return "", fmt.Errorf("column %q: vector columns are only supported on PostgreSQL/pgvector", c.name)
		}
		if c.dimensions <= 0 {
			return "", fmt.Errorf("column %q: vector dimensions must be positive", c.name)
		}
		return fmt.Sprintf("vector(%d)", c.dimensions), nil
	}
	return "", fmt.Errorf("unsupported column kind")
}

func defaultLiteral(v any) string {
	switch x := v.(type) {
	case nil:
		return "NULL"
	case bool:
		if x {
			return "TRUE"
		}
		return "FALSE"
	case time.Time:
		return "'" + x.UTC().Format("2006-01-02 15:04:05") + "'"
	case string:
		return "'" + strings.ReplaceAll(x, "'", "''") + "'"
	default:
		return fmt.Sprint(x)
	}
}

func (b *Blueprint) columnSQL(c *Column) (string, error) {
	name, err := quoteIdentPath(b.dialect, c.name)
	if err != nil {
		return "", err
	}
	if c.autoInc {
		switch c.kind {
		case colInteger, colBigInteger, colSmallInteger, colTinyInteger, colIncrements, colBigIncrements:
		default:
			return "", fmt.Errorf("column %q: auto increment requires an integer type", c.name)
		}
	}
	typ, err := b.columnType(c)
	if err != nil {
		return "", err
	}
	driver := b.dialect.DriverName()
	if c.autoInc {
		switch driver {
		case "postgres":
			switch c.kind {
			case colInteger, colSmallInteger, colTinyInteger, colIncrements:
				typ = "SERIAL"
			case colBigInteger, colBigIncrements:
				typ = "BIGSERIAL"
			}
		case "sqlite3":
			typ = "INTEGER"
		}
	}

	var sb strings.Builder
	sb.WriteString(name)
	sb.WriteString(" ")
	sb.WriteString(typ)
	switch driver {
	case "sqlite3":
		if c.autoInc {
			sb.WriteString(" PRIMARY KEY AUTOINCREMENT")
		} else {
			if c.primary {
				sb.WriteString(" PRIMARY KEY")
			}
			if c.nullable {
				sb.WriteString(" NULL")
			} else {
				sb.WriteString(" NOT NULL")
			}
		}
	case "mysql":
		if c.autoInc {
			sb.WriteString(" NOT NULL AUTO_INCREMENT")
		} else if c.nullable {
			sb.WriteString(" NULL")
		} else {
			sb.WriteString(" NOT NULL")
		}
		if c.primary {
			sb.WriteString(" PRIMARY KEY")
		}
	default:
		if !c.autoInc {
			if c.nullable {
				sb.WriteString(" NULL")
			} else {
				sb.WriteString(" NOT NULL")
			}
		}
		if c.primary {
			sb.WriteString(" PRIMARY KEY")
		}
	}
	if c.unique {
		sb.WriteString(" UNIQUE")
	}
	switch {
	case c.useCurrent:
		sb.WriteString(" DEFAULT CURRENT_TIMESTAMP")
	case c.defaultExpr != "":
		sb.WriteString(" DEFAULT ")
		sb.WriteString(c.defaultExpr)
	case c.hasDefault:
		sb.WriteString(" DEFAULT ")
		sb.WriteString(defaultLiteral(c.defaultVal))
	}
	return sb.String(), nil
}

func quoteIdentList(d Dialect, columns []string) (string, error) {
	if len(columns) == 0 {
		return "", fmt.Errorf("index columns are required")
	}
	quoted := make([]string, len(columns))
	for i, col := range columns {
		q, err := quoteIdentPath(d, col)
		if err != nil {
			return "", err
		}
		quoted[i] = q
	}
	return strings.Join(quoted, ", "), nil
}

func (s *SchemaBuilder) createStatements(table string, define func(*Blueprint)) ([]string, error) {
	qt, err := quoteIdentPath(s.dialect, table)
	if err != nil {
		return nil, err
	}
	b := &Blueprint{dialect: s.dialect, table: table}
	define(b)
	if b.err != nil {
		return nil, b.err
	}
	if len(b.columns) == 0 {
		return nil, fmt.Errorf("schema create %q: no columns", table)
	}
	var defs []string
	for _, c := range b.columns {
		def, err := b.columnSQL(c)
		if err != nil {
			return nil, err
		}
		defs = append(defs, def)
		if c.index {
			b.indexes = append(b.indexes, []string{c.name})
		}
	}
	for _, cols := range b.primaries {
		q, err := quoteIdentList(s.dialect, cols)
		if err != nil {
			return nil, err
		}
		defs = append(defs, "PRIMARY KEY ("+q+")")
	}
	for _, cols := range b.uniques {
		q, err := quoteIdentList(s.dialect, cols)
		if err != nil {
			return nil, err
		}
		defs = append(defs, "UNIQUE ("+q+")")
	}
	for _, fk := range b.foreignKeys {
		clause, err := fk.sql(s.dialect, table)
		if err != nil {
			return nil, err
		}
		defs = append(defs, clause)
	}
	stmts := []string{"CREATE TABLE " + qt + " (" + strings.Join(defs, ", ") + ")"}
	for _, cols := range b.indexes {
		qcols, err := quoteIdentList(s.dialect, cols)
		if err != nil {
			return nil, err
		}
		name := strings.ReplaceAll(table, ".", "_") + "_" + strings.Join(cols, "_") + "_index"
		qname, err := quoteIdentPath(s.dialect, name)
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, "CREATE INDEX "+qname+" ON "+qt+" ("+qcols+")")
	}
	for _, cols := range b.fullTexts {
		if len(cols) == 0 {
			return nil, fmt.Errorf("full-text index columns are required")
		}
		name := strings.ReplaceAll(table, ".", "_") + "_" + strings.Join(cols, "_") + "_fulltext_index"
		qname, err := quoteIdentPath(s.dialect, name)
		if err != nil {
			return nil, err
		}
		switch s.dialect.DriverName() {
		case "postgres":
			vec, err := tsvectorSQL(s.dialect, "english", cols)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, "CREATE INDEX "+qname+" ON "+qt+" USING GIN ("+vec+")")
		case "mysql":
			qcols, err := quoteIdentList(s.dialect, cols)
			if err != nil {
				return nil, err
			}
			stmts = append(stmts, "CREATE FULLTEXT INDEX "+qname+" ON "+qt+" ("+qcols+")")
		default:
			return nil, fmt.Errorf("full-text indexes are not supported on SQLite")
		}
	}
	return stmts, nil
}

// Create creates table using the columns and indexes added in define.
func (s *SchemaBuilder) Create(ctx context.Context, table string, define func(*Blueprint)) error {
	stmts, err := s.createStatements(table, define)
	if err != nil {
		return err
	}
	for _, stmt := range stmts {
		if err := s.exec(ctx, "schema.Create", stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *SchemaBuilder) alterStatements(table string, define func(*Blueprint)) ([]string, error) {
	qt, err := quoteIdentPath(s.dialect, table)
	if err != nil {
		return nil, err
	}
	b := &Blueprint{dialect: s.dialect, table: table}
	define(b)
	if b.err != nil {
		return nil, b.err
	}
	var stmts []string
	for _, c := range b.columns {
		def, err := b.columnSQL(c)
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, "ALTER TABLE "+qt+" ADD COLUMN "+def)
		if c.index {
			b.indexes = append(b.indexes, []string{c.name})
		}
	}
	for _, r := range b.renames {
		from, err := quoteIdentPath(s.dialect, r[0])
		if err != nil {
			return nil, err
		}
		to, err := quoteIdentPath(s.dialect, r[1])
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, "ALTER TABLE "+qt+" RENAME COLUMN "+from+" TO "+to)
	}
	for _, col := range b.drops {
		qcol, err := quoteIdentPath(s.dialect, col)
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, "ALTER TABLE "+qt+" DROP COLUMN "+qcol)
	}
	for _, fk := range b.foreignKeys {
		if s.dialect.DriverName() == "sqlite3" {
			return nil, fmt.Errorf("schema alter: adding foreign keys is not supported on SQLite")
		}
		clause, err := fk.sql(s.dialect, table)
		if err != nil {
			return nil, err
		}
		name, err := quoteIdentPath(s.dialect, fk.constraintName(table))
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, "ALTER TABLE "+qt+" ADD CONSTRAINT "+name+" "+clause)
	}
	for _, name := range b.dropIndexes {
		qname, err := quoteIdentPath(s.dialect, name)
		if err != nil {
			return nil, err
		}
		if s.dialect.DriverName() == "mysql" {
			stmts = append(stmts, "DROP INDEX "+qname+" ON "+qt)
		} else {
			stmts = append(stmts, "DROP INDEX "+qname)
		}
	}
	for _, cols := range b.indexes {
		qcols, err := quoteIdentList(s.dialect, cols)
		if err != nil {
			return nil, err
		}
		name := strings.ReplaceAll(table, ".", "_") + "_" + strings.Join(cols, "_") + "_index"
		qname, err := quoteIdentPath(s.dialect, name)
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, "CREATE INDEX "+qname+" ON "+qt+" ("+qcols+")")
	}
	if len(stmts) == 0 {
		return nil, fmt.Errorf("schema alter %q: no changes", table)
	}
	return stmts, nil
}

// Alter alters table by adding/renaming/dropping columns, adding/dropping indexes, or adding foreign keys.
func (s *SchemaBuilder) Alter(ctx context.Context, table string, define func(*Blueprint)) error {
	stmts, err := s.alterStatements(table, define)
	if err != nil {
		return err
	}
	for _, stmt := range stmts {
		if err := s.exec(ctx, "schema.Alter", stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *SchemaBuilder) exec(ctx context.Context, op, query string) error {
	s.ec.log(ctx, op, query, nil)
	if _, err := s.ec.ext.ExecContext(ctx, query); err != nil {
		return s.ec.wrapErr(op, err, query, nil)
	}
	return nil
}

// Drop drops table.
func (s *SchemaBuilder) Drop(ctx context.Context, table string) error {
	qt, err := quoteIdentPath(s.dialect, table)
	if err != nil {
		return err
	}
	return s.exec(ctx, "schema.Drop", "DROP TABLE "+qt)
}

// DropIfExists drops table if it exists.
func (s *SchemaBuilder) DropIfExists(ctx context.Context, table string) error {
	qt, err := quoteIdentPath(s.dialect, table)
	if err != nil {
		return err
	}
	return s.exec(ctx, "schema.DropIfExists", "DROP TABLE IF EXISTS "+qt)
}

// Rename renames table from to to.
func (s *SchemaBuilder) Rename(ctx context.Context, from, to string) error {
	qfrom, err := quoteIdentPath(s.dialect, from)
	if err != nil {
		return err
	}
	qto, err := quoteIdentPath(s.dialect, to)
	if err != nil {
		return err
	}
	if s.dialect.DriverName() == "mysql" {
		return s.exec(ctx, "schema.Rename", "RENAME TABLE "+qfrom+" TO "+qto)
	}
	return s.exec(ctx, "schema.Rename", "ALTER TABLE "+qfrom+" RENAME TO "+qto)
}

func (s *SchemaBuilder) exists(ctx context.Context, op, query string, args ...any) (bool, error) {
	q := s.ec.placeholder()(query)
	s.ec.log(ctx, op, q, args)
	var exists bool
	if err := s.ec.ext.GetContext(ctx, &exists, q, args...); err != nil {
		return false, s.ec.wrapErr(op, err, q, args)
	}
	return exists, nil
}

// HasTable reports whether table exists.
func (s *SchemaBuilder) HasTable(ctx context.Context, table string) (bool, error) {
	if _, err := quoteIdentPath(s.dialect, table); err != nil {
		return false, err
	}
	switch s.dialect.DriverName() {
	case "mysql":
		return s.exists(ctx, "schema.HasTable",
			"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?)", table)
	case "sqlite3":
		return s.exists(ctx, "schema.HasTable",
			"SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)", table)
	default:
		return s.exists(ctx, "schema.HasTable",
			"SELECT EXISTS (SELECT 1 FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = ?)", table)
	}
}

// HasColumn reports whether table has column.
func (s *SchemaBuilder) HasColumn(ctx context.Context, table, column string) (bool, error) {
	if _, err := quoteIdentPath(s.dialect, table); err != nil {
		return false, err
	}
	if _, err := quoteIdentPath(s.dialect, column); err != nil {
		return false, err
	}
	switch s.dialect.DriverName() {
	case "mysql":
		return s.exists(ctx, "schema.HasColumn",
			"SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?)", table, column)
	case "sqlite3":
		return s.exists(ctx, "schema.HasColumn",
			"SELECT EXISTS (SELECT 1 FROM pragma_table_info(?) WHERE name = ?)", table, column)
	default:
		return s.exists(ctx, "schema.HasColumn",
			"SELECT EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?)", table, column)
	}
}

// HasColumns reports whether table has every column.
func (s *SchemaBuilder) HasColumns(ctx context.Context, table string, columns ...string) (bool, error) {
	for _, column := range columns {
		ok, err := s.HasColumn(ctx, table, column)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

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

// SchemaDump holds a schema dump's path and SQL contents.
type SchemaDump struct {
	Path     string
	Contents []byte
}

func sqlDefaultLiteral(driver, value string) string {
	v := strings.TrimSpace(value)
	if v == "" {
		return ""
	}
	lower := strings.ToLower(v)
	if lower == "null" || lower == "true" || lower == "false" || lower == "current_timestamp" ||
		lower == "now()" || strings.HasPrefix(v, "'") || strings.HasPrefix(v, "\"") ||
		strings.Contains(v, "(") || regexp.MustCompile(`^[-+]?[0-9]+(\.[0-9]+)?$`).MatchString(v) {
		return v
	}
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

func (s *SchemaBuilder) orderTables(ctx context.Context, tables []TableInfo) ([]TableInfo, error) {
	byName := make(map[string]TableInfo, len(tables))
	for _, t := range tables {
		byName[t.Name] = t
	}
	deps := make(map[string][]string, len(tables))
	for _, t := range tables {
		fks, err := s.ForeignKeys(ctx, t.Name)
		if err != nil {
			return nil, err
		}
		for _, fk := range fks {
			if fk.ForeignTable != "" && fk.ForeignTable != t.Name {
				deps[t.Name] = append(deps[t.Name], fk.ForeignTable)
			}
		}
	}
	ordered := make([]TableInfo, 0, len(tables))
	state := make(map[string]int, len(tables))
	var visit func(name string)
	visit = func(name string) {
		if state[name] != 0 {
			return
		}
		state[name] = 1
		for _, dep := range deps[name] {
			if _, ok := byName[dep]; ok {
				visit(dep)
			}
		}
		state[name] = 2
		if t, ok := byName[name]; ok {
			ordered = append(ordered, t)
		}
	}
	for _, t := range tables {
		visit(t.Name)
	}
	return ordered, nil
}

// Dump renders the schema as SQL statements for the current dialect. When
// withoutMigrationData is false, rows of xdb_migrations are included as INSERTs.
func (s *SchemaBuilder) Dump(ctx context.Context, withoutMigrationData bool) ([]byte, error) {
	tables, err := s.Tables(ctx)
	if err != nil {
		return nil, err
	}
	tables, err = s.orderTables(ctx, tables)
	if err != nil {
		return nil, err
	}
	driver := s.dialect.DriverName()
	var stmts []string
	for _, t := range tables {
		indexes, err := s.Indexes(ctx, t.Name)
		if err != nil {
			return nil, err
		}
		cols, err := s.Columns(ctx, t.Name)
		if err != nil {
			return nil, err
		}
		fks, err := s.ForeignKeys(ctx, t.Name)
		if err != nil {
			return nil, err
		}
		qtable, err := quoteIdentPath(s.dialect, t.Name)
		if err != nil {
			return nil, err
		}
		primaryCols := map[string]bool{}
		primaryCount := 0
		for _, idx := range indexes {
			if idx.Primary {
				primaryCount += len(idx.Columns)
				for _, col := range idx.Columns {
					primaryCols[col] = true
				}
			}
		}
		inlineSQLitePK := false
		var defs []string
		for _, c := range cols {
			qcol, err := quoteIdentPath(s.dialect, c.Name)
			if err != nil {
				return nil, err
			}
			if c.AutoIncrement && driver == "sqlite3" && primaryCount == 1 && primaryCols[c.Name] && strings.Contains(strings.ToUpper(c.Type), "INT") {
				defs = append(defs, qcol+" INTEGER PRIMARY KEY AUTOINCREMENT")
				inlineSQLitePK = true
				continue
			}
			typ := c.Type
			if c.AutoIncrement && driver == "postgres" {
				lower := strings.ToLower(typ)
				switch {
				case strings.Contains(lower, "bigint"):
					typ = "BIGSERIAL"
				case strings.Contains(lower, "smallint"):
					typ = "SMALLSERIAL"
				default:
					typ = "SERIAL"
				}
			}
			def := qcol + " " + typ
			if c.Nullable {
				def += " NULL"
			} else {
				def += " NOT NULL"
			}
			if c.AutoIncrement && driver == "mysql" {
				def += " AUTO_INCREMENT"
			} else if c.Default != nil {
				if lit := sqlDefaultLiteral(driver, *c.Default); lit != "" {
					def += " DEFAULT " + lit
				}
			}
			defs = append(defs, def)
		}
		var indexStmts []string
		for _, idx := range indexes {
			if len(idx.Columns) == 0 {
				continue
			}
			qcols, err := quoteIdentList(s.dialect, idx.Columns)
			if err != nil {
				return nil, err
			}
			if idx.Primary {
				if inlineSQLitePK {
					continue
				}
				defs = append(defs, "PRIMARY KEY ("+qcols+")")
				continue
			}
			if idx.Unique {
				defs = append(defs, "UNIQUE ("+qcols+")")
				continue
			}
			qname, err := quoteIdentPath(s.dialect, idx.Name)
			if err != nil {
				return nil, err
			}
			indexStmts = append(indexStmts, "CREATE INDEX "+qname+" ON "+qtable+" ("+qcols+")")
		}
		for _, fk := range fks {
			qcols, err := quoteIdentList(s.dialect, fk.Columns)
			if err != nil {
				return nil, err
			}
			qref, err := quoteIdentPath(s.dialect, fk.ForeignTable)
			if err != nil {
				return nil, err
			}
			qrefcols, err := quoteIdentList(s.dialect, fk.ForeignColumns)
			if err != nil {
				return nil, err
			}
			clause := "FOREIGN KEY (" + qcols + ") REFERENCES " + qref + " (" + qrefcols + ")"
			if fk.OnDelete != "" && fk.OnDelete != "no action" {
				clause += " ON DELETE " + strings.ToUpper(fk.OnDelete)
			}
			if fk.OnUpdate != "" && fk.OnUpdate != "no action" {
				clause += " ON UPDATE " + strings.ToUpper(fk.OnUpdate)
			}
			defs = append(defs, clause)
		}
		stmts = append(stmts, "CREATE TABLE "+qtable+" ("+strings.Join(defs, ", ")+")")
		stmts = append(stmts, indexStmts...)
	}

	views, err := s.Views(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range views {
		qview, err := quoteIdentPath(s.dialect, v.Name)
		if err != nil {
			return nil, err
		}
		def := strings.TrimSpace(v.Definition)
		upper := strings.ToUpper(def)
		if strings.HasPrefix(upper, "CREATE ") {
			stmts = append(stmts, def)
		} else if def != "" {
			stmts = append(stmts, "CREATE VIEW "+qview+" AS "+def)
		}
	}

	if !withoutMigrationData {
		hasMigrations := false
		for _, t := range tables {
			if t.Name == "xdb_migrations" {
				hasMigrations = true
			}
		}
		if hasMigrations {
			type migrationRow struct {
				Name  string `db:"name"`
				Batch int    `db:"batch"`
			}
			var rows []migrationRow
			if err := s.selectInto(ctx, "schema.Dump", &rows,
				"SELECT name, batch FROM "+quoteQualified(s.dialect, "xdb_migrations")+" ORDER BY name"); err != nil {
				return nil, err
			}
			qtable := quoteQualified(s.dialect, "xdb_migrations")
			for _, row := range rows {
				stmts = append(stmts, fmt.Sprintf("INSERT INTO %s (%s, %s) VALUES (%s, %d)",
					qtable, quoteQualified(s.dialect, "name"), quoteQualified(s.dialect, "batch"),
					defaultLiteral(row.Name), row.Batch))
			}
		}
	}
	if len(stmts) == 0 {
		return []byte{}, nil
	}
	return []byte(strings.Join(stmts, ";\n") + ";\n"), nil
}

func splitSQLStatements(sql string) []string {
	var out []string
	var b strings.Builder
	var quote byte
	for i := 0; i < len(sql); i++ {
		c := sql[i]
		if quote != 0 {
			b.WriteByte(c)
			if c == quote {
				if i+1 < len(sql) && sql[i+1] == quote {
					b.WriteByte(sql[i+1])
					i++
				} else {
					quote = 0
				}
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
			b.WriteByte(c)
		case ';':
			if stmt := strings.TrimSpace(b.String()); stmt != "" {
				out = append(out, stmt)
			}
			b.Reset()
		default:
			b.WriteByte(c)
		}
	}
	if stmt := strings.TrimSpace(b.String()); stmt != "" {
		out = append(out, stmt)
	}
	return out
}

// Load executes the SQL statements of a schema dump.
func (s *SchemaBuilder) Load(ctx context.Context, contents []byte) error {
	for _, stmt := range splitSQLStatements(string(contents)) {
		if err := s.exec(ctx, "schema.Load", stmt); err != nil {
			return err
		}
	}
	return nil
}

// DumpSchema writes the database schema to path as SQL.
func (d *DB) DumpSchema(ctx context.Context, path string, withoutMigrationData bool) error {
	contents, err := d.Schema().Dump(ctx, withoutMigrationData)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, contents, 0644); err != nil {
		return fmt.Errorf("dump schema: %w", err)
	}
	return nil
}

// LoadSchema reads and executes a SQL schema dump from path.
func (d *DB) LoadSchema(ctx context.Context, path string) error {
	contents, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("load schema: %w", err)
	}
	return d.Schema().Load(ctx, contents)
}
