module github.com/mobentum/xdb/examples/basic

go 1.27

require (
	github.com/golang-migrate/migrate/v4 v4.19.1
	github.com/mobentum/xdb v0.0.0
)

require (
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/jmoiron/sqlx v1.4.0 // indirect
	github.com/mattn/go-sqlite3 v1.14.22 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
)

replace github.com/mobentum/xdb => ../../
