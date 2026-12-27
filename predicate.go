package xdb

import (
	"database/sql/driver"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Predicate is a SQL condition fragment that can render itself
// with ? placeholders and bound arguments.
type Predicate interface {
	ToSQL() (string, []any, error)
}

// placeholderFormat replaces ? placeholders with the dialect-specific form.
type placeholderFormat func(string) string

func dollarPlaceholder(sql string) string {
	var buf strings.Builder
	n := 0
	for i := 0; i < len(sql); i++ {
		if sql[i] == '?' {
			n++
			buf.WriteString(fmt.Sprintf("$%d", n))
		} else {
			buf.WriteByte(sql[i])
		}
	}
	return buf.String()
}

func questionPlaceholder(sql string) string { return sql }

// ── Raw expression ────────────────────────────────────────

type exprPred struct {
	sql  string
	args []any
}

func (e exprPred) ToSQL() (string, []any, error) { return e.sql, e.args, nil }

// ── Comparison predicates ─────────────────────────────────

type eqPred struct {
	col string
	val any
}

func (p eqPred) ToSQL() (string, []any, error) {
	if p.val == nil {
		return p.col + " IS NULL", nil, nil
	}
	return p.col + " = ?", []any{p.val}, nil
}

type notEqPred struct {
	col string
	val any
}

func (p notEqPred) ToSQL() (string, []any, error) {
	if p.val == nil {
		return p.col + " IS NOT NULL", nil, nil
	}
	return p.col + " != ?", []any{p.val}, nil
}

type gtPred struct {
	col string
	val any
}

func (p gtPred) ToSQL() (string, []any, error) {
	return p.col + " > ?", []any{p.val}, nil
}

type ltPred struct {
	col string
	val any
}

func (p ltPred) ToSQL() (string, []any, error) {
	return p.col + " < ?", []any{p.val}, nil
}

type gtOrEqPred struct {
	col string
	val any
}

func (p gtOrEqPred) ToSQL() (string, []any, error) {
	return p.col + " >= ?", []any{p.val}, nil
}

type ltOrEqPred struct {
	col string
	val any
}

func (p ltOrEqPred) ToSQL() (string, []any, error) {
	return p.col + " <= ?", []any{p.val}, nil
}

type likePred struct {
	col     string
	pattern string
}

func (p likePred) ToSQL() (string, []any, error) {
	return p.col + " LIKE ?", []any{p.pattern}, nil
}

type iLikePred struct {
	col     string
	pattern string
}

func (p iLikePred) ToSQL() (string, []any, error) {
	return p.col + " ILIKE ?", []any{p.pattern}, nil
}

// ── NULL checks ───────────────────────────────────────────

type isNullPred struct{ col string }

func (p isNullPred) ToSQL() (string, []any, error) {
	return p.col + " IS NULL", nil, nil
}

type isNotNullPred struct{ col string }

func (p isNotNullPred) ToSQL() (string, []any, error) {
	return p.col + " IS NOT NULL", nil, nil
}

// ── IN ────────────────────────────────────────────────────

type inPred struct {
	col  string
	vals []any
}

func (p inPred) ToSQL() (string, []any, error) {
	if len(p.vals) == 0 {
		return "1=0", nil, nil
	}
	placeholders := make([]string, len(p.vals))
	for i := range p.vals {
		placeholders[i] = "?"
	}
	return p.col + " IN (" + strings.Join(placeholders, ", ") + ")", p.vals, nil
}

type notInPred struct {
	col  string
	vals []any
}

func (p notInPred) ToSQL() (string, []any, error) {
	if len(p.vals) == 0 {
		return "1=1", nil, nil
	}
	placeholders := make([]string, len(p.vals))
	for i := range p.vals {
		placeholders[i] = "?"
	}
	return p.col + " NOT IN (" + strings.Join(placeholders, ", ") + ")", p.vals, nil
}

type notLikePred struct {
	col     string
	pattern string
}

func (p notLikePred) ToSQL() (string, []any, error) {
	return p.col + " NOT LIKE ?", []any{p.pattern}, nil
}

type notBetweenPred struct {
	col string
	lo  any
	hi  any
}

func (p notBetweenPred) ToSQL() (string, []any, error) {
	return p.col + " NOT BETWEEN ? AND ?", []any{p.lo, p.hi}, nil
}

type existsPred struct {
	sql  string
	args []any
	not  bool
}

func (p existsPred) ToSQL() (string, []any, error) {
	op := "EXISTS"
	if p.not {
		op = "NOT EXISTS"
	}
	return op + " (" + p.sql + ")", p.args, nil
}

type inSubqueryPred struct {
	col  string
	sql  string
	args []any
	not  bool
}

func (p inSubqueryPred) ToSQL() (string, []any, error) {
	op := " IN ("
	if p.not {
		op = " NOT IN ("
	}
	return p.col + op + p.sql + ")", p.args, nil
}

type columnComparePred struct {
	left  string
	op    string
	right string
}

var columnOperators = map[string]bool{
	"=": true, "!=": true, "<>": true, ">": true, ">=": true, "<": true, "<=": true,
}

func (p columnComparePred) ToSQL() (string, []any, error) {
	if !columnOperators[p.op] {
		return "", nil, fmt.Errorf("invalid column comparison operator %q", p.op)
	}
	return p.left + " " + p.op + " " + p.right, nil, nil
}

// ── AND / OR ──────────────────────────────────────────────

type andPred struct{ preds []Predicate }

func (p andPred) ToSQL() (string, []any, error) {
	if len(p.preds) == 0 {
		return "1=1", nil, nil
	}
	var parts []string
	var args []any
	for _, sub := range p.preds {
		sql, subArgs, err := sub.ToSQL()
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, sql)
		args = append(args, subArgs...)
	}
	if len(parts) == 1 {
		return parts[0], args, nil
	}
	return "(" + strings.Join(parts, " AND ") + ")", args, nil
}

