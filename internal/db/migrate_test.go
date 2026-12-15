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
		apply(t, conn, name)
	}
	return conn
}

func apply(t *testing.T, conn *sql.DB, name string) {
	t.Helper()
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

func column(t *testing.T, conn *sql.DB, query string) []string {
	t.Helper()
	rows, err := conn.Query(query)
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
	return got
}

func TestOnlyWeeklyDiscoveryIsFollowedAfterTheListenBrainzTypesGo(t *testing.T) {
	conn := migratedUpTo(t, "0012_job_settings.sql")
	if _, err := conn.Exec(`
		INSERT INTO rec_users (id, navidrome_user, sealed_navidrome_password, listenbrainz_user, created_at)
			VALUES (1, 'alice', x'5ea1ed', 'alice-lb', 1), (2, 'bob', x'5ea1ed', 'bob-lb', 2);
		INSERT INTO rec_followed_types (user_id, patch)
			VALUES (1, 'weekly-jams'), (1, 'daily-jams'), (2, 'weekly-exploration'), (2, 'weekly-discovery');
		INSERT INTO rec_playlists (user_id, patch, playlist_url, navidrome_id, found_at)
			VALUES (1, 'weekly-jams', 'https://listenbrainz.org/playlist/a', 'nd-1', 1),
				(2, 'weekly-exploration', 'https://listenbrainz.org/playlist/b', 'nd-2', 1), (2, 'weekly-discovery', 'dredge:mix/1', 'nd-3', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(conn, migrationsFS); err != nil {
		t.Fatal(err)
	}
	followed := column(t, conn, `SELECT u.navidrome_user || ' ' || f.patch FROM rec_users u
		JOIN rec_followed_types f ON f.user_id = u.id ORDER BY u.id, f.patch`)
	if want := []string{"alice weekly-discovery", "bob weekly-discovery"}; !reflect.DeepEqual(followed, want) {
		t.Errorf("followed = %v, want %v", followed, want)
	}
	playlists := column(t, conn, `SELECT user_id || ' ' || patch || ' ' || navidrome_id FROM rec_playlists ORDER BY user_id, patch`)
	if want := []string{"2 weekly-discovery nd-3"}; !reflect.DeepEqual(playlists, want) {
		t.Errorf("playlists = %v, want %v", playlists, want)
	}
}

func TestParkedWantedTracksAreMarkedAsNeedingASession(t *testing.T) {
	conn := migratedUpTo(t, "0014_wanted_lossy_path.sql")
	if _, err := conn.Exec(`
		INSERT INTO wanted (key, title, reason, lossy_in_catalogue, added_at) VALUES
			('a', 'Parked', 'search: monochrome: search: HTTP 404', 1, 1),
			('b', 'AAC', 'lossy only', 1, 1),
			('c', 'Missing', 'no candidate', 0, 1)`); err != nil {
		t.Fatal(err)
	}
	if err := migrate(conn, migrationsFS); err != nil {
		t.Fatal(err)
	}
	got := column(t, conn, `SELECT title || ' ' || catalogue FROM wanted ORDER BY title`)
	if want := []string{"AAC lossy", "Missing missing", "Parked needs_session"}; !reflect.DeepEqual(got, want) {
		t.Errorf("catalogue = %v, want %v", got, want)
	}
}

func TestFollowedTypesMoveToTheirOwnTableWithTheUsersKept(t *testing.T) {
	conn := migratedUpTo(t, "0008_expire.sql")
	if _, err := conn.Exec(`INSERT INTO rec_users (navidrome_user, navidrome_password, listenbrainz_user, follow, created_at)
		VALUES ('alice', x'5ea1ed', 'alice-lb', 'weekly-jams' || char(10) || 'daily-jams', 1), ('bob', x'5ea1ed', 'bob-lb', 'weekly-exploration', 2)`); err != nil {
		t.Fatal(err)
	}
	apply(t, conn, "0009_column_names.sql")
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
