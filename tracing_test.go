package xdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDBSystemAndQueryOperation(t *testing.T) {
	assert.Equal(t, "postgresql", dbSystem("postgres"))
	assert.Equal(t, "postgresql", dbSystem("pgx"))
	assert.Equal(t, "mysql", dbSystem("mysql"))
	assert.Equal(t, "mysql", dbSystem("mariadb"))
	assert.Equal(t, "sqlite", dbSystem("sqlite3"))
	assert.Equal(t, "SELECT", queryOperation("  select * from users"))
	assert.Equal(t, "INSERT", queryOperation("INSERT INTO t VALUES (1)"))
	assert.Equal(t, "", queryOperation("   "))
}