type orPred struct{ preds []Predicate }

func (p orPred) ToSQL() (string, []any, error) {
	if len(p.preds) == 0 {
		return "1=0", nil, nil
	}
	var parts []string
	var args []any
	for _, sub := range p.preds {
		sql, subArgs, err := sub.ToSQL()
		if err != nil {
			return "", nil, err
		}
		parts = append(parts, sql)
		args = append(args, subArgs...)
	}
	if len(parts) == 1 {
		return parts[0], args, nil
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

// ── Between (AND composite) ───────────────────────────────

type betweenPred struct {
	col string
	lo  any
	hi  any
}

func (p betweenPred) ToSQL() (string, []any, error) {
	return p.col + " >= ? AND " + p.col + " <= ?", []any{p.lo, p.hi}, nil
}

// ── Search (OR-composite ILIKE) ───────────────────────────

type searchPred struct {
	term string
	cols []string
}

func (p searchPred) ToSQL() (string, []any, error) {
	if len(p.cols) == 0 {
		return "1=0", nil, nil
	}
	t := "%" + strings.ToLower(p.term) + "%"
	parts := make([]string, len(p.cols))
	for i, c := range p.cols {
		parts[i] = c + " ILIKE ?"
	}
	return "(" + strings.Join(parts, " OR ") + ")", repeated(t, len(p.cols)), nil
}

func repeated(v any, n int) []any {
	if n <= 0 {
		return nil
	}
	a := make([]any, n)
	for i := range a {
		a[i] = v
	}
	return a
}

// ── Cond builder ──────────────────────────────────────────

var Cond = condBuilder{}

type condBuilder struct{}

func (condBuilder) Eq(col string, val any) Predicate     { return eqPred{col: col, val: val} }
func (condBuilder) NotEq(col string, val any) Predicate  { return notEqPred{col: col, val: val} }
func (condBuilder) Gt(col string, val any) Predicate     { return gtPred{col: col, val: val} }
func (condBuilder) Lt(col string, val any) Predicate     { return ltPred{col: col, val: val} }
func (condBuilder) GtOrEq(col string, val any) Predicate { return gtOrEqPred{col: col, val: val} }
func (condBuilder) LtOrEq(col string, val any) Predicate { return ltOrEqPred{col: col, val: val} }
func (condBuilder) Like(col, pattern string) Predicate   { return likePred{col: col, pattern: pattern} }
func (condBuilder) ILike(col, pattern string) Predicate  { return iLikePred{col: col, pattern: pattern} }
func (condBuilder) IsNull(col string) Predicate          { return isNullPred{col: col} }
func (condBuilder) IsNotNull(col string) Predicate       { return isNotNullPred{col: col} }
func (condBuilder) In(col string, vals ...any) Predicate { return inPred{col: col, vals: vals} }

// NotIn matches rows where col is not in vals. Empty vals renders 1=1.
func (condBuilder) NotIn(col string, vals ...any) Predicate { return notInPred{col: col, vals: vals} }

// NotLike matches rows where col does not match pattern.
func (condBuilder) NotLike(col, pattern string) Predicate {
	return notLikePred{col: col, pattern: pattern}
}

// NotBetween matches rows outside the inclusive range [lo, hi].
func (condBuilder) NotBetween(col string, lo, hi any) Predicate {
	return notBetweenPred{col: col, lo: lo, hi: hi}
}

// Column compares two columns using a whitelisted operator.
func (condBuilder) Column(left, op, right string) Predicate {
	return columnComparePred{left: left, op: op, right: right}
}

// Exists matches rows where sub returns at least one row.
func (condBuilder) Exists(sub SelectBuilder) Predicate {
	sql, args := compileSubSelect(sub)
	return existsPred{sql: sql, args: args}
}

// NotExists matches rows where sub returns no rows.
func (condBuilder) NotExists(sub SelectBuilder) Predicate {
	sql, args := compileSubSelect(sub)
	return existsPred{sql: sql, args: args, not: true}
}

// InSubquery matches rows where col is in the values returned by sub.
func (condBuilder) InSubquery(col string, sub SelectBuilder) Predicate {
	sql, args := compileSubSelect(sub)
	return inSubqueryPred{col: col, sql: sql, args: args}
}

// NotInSubquery matches rows where col is not in the values returned by sub.
func (condBuilder) NotInSubquery(col string, sub SelectBuilder) Predicate {
	sql, args := compileSubSelect(sub)
	return inSubqueryPred{col: col, sql: sql, args: args, not: true}
}
func (condBuilder) Raw(sql string, args ...any) Predicate { return exprPred{sql: sql, args: args} }

func (condBuilder) And(preds ...Predicate) Predicate {
	return andPred{preds: preds}
}

func (condBuilder) Or(preds ...Predicate) Predicate {
	return orPred{preds: preds}
}

func (condBuilder) Search(term string, cols ...string) Predicate {
	return searchPred{term: term, cols: cols}
}

func (condBuilder) Between(col string, lo, hi any) Predicate {
	return betweenPred{col: col, lo: lo, hi: hi}
}

// ── JSONB operators ────────────────────────────────────

type jsonContainsPred struct {
	col string
	val any
}

func (p jsonContainsPred) ToSQL() (string, []any, error) {
	return p.col + " @> ?", []any{p.val}, nil
}

type jsonHasKeyPred struct {
	col string
	key string
}

func (p jsonHasKeyPred) ToSQL() (string, []any, error) {
	return "jsonb_exists(" + p.col + ", ?)", []any{p.key}, nil
}

// JsonContains generates col @> ? for JSONB containment checks.
// val should be a JSON string, e.g. `{"status": "active"}`.
func (condBuilder) JsonContains(col string, val any) Predicate {
	return jsonContainsPred{col: col, val: val}
}

// JsonHasKey generates jsonb_exists(col, ?) for JSONB key existence.
func (condBuilder) JsonHasKey(col, key string) Predicate {
	return jsonHasKeyPred{col: col, key: key}
}

// ── Array operators ─────────────────────────────────────

type arrayOverlapsPred struct {
	col  string
	vals []any
}

func (p arrayOverlapsPred) ToSQL() (string, []any, error) {
	ph := make([]string, len(p.vals))
	for i := range p.vals {
		ph[i] = "?"
	}
	return p.col + " && ARRAY[" + strings.Join(ph, ",") + "]", p.vals, nil
}

type arrayContainsPred struct {
	col  string
	vals []any
}

func (p arrayContainsPred) ToSQL() (string, []any, error) {
	ph := make([]string, len(p.vals))
	for i := range p.vals {
		ph[i] = "?"
	}
	return p.col + " @> ARRAY[" + strings.Join(ph, ",") + "]", p.vals, nil
}

// ArrayOverlaps generates col && ARRAY[?, …] to test if arrays share any elements.
func (condBuilder) ArrayOverlaps(col string, vals ...any) Predicate {
	return arrayOverlapsPred{col: col, vals: vals}
}

// ArrayContains generates col @> ARRAY[?, …] to test if an array contains all values.
func (condBuilder) ArrayContains(col string, vals ...any) Predicate {
	return arrayContainsPred{col: col, vals: vals}
}

// jsonPathExpr builds predicates against a JSON path within a JSON column.
type jsonPathExpr struct {
	column string
	path   string
}

// JsonPath starts a predicate on the JSON value at column and path.
// Paths may be written as "user.name", "$.user.name", or "items[0].name".
func (condBuilder) JsonPath(column, path string) jsonPathExpr {
	return jsonPathExpr{column: column, path: path}
}

type sqlErrPred struct{ err error }

func (p sqlErrPred) ToSQL() (string, []any, error) { return "", nil, p.err }

func jsonPathSegments(path string) ([]string, bool) {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil, false
	}
	if strings.HasPrefix(p, "$") {
		p = p[1:]
	}
	var segs []string
	for len(p) > 0 {
		switch p[0] {
		case '.':
			p = p[1:]
			if p == "" {
				return nil, false
			}
			end := 0
			for end < len(p) && p[end] != '.' && p[end] != '[' {
				end++
			}
			if end == 0 {
				return nil, false
			}
			segs = append(segs, p[:end])
			p = p[end:]
		case '[':
			end := strings.IndexByte(p, ']')
			if end < 0 {
				return nil, false
			}
			seg := strings.TrimSpace(p[1:end])
			if len(seg) >= 2 && ((seg[0] == '\'' && seg[len(seg)-1] == '\'') || (seg[0] == '"' && seg[len(seg)-1] == '"')) {
				seg = seg[1 : len(seg)-1]
			}
			if seg == "" {
				return nil, false
			}
			segs = append(segs, seg)
			p = p[end+1:]
		default:
			end := 0
			for end < len(p) && p[end] != '.' && p[end] != '[' {
				end++
			}
			if end == 0 {
				return nil, false
			}
			segs = append(segs, p[:end])
			p = p[end:]
		}
	}
	if len(segs) == 0 {
		return nil, false
	}
	return segs, true
}

func normalizedJSONPath(path string) (string, bool) {
	segs, ok := jsonPathSegments(path)
	if !ok {
		return "", false
	}
	var b strings.Builder
	b.WriteByte('$')
	for _, seg := range segs {
		if isJSONArrayIndex(seg) {
			b.WriteByte('[')
			b.WriteString(seg)
			b.WriteByte(']')
		} else {
			b.WriteByte('.')
			b.WriteString(seg)
		}
	}
	return b.String(), true
}

func isJSONArrayIndex(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func pgJSONPath(segs []string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, seg := range segs {
		if i > 0 {
			b.WriteByte(',')
		}
		simple := seg != ""
		for _, r := range seg {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_') {
				simple = false
				break
			}
		}
		if simple {
			b.WriteString(seg)
		} else {
			b.WriteByte('"')
			b.WriteString(strings.ReplaceAll(seg, `"`, `\"`))
			b.WriteByte('"')
		}
	}
	b.WriteByte('}')
	return b.String()
}

func sqlQuoteString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// JSONText returns a dialect-rewritten SQL expression that extracts the text
// value at path from column, usable in Select, OrderByRaw, or Cond.Raw.
func JSONText(column, path string) string {
	return "xdb_json_text(" + column + ", " + sqlQuoteString(path) + ")"
}

func (e jsonPathExpr) canonical() (string, error) {
	segs, ok := jsonPathSegments(e.path)
	if !ok {
		return "", fmt.Errorf("json path: invalid path %q", e.path)
	}
	canonical, _ := normalizedJSONPath(e.path)
	_ = segs
	return "xdb_json_text(" + e.column + ", " + sqlQuoteString(canonical) + ")", nil
}

func (e jsonPathExpr) predicate(build func(col string) Predicate) Predicate {
	col, err := e.canonical()
	if err != nil {
		return sqlErrPred{err: err}
	}
	return build(col)
}

// Eq matches rows where the JSON path text equals val.
func (e jsonPathExpr) Eq(val any) Predicate {
	return e.predicate(func(col string) Predicate { return eqPred{col: col, val: val} })
}

// NotEq matches rows where the JSON path text differs from val.
func (e jsonPathExpr) NotEq(val any) Predicate {
	return e.predicate(func(col string) Predicate { return notEqPred{col: col, val: val} })
}

// Gt matches rows where the JSON path text is greater than val.
func (e jsonPathExpr) Gt(val any) Predicate {
	return e.predicate(func(col string) Predicate { return gtPred{col: col, val: val} })
}

// GtOrEq matches rows where the JSON path text is greater than or equal to val.
func (e jsonPathExpr) GtOrEq(val any) Predicate {
	return e.predicate(func(col string) Predicate { return gtOrEqPred{col: col, val: val} })
}

// Lt matches rows where the JSON path text is less than val.
func (e jsonPathExpr) Lt(val any) Predicate {
	return e.predicate(func(col string) Predicate { return ltPred{col: col, val: val} })
}

// LtOrEq matches rows where the JSON path text is less than or equal to val.
func (e jsonPathExpr) LtOrEq(val any) Predicate {
	return e.predicate(func(col string) Predicate { return ltOrEqPred{col: col, val: val} })
}

// Like matches rows where the JSON path text matches pattern.
func (e jsonPathExpr) Like(pattern string) Predicate {
	return e.predicate(func(col string) Predicate { return likePred{col: col, pattern: pattern} })
}

// IsNull matches rows where the JSON path does not exist or is JSON null.
func (e jsonPathExpr) IsNull() Predicate {
	return e.predicate(func(col string) Predicate { return isNullPred{col: col} })
}

// IsNotNull matches rows where the JSON path exists and is not JSON null.
func (e jsonPathExpr) IsNotNull() Predicate {
	return e.predicate(func(col string) Predicate { return isNotNullPred{col: col} })
}

// In matches rows where the JSON path text is one of vals.
func (e jsonPathExpr) In(vals ...any) Predicate {
	return e.predicate(func(col string) Predicate { return inPred{col: col, vals: vals} })
}

func findJSONTextCall(sql string, start int) (end, comma int) {
	depth := 1
	comma = -1
	var quote byte
	for i := start; i < len(sql); i++ {
		c := sql[i]
		if quote != 0 {
			if c == quote {
				if c == '\'' && i+1 < len(sql) && sql[i+1] == '\'' {
					i++
					continue
				}
				quote = 0
			}
			continue
		}
		switch c {
		case '\'', '"', '`':
			quote = c
		case '(':
			depth++
		case ',':
			if depth == 1 && comma < 0 {
				comma = i
			}
		case ')':
			depth--
			if depth == 0 {
				return i, comma
			}
		}
	}
	return -1, -1
}

func unquoteSQLString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}

