package db

import (
	"database/sql"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func emptyDB(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func applied(t *testing.T, conn *sql.DB) []string {
	t.Helper()
	rows, err := conn.Query(`SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		got = append(got, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestConnectAppliesEveryMigrationOnceInWALMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dredge.db")
	want, err := fs.Glob(migrationsFS, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := range want {
		want[i] = strings.TrimPrefix(want[i], "migrations/")
	}

	for range 2 {
		conn, err := Connect(path)
		if err != nil {
			t.Fatal(err)
		}
		var mode string
		if err := conn.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
			t.Fatal(err)
		}
		if mode != "wal" {
			t.Errorf("journal_mode = %q, want wal", mode)
		}
		if got := applied(t, conn); !reflect.DeepEqual(got, want) {
			t.Errorf("applied = %v, want %v", got, want)
		}
		_ = conn.Close()
	}
}

func TestConnectFailsWhenTheDirectoryIsMissing(t *testing.T) {
	conn, err := Connect(filepath.Join(t.TempDir(), "missing", "dredge.db"))
	if err == nil {
		_ = conn.Close()
		t.Fatal("Connect succeeded in a directory that does not exist")
	}
}

func TestConnectFailsWhenItCannotSwitchToWAL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dredge.db")
	if err := os.WriteFile(path, nil, 0o444); err != nil {
		t.Fatal(err)
	}
	conn, err := Connect(path)
	if err == nil {
		_ = conn.Close()
		t.Fatal("Connect succeeded on a read-only file")
	}
	if !strings.HasPrefix(err.Error(), "enable WAL:") {
		t.Errorf("err = %v, want an enable WAL error", err)
	}
}

func TestConnectFailsWhenMigrationsCannotRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "dredge.db")
	conn, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(`CREATE TABLE schema_migrations (id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	conn, err = Connect(path)
	if err == nil {
		_ = conn.Close()
		t.Fatal("Connect succeeded with a schema_migrations table that has no version column")
	}
	if !strings.HasPrefix(err.Error(), "migrate:") {
		t.Errorf("err = %v, want a migrate error", err)
	}
}

func TestMigrateAppliesOnlySQLFilesInNameOrder(t *testing.T) {
	conn := emptyDB(t)
	src := fstest.MapFS{
		"migrations/0002_b.sql":      {Data: []byte(`INSERT INTO a (x) VALUES (2);`)},
		"migrations/0001_a.sql":      {Data: []byte(`CREATE TABLE a (x INTEGER);`)},
		"migrations/README.md":       {Data: []byte(`not sql`)},
		"migrations/nested/0003.sql": {Data: []byte(`not sql either`)},
	}
	if err := migrate(conn, src); err != nil {
		t.Fatal(err)
	}
	if got, want := applied(t, conn), []string{"0001_a.sql", "0002_b.sql"}; !reflect.DeepEqual(got, want) {
		t.Errorf("applied = %v, want %v", got, want)
	}
}

func TestMigrateStopsAtABrokenMigrationAndKeepsTheOnesBefore(t *testing.T) {
	conn := emptyDB(t)
	src := fstest.MapFS{
		"migrations/0001_a.sql":      {Data: []byte(`CREATE TABLE a (x INTEGER);`)},
		"migrations/0002_broken.sql": {Data: []byte(`CREATE TABLE b (x INTEGER); NOT SQL;`)},
		"migrations/0003_c.sql":      {Data: []byte(`CREATE TABLE c (x INTEGER);`)},
	}
	err := migrate(conn, src)
	if err == nil || !strings.Contains(err.Error(), "0002_broken.sql") {
		t.Fatalf("err = %v, want one naming 0002_broken.sql", err)
	}
	if got, want := applied(t, conn), []string{"0001_a.sql"}; !reflect.DeepEqual(got, want) {
		t.Errorf("applied = %v, want %v", got, want)
	}
	var tables int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name IN ('b', 'c')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Errorf("%d tables from the broken migration or after it exist, want 0", tables)
	}
}

func TestMigrateRollsBackWhenTheVersionCannotBeRecorded(t *testing.T) {
	conn := emptyDB(t)
	src := fstest.MapFS{
		"migrations/0001_a.sql": {Data: []byte(`CREATE TABLE a (x INTEGER);
			INSERT INTO schema_migrations (version) VALUES ('0001_a.sql');`)},
	}
	err := migrate(conn, src)
	if err == nil || !strings.Contains(err.Error(), "record version") {
		t.Fatalf("err = %v, want a record version error", err)
	}
	var tables int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'a'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Error("table a survived the rolled back migration")
	}
}

func TestMigrateFailsOnAnUnreadableMigration(t *testing.T) {
	src := fstest.MapFS{
		"migrations/0001_a.sql": {Data: []byte("0001_gone.sql"), Mode: fs.ModeSymlink},
	}
	if err := migrate(emptyDB(t), src); err == nil {
		t.Fatal("migrate succeeded with a migration it could not read")
	}
}

func TestMigrateFailsWithoutAMigrationsDirectory(t *testing.T) {
	if err := migrate(emptyDB(t), fstest.MapFS{}); err == nil {
		t.Fatal("migrate succeeded without a migrations directory")
	}
}

func TestMigrateFailsOnAnUnexpectedVersionsTable(t *testing.T) {
	conn := emptyDB(t)
	if _, err := conn.Exec(`CREATE TABLE schema_migrations (id INTEGER)`); err != nil {
		t.Fatal(err)
	}
	src := fstest.MapFS{"migrations/0001_a.sql": {Data: []byte(`CREATE TABLE a (x INTEGER);`)}}
	if err := migrate(conn, src); err == nil {
		t.Fatal("migrate succeeded with a schema_migrations table that has no version column")
	}
}

func TestMigrateFailsOnAClosedDatabase(t *testing.T) {
	conn := emptyDB(t)
	_ = conn.Close()
	if err := migrate(conn, migrationsFS); err == nil {
		t.Fatal("migrate succeeded on a closed database")
	}
}
