package storetest

import "testing"

func TestDatabasesAreIsolated(t *testing.T) {
	for _, name := range []string{"first", "second"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := New(t)
			var applied int
			if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM goose_db_version WHERE version_id > 0").Scan(&applied); err != nil {
				t.Fatal(err)
			}
			if applied == 0 {
				t.Error("no migrations were applied")
			}
			// Fails with a conflict if both tests share a database.
			if _, err := pool.Exec(t.Context(), "CREATE TABLE same_name (id int PRIMARY KEY)"); err != nil {
				t.Fatal(err)
			}
			if _, err := pool.Exec(t.Context(), "INSERT INTO same_name VALUES (1)"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
