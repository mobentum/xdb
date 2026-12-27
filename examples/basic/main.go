package main

import (
	"context"
	"embed"
	"fmt"
	"log"
	"os"
	"path/filepath"

	_ "github.com/golang-migrate/migrate/v4/database/sqlite3"
	"github.com/mobentum/xdb"
)

//go:embed migrations/*.sql
var migrations embed.FS

type User struct {
	ID    string  `db:"id"`
	Name  string  `db:"name"`
	Age   int     `db:"age"`
	Email *string `db:"email"`
}

func main() {
	ctx := context.Background()

	f := filepath.Join(os.TempDir(), "xdb_example.db")
	defer os.Remove(f)

	db, err := xdb.New(xdb.DBConfig{
		Driver: "sqlite3",
		DSN:    f,
	})
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	// ── Migrations ──────────────────────────────────────

	fmt.Println("==> Running migrations...")
	if err := db.MigrateUp(migrations, "migrations"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("    ok")

	// ── Insert ──────────────────────────────────────────

	fmt.Println("\n==> Inserting users...")
	_, err = db.Insert("users").Columns("id", "name", "age").Values("u1", "Alice", 30).Exec(ctx)
	if err != nil {
		log.Fatal(err)
	}
	_, err = db.Insert("users").Columns("id", "name", "age").Values("u2", "Bob", 25).Exec(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("    2 users inserted")

	// ── Select One ──────────────────────────────────────

	fmt.Println("\n==> SelectOne...")
	var alice User
	err = db.Select("id", "name", "age").From("users").
		Where(xdb.Cond.Eq("id", "u1")).
		One(ctx, &alice)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    %+v\n", alice)

	// ── Select All ──────────────────────────────────────

	fmt.Println("\n==> SelectAll (ordered by age DESC)...")
	var users []User
	err = db.Select("id", "name", "age").From("users").
		OrderBy("age", xdb.DESC).
		All(ctx, &users)
	if err != nil {
		log.Fatal(err)
	}
	for _, u := range users {
		fmt.Printf("    %s — %s (%d)\n", u.ID, u.Name, u.Age)
	}

	// ── Count ───────────────────────────────────────────

	count, err := db.Select("*").From("users").Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("\n    Total users: %d\n", count)

	// ── Exists ──────────────────────────────────────────

	yes, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "u1")).Exists(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    User u1 exists: %t\n", yes)

	// ── Migration #2: add email column ──────────────────

	fmt.Println("\n==> Running migration 2 (add email)...")
	if err := db.MigrateUp(migrations, "migrations"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("    ok")

	// ── Update ──────────────────────────────────────────

	fmt.Println("\n==> Updating user email...")
	_, err = db.Update("users").
		Set("email", "alice@example.com").
		Where(xdb.Cond.Eq("id", "u1")).
		Exec(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("    ok")

	// ── Select with new column ──────────────────────────

	var updated User
	err = db.Select("id", "name", "age", "email").From("users").
		Where(xdb.Cond.Eq("id", "u1")).
		One(ctx, &updated)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    %+v\n", updated)

	// ── Upsert (typed conflict helper) ──────────────────

	fmt.Println("\n==> Upserting user u2...")
	_, err = db.Insert("users").Columns("id", "name", "age", "email").
		Values("u2", "Bob Upserted", 26, "bob@example.com").
		OnConflictDoUpdate([]string{"id"}).
		Exec(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("    ok")

	// ── UpdateOrInsert ──────────────────────────────────

	fmt.Println("\n==> UpdateOrInsert user u3...")
	err = db.UpdateOrInsert(ctx,
		"users",
		map[string]any{"email": "cara@example.com"},
		map[string]any{"id": "u3", "name": "Cara", "age": 22},
	)
	if err != nil {
		log.Fatal(err)
	}
	err = db.UpdateOrInsert(ctx,
		"users",
		map[string]any{"email": "cara@example.com"},
		map[string]any{"name": "Cara Updated"},
	)
	if err != nil {
		log.Fatal(err)
	}
	var cara User
	err = db.Select("id", "name", "age", "email").From("users").
		Where(xdb.Cond.Eq("id", "u3")).
		One(ctx, &cara)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    %+v\n", cara)

	// ── Increment / Decrement ───────────────────────────

	fmt.Println("\n==> Increment / Decrement age...")
	_, err = db.Update("users").Increment("age", 1).Where(xdb.Cond.Eq("id", "u1")).Exec(ctx)
	if err != nil {
		log.Fatal(err)
	}
	_, err = db.Update("users").Decrement("age", 1).Where(xdb.Cond.Eq("id", "u1")).Exec(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("    ok")

	// ── Value / Pluck ───────────────────────────────────

	fmt.Println("\n==> Value and Pluck...")
	aliceName, err := xdb.Value[string](ctx,
		db.Select().From("users").Where(xdb.Cond.Eq("id", "u1")), "name")
	if err != nil {
		log.Fatal(err)
	}
	names, err := xdb.Pluck[string](ctx,
		db.Select().From("users").OrderBy("name", xdb.ASC), "name")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    u1 name: %s; all names: %v\n", aliceName, names)

	first, err := xdb.First[User](ctx, db.Select().From("users").OrderBy("id", xdb.ASC))
	if err != nil {
		log.Fatal(err)
	}
	found, err := xdb.FindBy[User](ctx, db.Select().From("users"), "email", "cara@example.com")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    first: %s; found by email: %s\n", first.Name, found.Name)

	// ── Chunk / Lazy ────────────────────────────────────

	fmt.Println("\n==> Chunked and lazy iteration...")
	for rows, err := range xdb.Chunk[User](ctx,
		db.Select("id", "name", "age").From("users").OrderBy("id", xdb.ASC), 2) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("    chunk of %d: %v\n", len(rows), namesOf(rows))
	}
	for u, err := range xdb.Lazy[User](ctx,
		db.Select("id", "name", "age").From("users").OrderBy("id", xdb.ASC), 2) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("    lazy user: %s\n", u.Name)
	}

	fmt.Println("\n==> Keyset chunking with ChunkByID and LazyByID...")
	for rows, err := range xdb.ChunkByID[User](ctx,
		db.Select("id", "name", "age").From("users"), 2, "id") {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("    keyset chunk of %d: %v\n", len(rows), namesOf(rows))
	}
	for u, err := range xdb.LazyByID[User](ctx,
		db.Select("id", "name", "age").From("users"), 2, "id") {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("    lazy-by-id user: %s\n", u.Name)
	}

	// ── Transaction ─────────────────────────────────────

	fmt.Println("\n==> Transaction (insert + rollback)...")
	err = db.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("users").Columns("id", "name", "age").
			Values("tx1", "Charlie", 35).
			Exec(ctx)
		if err != nil {
			return err
		}
		return fmt.Errorf("force rollback")
	})
	fmt.Printf("    Expected error: %v\n", err)

	// Verify rollback
	charlieCount, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "tx1")).Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    Charlie visible after rollback: %d (expected 0)\n", charlieCount)

	fmt.Println("\n==> Nested transaction (savepoint rollback)...")
	err = db.Tx(ctx, func(tx *xdb.TxDB) error {
		_, err := tx.Insert("users").Columns("id", "name", "age").
			Values("sp1", "Outer", 31).
			Exec(ctx)
		if err != nil {
			return err
		}
		innerErr := tx.Tx(ctx, func(inner *xdb.TxDB) error {
			_, err := inner.Insert("users").Columns("id", "name", "age").
				Values("sp2", "Inner Rolled Back", 29).
				Exec(ctx)
			if err != nil {
				return err
			}
			return fmt.Errorf("roll back inner savepoint")
		})
		fmt.Printf("    Inner error: %v\n", innerErr)
		_, err = tx.Insert("users").Columns("id", "name", "age").
			Values("sp3", "Outer After", 27).
			Exec(ctx)
		return err
	})
	if err != nil {
		log.Fatal(err)
	}
	sp1Count, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "sp1")).Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	sp2Count, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "sp2")).Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	sp3Count, err := db.Select("1").From("users").Where(xdb.Cond.Eq("id", "sp3")).Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    Visible after commit: sp1=%d sp2=%d sp3=%d (expected 1 0 1)\n", sp1Count, sp2Count, sp3Count)

	// ── Pagination ──────────────────────────────────────

	fmt.Println("\n==> Pagination (page 1, size 2)...")
	pageResult, err := xdb.Paginate[User](ctx,
		db.Select("id", "name", "age").From("users").OrderBy("name", xdb.ASC),
		xdb.Page{Number: 1, Size: 2},
	)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    Page: %d, PageSize: %d, Total: %d, TotalPages: %d\n",
		pageResult.Page, pageResult.PageSize, pageResult.Total, pageResult.TotalPages)
	for _, u := range pageResult.Items {
		fmt.Printf("    %s — %s (%d)\n", u.ID, u.Name, u.Age)
	}

	// ── Cursor pagination ───────────────────────────────

	fmt.Println("\n==> Cursor pagination (size 2)...")
	cursor := ""
	for {
		page, err := xdb.CursorPaginate[User](ctx,
			db.Select("id", "name", "age").From("users"),
			xdb.CursorOrder{Column: "id", Dir: xdb.ASC},
			2,
			cursor,
		)
		if err != nil {
			log.Fatal(err)
		}
		for _, u := range page.Items {
			fmt.Printf("    %s — %s (%d)\n", u.ID, u.Name, u.Age)
		}
		if !page.HasMore {
			break
		}
		cursor = page.NextCursor
	}

	// ── Streaming (Each) ────────────────────────────────

	fmt.Println("\n==> Streaming all users via Each...")
	err = db.Select("id", "name", "age").From("users").OrderBy("name", xdb.ASC).
		Each(ctx, func(rows *xdb.Rows) error {
			var u User
			if err := rows.StructScan(&u); err != nil {
				return err
			}
			fmt.Printf("    %s — %s (%d)\n", u.ID, u.Name, u.Age)
			return nil
		})
	if err != nil {
		log.Fatal(err)
	}

	// ── Raw queries ─────────────────────────────────────

	fmt.Println("\n==> Raw query...")
	var total int
	err = db.RawOne(ctx, &total, "SELECT COUNT(*) FROM users")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    Total users (raw): %d\n", total)

	// ── Truncate ────────────────────────────────────────

	fmt.Println("\n==> Truncating users...")
	if err := db.Truncate(ctx, "users"); err != nil {
		log.Fatal(err)
	}
	afterTruncate, err := db.Select("1").From("users").Count(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("    Users after truncate: %d (expected 0)\n", afterTruncate)

	// ── Tear down: roll back all migrations ─────────────

	fmt.Println("\n==> Rolling back migrations...")
	if err := db.MigrateDown(migrations, "migrations"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("    ok")
}

func namesOf(users []User) []string {
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.Name
	}
	return names
}
