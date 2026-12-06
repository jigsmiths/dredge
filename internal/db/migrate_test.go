package db

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func migratedUpTo(t *testing.T, last string) *sql.DB {
	t.Helper()
	conn, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := conn.Exec(`CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at DATETIME DEFAULT CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	entries, err := migrationsFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		if name > last {
			break
		}
		stmt, err := migrationsFS.ReadFile("migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(string(stmt)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := conn.Exec(`INSERT INTO schema_migrations (version) VALUES (?)`, name); err != nil {
			t.Fatal(err)
		}
	}
	return conn
}

func TestFollowedTypesMoveToTheirOwnTableWithTheUsersKept(t *testing.T) {
	conn := migratedUpTo(t, "0008_expire.sql")
	if _, err := conn.Exec(`INSERT INTO rec_users (navidrome_user, navidrome_password, listenbrainz_user, follow, created_at)
		VALUES ('alice', x'5ea1ed', 'alice-lb', 'weekly-jams' || char(10) || 'daily-jams', 1), ('bob', x'5ea1ed', 'bob-lb', 'weekly-exploration', 2)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(conn, migrationsFS); err != nil {
		t.Fatal(err)
	}
	rows, err := conn.Query(`SELECT u.navidrome_user, u.sealed_navidrome_password, f.patch FROM rec_users u
		JOIN rec_followed_types f ON f.user_id = u.id ORDER BY u.id, f.patch`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var user, patch string
		var sealed []byte
		if err := rows.Scan(&user, &sealed, &patch); err != nil {
			t.Fatal(err)
		}
		if len(sealed) != 3 {
			t.Errorf("%s lost the stored password", user)
		}
		got = append(got, user+" "+patch)
	}
	if want := []string{"alice daily-jams", "alice weekly-jams", "bob weekly-exploration"}; !reflect.DeepEqual(got, want) {
		t.Errorf("followed = %v, want %v", got, want)
	}
}
