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

func TestSchemaCreateForeignKeys(t *testing.T) {
	tests := []struct {
		name    string
		dialect Dialect
		want    string
	}{
		{
			name:    "postgres",
			dialect: postgresDialect{},
			want:    `FOREIGN KEY ("parent_id") REFERENCES "parents" ("id") ON DELETE CASCADE ON UPDATE NO ACTION`,
		},
		{
			name:    "mysql",
			dialect: mysqlDialect{},
			want:    "FOREIGN KEY (`parent_id`) REFERENCES `parents` (`id`) ON DELETE CASCADE ON UPDATE NO ACTION",
		},
		{
			name:    "sqlite",
			dialect: sqliteDialect{},
			want:    `FOREIGN KEY ("parent_id") REFERENCES "parents" ("id") ON DELETE CASCADE ON UPDATE NO ACTION`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &SchemaBuilder{dialect: tt.dialect}
			stmts, err := s.createStatements("children", func(b *Blueprint) {
				b.ID()
				b.ForeignID("parent_id").Constrained().References("parents", "id").OnDelete("CASCADE").OnUpdate("NO ACTION")
			})
			require.NoError(t, err)
			require.Len(t, stmts, 1)
			assert.Contains(t, stmts[0], tt.want)
		})
	}
}

func TestSchemaForeignKeyValidation(t *testing.T) {
	s := &SchemaBuilder{dialect: postgresDialect{}}

	_, err := s.createStatements("children", func(b *Blueprint) {
		b.ForeignID("parent_id").Constrained()
	})
	assert.Error(t, err)

	_, err = s.createStatements("children", func(b *Blueprint) {
		b.ForeignID("parent_id").Constrained().References("parents")
		b.Foreign("parent_id", "other").References("parents", "id")
	})
	assert.Error(t, err)

	_, err = s.createStatements("children", func(b *Blueprint) {
		b.ForeignID("parent_id").Constrained().References("parents", "id").OnDelete("EXPLODE")
	})
	assert.Error(t, err)
}

func TestSchemaAlterStatements(t *testing.T) {
	tests := []struct {
		name    string
		dialect Dialect
		want    []string
	}{
		{
			name:    "postgres",
			dialect: postgresDialect{},
			want: []string{
				`ALTER TABLE "users" ADD COLUMN "name" VARCHAR(255) NOT NULL`,
				`ALTER TABLE "users" ADD COLUMN "score" INTEGER NOT NULL DEFAULT 0`,
				`ALTER TABLE "users" ADD COLUMN "team_id" BIGINT NOT NULL`,
				`ALTER TABLE "users" RENAME COLUMN "name" TO "full_name"`,
				`ALTER TABLE "users" DROP COLUMN "score"`,
				`ALTER TABLE "users" ADD CONSTRAINT "users_team_id_foreign" FOREIGN KEY ("team_id") REFERENCES "teams" ("id") ON DELETE CASCADE`,
				`DROP INDEX "users_email_index"`,
				`CREATE INDEX "users_full_name_index" ON "users" ("full_name")`,
			},
		},
		{
			name:    "mysql",
			dialect: mysqlDialect{},
			want: []string{
				"ALTER TABLE `users` ADD COLUMN `name` VARCHAR(255) NOT NULL",
				"ALTER TABLE `users` ADD COLUMN `score` INT NOT NULL DEFAULT 0",
				"ALTER TABLE `users` ADD COLUMN `team_id` BIGINT UNSIGNED NOT NULL",
				"ALTER TABLE `users` RENAME COLUMN `name` TO `full_name`",
				"ALTER TABLE `users` DROP COLUMN `score`",
				"ALTER TABLE `users` ADD CONSTRAINT `users_team_id_foreign` FOREIGN KEY (`team_id`) REFERENCES `teams` (`id`) ON DELETE CASCADE",
				"DROP INDEX `users_email_index` ON `users`",
				"CREATE INDEX `users_full_name_index` ON `users` (`full_name`)",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &SchemaBuilder{dialect: tt.dialect}
			stmts, err := s.alterStatements("users", func(b *Blueprint) {
				b.String("name")
				b.Integer("score").Default(0)
				b.RenameColumn("name", "full_name")
				b.DropColumn("score")
				b.ForeignID("team_id").Constrained().References("teams", "id").OnDelete("CASCADE")
				b.DropIndex("users_email_index")
				b.Index("full_name")
			})
			require.NoError(t, err)
			assert.Equal(t, tt.want, stmts)
		})
	}
}

func TestSchemaAlter_SQLiteForeignKeyError(t *testing.T) {
	s := &SchemaBuilder{dialect: sqliteDialect{}}
	_, err := s.alterStatements("users", func(b *Blueprint) {
		b.ForeignID("team_id").Constrained().References("teams", "id")
	})
	assert.Error(t, err)
}

func TestSchemaAlter_NoChanges(t *testing.T) {
	s := &SchemaBuilder{dialect: postgresDialect{}}
	_, err := s.alterStatements("users", func(b *Blueprint) {})
	assert.Error(t, err)
}

func TestSplitSQLStatements(t *testing.T) {
	sql := "CREATE TABLE a (x TEXT DEFAULT 'a;b');\nINSERT INTO a VALUES ('c;d');\n-- trailing"
	stmts := splitSQLStatements(sql)
	assert.Equal(t, []string{
		"CREATE TABLE a (x TEXT DEFAULT 'a;b')",
		"INSERT INTO a VALUES ('c;d')",
		"-- trailing",
	}, stmts)
}

func TestSchemaBlueprintModifierCoverage(t *testing.T) {
	b := &Blueprint{dialect: postgresDialect{}}
	b.TimestampsTZ()
	b.Primary("id", "other")
	b.Unique("id")
	b.Index("id")
	assert.NotEmpty(t, b.columns)
	c := b.Integer("n").Unsigned().Primary().Unique().Index().AutoIncrement().Nullable().UseCurrent().Length(5).Default(1).DefaultExpr("1")
	assert.True(t, c.unsigned)
	assert.True(t, c.primary)
}

func TestSQLDefaultLiteral(t *testing.T) {
	assert.Equal(t, "", sqlDefaultLiteral("postgres", ""))
	assert.Equal(t, "NULL", sqlDefaultLiteral("postgres", "NULL"))
	assert.Equal(t, "TRUE", sqlDefaultLiteral("postgres", "TRUE"))
	assert.Equal(t, "current_timestamp", sqlDefaultLiteral("postgres", "current_timestamp"))
	assert.Equal(t, "nextval('seq'::regclass)", sqlDefaultLiteral("postgres", "nextval('seq'::regclass)"))
	assert.Equal(t, "42", sqlDefaultLiteral("postgres", "42"))
	assert.Equal(t, "-1.5", sqlDefaultLiteral("postgres", "-1.5"))
	assert.Equal(t, "'hello''s'", sqlDefaultLiteral("postgres", "hello's"))
	assert.Equal(t, "'1970-01-01 00:00:00'", sqlDefaultLiteral("postgres", "1970-01-01 00:00:00"))
}