func jsonTextSQL(driver, column, path string) string {
	segs, ok := jsonPathSegments(path)
	if !ok {
		raw := path
		if !strings.HasPrefix(raw, "$") {
			raw = "$." + raw
		}
		segs = []string{strings.TrimPrefix(raw, "$.")}
	}
	normalized := "$"
	for _, seg := range segs {
		if isJSONArrayIndex(seg) {
			normalized += "[" + seg + "]"
		} else {
			normalized += "." + seg
		}
	}
	switch driver {
	case "mysql", "mariadb":
		return "JSON_UNQUOTE(JSON_EXTRACT(" + column + ", " + sqlQuoteString(normalized) + "))"
	case "sqlite3":
		return "json_extract(" + column + ", " + sqlQuoteString(normalized) + ")"
	default:
		return "(" + column + " #>> " + sqlQuoteString(pgJSONPath(segs)) + ")"
	}
}

func rewriteJSONText(sql, driver string) string {
	const marker = "xdb_json_text("
	var out strings.Builder
	pos := 0
	for {
		idx := strings.Index(sql[pos:], marker)
		if idx < 0 {
			out.WriteString(sql[pos:])
			break
		}
		idx += pos
		out.WriteString(sql[pos:idx])
		end, comma := findJSONTextCall(sql, idx+len(marker))
		if end < 0 || comma < 0 {
			out.WriteString(sql[idx:])
			break
		}
		column := strings.TrimSpace(sql[idx+len(marker) : comma])
		path := unquoteSQLString(sql[comma+1 : end])
		out.WriteString(jsonTextSQL(driver, column, path))
		pos = end + 1
	}
	return out.String()
}

