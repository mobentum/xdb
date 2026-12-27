package xdb

import (
	"fmt"
	"strings"
)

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
