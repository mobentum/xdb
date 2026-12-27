package xdb

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSchemaCreateStatements_Postgres(t *testing.T) {
	s := &SchemaBuilder{dialect: postgresDialect{}}
	stmts, err := s.createStatements("users", func(b *Blueprint) {
		b.ID()
		b.String("email").Unique().Index()
		b.String("name").Nullable()
		b.Boolean("active").Default(true)
		b.Timestamps()
		b.Unique("name", "email")
	})
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	assert.Equal(t, `CREATE TABLE "users" ("id" BIGSERIAL PRIMARY KEY, "email" VARCHAR(255) NOT NULL UNIQUE, "name" VARCHAR(255) NULL, "active" BOOLEAN NOT NULL DEFAULT TRUE, "created_at" TIMESTAMP NULL, "updated_at" TIMESTAMP NULL, UNIQUE ("name", "email"))`, stmts[0])
	assert.Equal(t, `CREATE INDEX "users_email_index" ON "users" ("email")`, stmts[1])
}

func TestSchemaCreateStatements_MySQL(t *testing.T) {
	s := &SchemaBuilder{dialect: mysqlDialect{}}
	stmts, err := s.createStatements("users", func(b *Blueprint) {
		b.ID()
		b.String("email").Unique().Index()
		b.String("name").Nullable()
		b.Boolean("active").Default(true)
		b.Timestamps()
		b.Unique("name", "email")
	})
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	assert.Equal(t, "CREATE TABLE `users` (`id` BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY, `email` VARCHAR(255) NOT NULL UNIQUE, `name` VARCHAR(255) NULL, `active` TINYINT(1) NOT NULL DEFAULT TRUE, `created_at` TIMESTAMP NULL, `updated_at` TIMESTAMP NULL, UNIQUE (`name`, `email`))", stmts[0])
	assert.Equal(t, "CREATE INDEX `users_email_index` ON `users` (`email`)", stmts[1])
}

func TestSchemaCreateStatements_SQLite(t *testing.T) {
	s := &SchemaBuilder{dialect: sqliteDialect{}}
	stmts, err := s.createStatements("users", func(b *Blueprint) {
		b.ID()
		b.String("email").Unique().Index()
		b.String("name").Nullable()
		b.Boolean("active").Default(true)
		b.Timestamps()
		b.Unique("name", "email")
	})
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	assert.Equal(t, `CREATE TABLE "users" ("id" INTEGER PRIMARY KEY AUTOINCREMENT, "email" VARCHAR(255) NOT NULL UNIQUE, "name" VARCHAR(255) NULL, "active" INTEGER NOT NULL DEFAULT TRUE, "created_at" DATETIME NULL, "updated_at" DATETIME NULL, UNIQUE ("name", "email"))`, stmts[0])
	assert.Equal(t, `CREATE INDEX "users_email_index" ON "users" ("email")`, stmts[1])
}

func TestSchemaCreateStatements_TypesAndModifiers(t *testing.T) {
	s := &SchemaBuilder{dialect: postgresDialect{}}
	stmts, err := s.createStatements("all_types", func(b *Blueprint) {
		b.Increments("small_id")
		b.Integer("i")
		b.BigInteger("bi")
		b.SmallInteger("si")
		b.TinyInteger("ti")
		b.Boolean("flag").Default(false)
		b.Char("code").Length(10).Default("x'y")
		b.Text("body")
		b.MediumText("medium")
		b.LongText("long")
		b.Decimal("price", 10, 2).Default(0)
		b.Float("f")
		b.Double("d")
		b.Date("day")
		b.DateTime("dt")
		b.Timestamp("ts").UseCurrent()
		b.TimestampTZ("tstz")
		b.Time("tm")
		b.JSON("doc")
		b.JSONB("docb")
		b.UUID("uid")
		b.Binary("bin")
		b.String("expr").DefaultExpr("now()")
		b.SoftDeletes()
		b.RememberToken()
		b.Primary("i", "bi")
		b.Index("i", "bi")
	})
	require.NoError(t, err)
	require.Len(t, stmts, 2)
	assert.Contains(t, stmts[0], `"small_id" SERIAL PRIMARY KEY`)
	assert.Contains(t, stmts[0], `"flag" BOOLEAN NOT NULL DEFAULT FALSE`)
	assert.Contains(t, stmts[0], `"code" CHAR(10) NOT NULL DEFAULT 'x''y'`)
	assert.Contains(t, stmts[0], `"price" NUMERIC(10, 2) NOT NULL DEFAULT 0`)
	assert.Contains(t, stmts[0], `"ts" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP`)
	assert.Contains(t, stmts[0], `"expr" VARCHAR(255) NOT NULL DEFAULT now()`)
	assert.Contains(t, stmts[0], `"remember_token" VARCHAR(100) NULL`)
	assert.Contains(t, stmts[0], `PRIMARY KEY ("i", "bi")`)
	assert.Equal(t, `CREATE INDEX "all_types_i_bi_index" ON "all_types" ("i", "bi")`, stmts[1])
}

func TestSchemaCreateStatements_Errors(t *testing.T) {
	s := &SchemaBuilder{dialect: postgresDialect{}}

	_, err := s.createStatements("", func(b *Blueprint) { b.ID() })
	assert.Error(t, err)

	_, err = s.createStatements("bad-name", func(b *Blueprint) { b.ID() })
	assert.Error(t, err)

	_, err = s.createStatements("users", func(b *Blueprint) {})
	assert.Error(t, err)

	_, err = s.createStatements("users", func(b *Blueprint) { b.String("name").AutoIncrement() })
	assert.Error(t, err)

	_, err = s.createStatements("users", func(b *Blueprint) { b.ID(); b.Index() })
	assert.Error(t, err)
}
