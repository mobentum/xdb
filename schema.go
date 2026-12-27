package xdb

import (
	"context"
	"fmt"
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
