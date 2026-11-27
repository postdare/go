package db

import (
	"strings"
	"testing"
)

// The DSN is where the SQLite concurrency guarantee is bought, so its shape
// belongs under test rather than only in a comment.
//
// _txlock=immediate is the load-bearing part: without it SQLite begins a
// deferred transaction, two writers can read the same board counter, and the
// second one to upgrade to a write is refused with SQLITE_BUSY instead of
// being waited on. The rest are the pragmas the DSN has always carried.
func TestSQLiteDSNCarriesThePragmasAndImmediateTransactions(t *testing.T) {
	dsn := SQLiteDSN("/data/postdare-go/postdare.db")

	for _, want := range []string{
		"_pragma=journal_mode(WAL)",
		"_pragma=busy_timeout(5000)",
		"_pragma=foreign_keys(1)",
		"_txlock=immediate",
	} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("expected the DSN to carry %q, got %q", want, dsn)
		}
	}
	if !strings.HasPrefix(dsn, "/data/postdare-go/postdare.db?") {
		t.Fatalf("expected the DSN to keep the path as its prefix, got %q", dsn)
	}
}

// A path that already carries a query string must not get a second question
// mark: the extra parameters would then be part of the path, not the query.
func TestSQLiteDSNAppendsToAPathThatAlreadyHasAQuery(t *testing.T) {
	dsn := SQLiteDSN("file:postdare.db?mode=rwc")
	if strings.Count(dsn, "?") != 1 {
		t.Fatalf("expected exactly one question mark, got %q", dsn)
	}
	if !strings.Contains(dsn, "mode=rwc") {
		t.Fatalf("expected the existing query to be preserved, got %q", dsn)
	}
	if !strings.Contains(dsn, "&_txlock=immediate") {
		t.Fatalf("expected the immediate transaction mode to be appended, got %q", dsn)
	}
}
