package xdb

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
)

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
