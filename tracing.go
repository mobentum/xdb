package xdb

import (
	"context"
	"database/sql"
	"strings"

	"github.com/jmoiron/sqlx"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func dbSystem(driver string) string {
	switch driver {
	case "postgres", "pgx":
		return "postgresql"
	case "mysql", "mariadb":
		return "mysql"
	case "sqlite3":
		return "sqlite"
	default:
		return driver
	}
}

func queryOperation(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return ""
	}
	end := strings.IndexAny(q, " \t\r\n")
	if end < 0 {
		end = len(q)
	}
	return strings.ToUpper(q[:end])
}

type tracingExecutor struct {
	inner  queryExecutor
	tracer trace.Tracer
	system string
}

func (e tracingExecutor) start(ctx context.Context, query string) (context.Context, trace.Span) {
	if e.tracer == nil {
		return ctx, nil
	}
	attrs := []attribute.KeyValue{
		attribute.String("db.system.name", e.system),
		attribute.String("db.query.text", query),
	}
	if op := queryOperation(query); op != "" {
		attrs = append(attrs, attribute.String("db.operation.name", op))
	}
	return e.tracer.Start(ctx, "db.query",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attrs...),
	)
}

func finishSpan(span trace.Span, err error) {
	if span == nil {
		return
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}

func (e tracingExecutor) GetContext(ctx context.Context, dest any, query string, args ...any) error {
	ctx, span := e.start(ctx, query)
	err := e.inner.GetContext(ctx, dest, query, args...)
	finishSpan(span, err)
	return err
}

func (e tracingExecutor) SelectContext(ctx context.Context, dest any, query string, args ...any) error {
	ctx, span := e.start(ctx, query)
	err := e.inner.SelectContext(ctx, dest, query, args...)
	finishSpan(span, err)
	return err
}

func (e tracingExecutor) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	ctx, span := e.start(ctx, query)
	res, err := e.inner.ExecContext(ctx, query, args...)
	finishSpan(span, err)
	return res, err
}

func (e tracingExecutor) QueryxContext(ctx context.Context, query string, args ...any) (*sqlx.Rows, error) {
	ctx, span := e.start(ctx, query)
	rows, err := e.inner.QueryxContext(ctx, query, args...)
	finishSpan(span, err)
	return rows, err
}

func (e tracingExecutor) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	ctx, span := e.start(ctx, query)
	stmt, err := e.inner.PrepareContext(ctx, query)
	finishSpan(span, err)
	return stmt, err
}