// FullText describes a full-text search over one or more columns.
type FullText struct {
	Columns  []string
	Terms    string
	Mode     SearchMode
	Language string
}

// SearchMode controls how full-text search terms are parsed.
type SearchMode int

const (
	NaturalLanguage SearchMode = iota
	Phrase
	WebSearch
	Boolean
	Expanded
)

func searchLanguage(language string) (string, error) {
	if language == "" {
		return "english", nil
	}
	if !validIdentifier(language) {
		return "", fmt.Errorf("xdb: invalid full-text search language %q", language)
	}
	return language, nil
}

func quoteColumnPath(d Dialect, column string) (string, error) {
	return quoteIdentPath(d, column)
}

func tsvectorSQL(d Dialect, language string, columns []string) (string, error) {
	parts := make([]string, len(columns))
	for i, column := range columns {
		q, err := quoteColumnPath(d, column)
		if err != nil {
			return "", err
		}
		parts[i] = "coalesce((" + q + ")::text, '')"
	}
	text := strings.Join(parts, " || ' ' || ")
	return "to_tsvector('" + language + "', " + text + ")", nil
}

func fullTextSQL(driver string, dialect Dialect, search FullText, relevance bool) (string, error) {
	if len(search.Columns) == 0 {
		return "", fmt.Errorf("xdb: full-text search needs at least one column")
	}
	switch driver {
	case "postgres":
		var fn string
		switch search.Mode {
		case NaturalLanguage:
			fn = "plainto_tsquery"
		case Phrase:
			fn = "phraseto_tsquery"
		case WebSearch:
			fn = "websearch_to_tsquery"
		default:
			return "", fmt.Errorf("xdb: full-text mode %d is not supported on PostgreSQL", search.Mode)
		}
		lang, err := searchLanguage(search.Language)
		if err != nil {
			return "", err
		}
		vector, err := tsvectorSQL(dialect, lang, search.Columns)
		if err != nil {
			return "", err
		}
		query := fn + "('" + lang + "', ?)"
		if relevance {
			return "ts_rank(" + vector + ", " + query + ")", nil
		}
		return "(" + vector + ") @@ " + query, nil
	case "mysql", "mariadb":
		var mode string
		switch search.Mode {
		case NaturalLanguage:
			mode = " in natural language mode"
		case Boolean:
			mode = " in boolean mode"
		case Expanded:
			mode = " in natural language mode with query expansion"
		default:
			return "", fmt.Errorf("xdb: full-text mode %d is not supported on MySQL", search.Mode)
		}
		cols, err := quoteIdentList(dialect, search.Columns)
		if err != nil {
			return "", err
		}
		return "match (" + cols + ") against (?" + mode + ")", nil
	default:
		return "", fmt.Errorf("xdb: full-text search runs on PostgreSQL and MySQL/MariaDB, not %s", driver)
	}
}

