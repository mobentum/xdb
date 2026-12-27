package xdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMigrationURL_Postgres(t *testing.T) {
	d := &DB{dialect: postgresDialect{}, dsn: "postgres://user:pass@localhost:5432/db?sslmode=disable"}
	assert.Equal(t, "postgres://user:pass@localhost:5432/db?sslmode=disable", d.migrationURL(MigrateOptions{}))
}

func TestMigrationURL_SQLite(t *testing.T) {
	d := &DB{dialect: sqliteDialect{}, dsn: "/tmp/xdb_test.db"}
	url := d.migrationURL(MigrateOptions{})
	// "sqlite3:///" plus the absolute path (already absolute here).
	assert.Equal(t, "sqlite3:////tmp/xdb_test.db", url)
}

func TestMigrationURL_MySQL(t *testing.T) {
	d := &DB{dialect: mysqlDialect{}, dsn: "xdb:xdb@tcp(127.0.0.1:3306)/xdb_test?parseTime=true&multiStatements=true"}
	url := d.migrationURL(MigrateOptions{})
	assert.Equal(t, "mysql://xdb:xdb@tcp(127.0.0.1:3306)/xdb_test?parseTime=true&multiStatements=true", url)
}

func TestMigrationURL_CustomTable(t *testing.T) {
	d := &DB{dialect: mysqlDialect{}, dsn: "xdb:xdb@tcp(127.0.0.1:3306)/xdb_test"}
	url := d.migrationURL(MigrateOptions{Table: "my_migrations"})
	assert.Equal(t, "mysql://xdb:xdb@tcp(127.0.0.1:3306)/xdb_test?x-migrations-table=my_migrations", url)
}

func TestMigrationURL_CustomTable_AppendsQuery(t *testing.T) {
	d := &DB{dialect: mysqlDialect{}, dsn: "xdb:xdb@tcp(127.0.0.1:3306)/xdb_test?parseTime=true"}
	url := d.migrationURL(MigrateOptions{Table: "my_migrations"})
	assert.Equal(t, "mysql://xdb:xdb@tcp(127.0.0.1:3306)/xdb_test?parseTime=true&x-migrations-table=my_migrations", url)
}

func TestMigrationURL_CustomTable_URLEncoded(t *testing.T) {
	d := &DB{dialect: postgresDialect{}, dsn: "postgres://user:pass@localhost:5432/db?sslmode=disable"}
	url := d.migrationURL(MigrateOptions{Table: "app migrations"})
	require.Contains(t, url, "x-migrations-table=app+migrations")
}
