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