// WhereFullText adds a full-text search predicate.
func (b SelectBuilder) WhereFullText(search FullText) SelectBuilder {
	sql, err := fullTextSQL(b.ec.driverName, b.ec.dialect, search, false)
	if err != nil {
		b.data = b.data.fail(err)
		return b
	}
	return b.Where(Cond.Raw(sql, search.Terms))
}

// OrderByRelevance orders results by descending full-text relevance score.
func (b SelectBuilder) OrderByRelevance(search FullText) SelectBuilder {
	sql, err := fullTextSQL(b.ec.driverName, b.ec.dialect, search, true)
	if err != nil {
		b.data = b.data.fail(err)
		return b
	}
	return b.OrderByRaw(sql+" DESC", search.Terms)
}

// Vector holds a float32 embedding for a PostgreSQL pgvector column.
type Vector []float32

// Value formats the vector as bracketed text such as [0.1,0.2].
func (v Vector) Value() (driver.Value, error) {
	if v == nil {
		return nil, nil
	}
	var b strings.Builder
	b.WriteByte('[')
	for i, c := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(c), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String(), nil
}

// Scan reads a vector from pgvector text or packed little-endian float32 bytes.
func (v *Vector) Scan(src any) error {
	switch src := src.(type) {
	case nil:
		*v = nil
	case string:
		var out []float32
		if err := json.Unmarshal([]byte(src), &out); err != nil {
			return fmt.Errorf("xdb: %q is not a vector: %w", src, err)
		}
		*v = out
	case []byte:
		if len(src)%4 != 0 {
			return fmt.Errorf("xdb: %d bytes is not a whole number of float32 values", len(src))
		}
		out := make(Vector, len(src)/4)
		for i := range out {
			out[i] = math.Float32frombits(binary.LittleEndian.Uint32(src[i*4:]))
		}
		*v = out
	default:
		return fmt.Errorf("xdb: cannot scan %T as a vector", src)
	}
	return nil
}

