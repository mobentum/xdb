package xdb

import (
	"fmt"
	"strings"
)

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
