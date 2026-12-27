.PHONY: all build vet test test-verbose test-integration test-realdb test-realdb-mysql test-realdb-mariadb docker-up docker-down verify coverage clean

GO ?= go

all: vet test

build:
	$(GO) build ./...

vet:
	$(GO) vet ./...

test:
	$(GO) test ./... -count=1 -tags=integration

test-verbose:
	$(GO) test ./... -v -count=1 -tags=integration

# sqlmock-based integration tests (no real DB needed, build tag: integration)
# Run from root — db_integration_test.go has the integration build tag.
test-integration:
	$(GO) test -count=1 -tags=integration -v -run Integration

# real database tests — set XDB_TEST_DRIVER=sqlite3 (default), postgres, or mysql
test-realdb:
	$(GO) test ./tests/ -count=1 -tags=realdb -v

# MySQL realdb tests against the docker-compose mysql service.
# multiStatements=true is required by the golang-migrate MySQL driver.
test-realdb-mysql:
	XDB_TEST_DRIVER=mysql XDB_TEST_DSN="xdb:xdb@tcp(127.0.0.1:3306)/xdb_test?parseTime=true&multiStatements=true" $(GO) test ./tests/ -count=1 -tags=realdb -v

# MariaDB realdb tests against the docker-compose mariadb service (port 3307).
test-realdb-mariadb:
	XDB_TEST_DRIVER=mariadb XDB_TEST_DSN="xdb:xdb@tcp(127.0.0.1:3307)/xdb_test?parseTime=true&multiStatements=true" $(GO) test ./tests/ -count=1 -tags=realdb -v

verify:
	$(GO) test ./... -count=1 -tags=integration -v

coverage:
	$(GO) test ./... -coverprofile=coverage.out -tags=integration
	$(GO) tool cover -html=coverage.out

# Docker Compose helpers for PostgreSQL and MySQL (compose file in tests/)
docker-up:
	docker compose -f tests/docker-compose.yml up -d --wait

docker-down:
	docker compose -f tests/docker-compose.yml down

release:
	goreleaser release --clean

clean:
	rm -f coverage.out