func coerceVector(embedding any) (Vector, error) {
	switch v := embedding.(type) {
	case Vector:
		return v, nil
	case *Vector:
		if v == nil {
			return nil, nil
		}
		return *v, nil
	case []float32:
		return Vector(v), nil
	default:
		return nil, fmt.Errorf("xdb: expected Vector or []float32, got %T", embedding)
	}
}

func vectorDistanceSQL(b SelectBuilder, column string, embedding any) (string, Vector, error) {
	if b.ec.driverName != "postgres" {
		return "", nil, fmt.Errorf("xdb: vector helpers run on PostgreSQL with pgvector, not %s", b.ec.driverName)
	}
	vec, err := coerceVector(embedding)
	if err != nil {
		return "", nil, err
	}
	col, err := quoteColumnPath(b.ec.dialect, column)
	if err != nil {
		return "", nil, err
	}
	return "(" + col + " <=> ?::vector)", vec, nil
}

// WhereVectorSimilarTo filters rows whose vector column has cosine similarity at
// least minSimilarity and orders them from most similar to least similar.
func (b SelectBuilder) WhereVectorSimilarTo(column string, embedding any, minSimilarity float64) SelectBuilder {
	sql, vec, err := vectorDistanceSQL(b, column, embedding)
	if err != nil {
		b.data = b.data.fail(err)
		return b
	}
	b = b.Where(Cond.Raw(sql+" <= ?", vec, 1-minSimilarity))
	return b.OrderByRaw(sql, vec)
}

// OrderByVectorDistance orders rows by ascending cosine distance to embedding.
func (b SelectBuilder) OrderByVectorDistance(column string, embedding any) SelectBuilder {
	sql, vec, err := vectorDistanceSQL(b, column, embedding)
	if err != nil {
		b.data = b.data.fail(err)
		return b
	}
	return b.OrderByRaw(sql, vec)
}
