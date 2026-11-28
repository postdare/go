package board

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/app/attachment"
	"github.com/hellodeveye/postdare-go/internal/db"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// concurrentIssueWriters is how many writers hit the same board at the same
// moment. Eight is enough to overlap every one of them on the board row.
const concurrentIssueWriters = 8

// heavyIssueWriters is the same scenario under heavier contention. Eight
// writers is enough to expose the bug; thirty-two is enough to show the
// queue holds when the board is busier than the bug report ever saw.
const heavyIssueWriters = 32

// newConcurrentBoardService opens a file-backed SQLite database on the DSN a
// SQLite deployment actually runs with.
//
// The DSN comes from internal/db.SQLiteDSN -- the very function that builds
// the production connection string -- so the test cannot drift away from what
// production does. An earlier version of this test carried its own copy of
// the DSN string, which meant a change to production's DSN could silently
// leave the test exercising something the server never uses.
//
// A file, not :memory:, because the writers have to share one database across
// separate connections to contend at all.
func newConcurrentBoardService(t *testing.T) *boardFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "postdare-go-concurrency.db")
	database, err := gorm.Open(sqlite.Open(db.SQLiteDSN(path)), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Board{}, &model.Issue{}, &model.User{}, &model.Attachment{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.DataDir = t.TempDir()
	hub := sse.NewHub()
	logger := zap.NewNop()
	// The application layer borrows the attachment bookkeeping from the
	// attachment application layer, exactly as the server wires it.
	attachments := attachment.New(database, cfg, logger)
	return &boardFixture{BoardService: New(database, hub, logger, attachments), Attachments: attachments}
}

// createIssuesConcurrently starts n writers that all call CreateIssue on the
// same board at the same moment, and returns what each of them was given.
func createIssuesConcurrently(t *testing.T, svc *boardFixture, boardID uint64, n int) ([]uint64, []error) {
	t.Helper()
	numbers := make([]uint64, n)
	errs := make([]error, n)
	ready := &sync.WaitGroup{}
	ready.Add(n)
	start := make(chan struct{})
	done := &sync.WaitGroup{}
	done.Add(n)
	for i := 0; i < n; i++ {
		go func(i int) {
			defer done.Done()
			ready.Done()
			<-start
			issue := model.Issue{Title: fmt.Sprintf("issue %d", i)}
			errs[i] = svc.CreateIssue(context.Background(), boardID, &issue)
			numbers[i] = issue.Number
		}(i)
	}
	// Every writer waits on the same start, so none of them is scheduled
	// ahead of the others and the contention is real.
	ready.Wait()
	close(start)
	done.Wait()
	return numbers, errs
}

// assertDistinctNumbers checks the numbering invariant: no two issues may
// claim the same number on one board.
func assertDistinctNumbers(t *testing.T, numbers []uint64) {
	t.Helper()
	seen := make(map[uint64]int, len(numbers))
	for _, number := range numbers {
		seen[number]++
	}
	for number, count := range seen {
		if count > 1 {
			t.Fatalf("number %d was handed out %d times", number, count)
		}
	}
}

// The numbering invariant: two issues created at the same moment on the same
// board must not claim the same number, and the board's counter must end up
// exactly at the number of issues that were created.
//
// This is the regression guard for the row lock in CreateIssue. If the lock
// or the counter ever stops working, two issues end up with the same
// identifier -- ENG-42 and ENG-42 -- and that is the kind of bug that only
// shows up on a busy board.
//
// It also guards the other half of the promise: every writer gets through.
// SQLite has no row-level lock, so the FOR UPDATE clause CreateIssue uses to
// protect the board row is dropped by the SQLite dialect and never reaches
// the database. The only thing standing between two writers and the same
// counter is the transaction mode, which is why the production DSN carries
// _txlock=immediate: an immediate transaction takes the write lock up front,
// so the writers queue instead of failing.
func TestConcurrentCreateIssueKeepsNumbersUnique(t *testing.T) {
	svc := newConcurrentBoardService(t)
	board := newBoard(t, svc, "ENG")

	numbers, errs := createIssuesConcurrently(t, svc, board.ID, concurrentIssueWriters)

	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d failed to create an issue: %v", i, err)
		}
	}

	assertDistinctNumbers(t, numbers)
	if len(numbers) != concurrentIssueWriters {
		t.Fatalf("expected %d numbers, got %d", concurrentIssueWriters, len(numbers))
	}

	var seq uint64
	if err := svc.DB.Model(&model.Board{}).Where("id = ?", board.ID).Select("issue_seq").Scan(&seq).Error; err != nil {
		t.Fatal(err)
	}
	if seq != uint64(concurrentIssueWriters) {
		t.Fatalf("expected the board counter to be %d, got %d", concurrentIssueWriters, seq)
	}

	var rows int64
	if err := svc.DB.Model(&model.Issue{}).Where("board_id = ?", board.ID).Count(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if rows != int64(concurrentIssueWriters) {
		t.Fatalf("expected %d issue rows, got %d", concurrentIssueWriters, rows)
	}
}

// The same scenario under heavier contention.
//
// Eight writers is enough to reproduce the bug; thirty-two shows the queue
// holds when the board is busier than the bug report ever saw. The assertion
// is the same one that matters to the user: every writer gets an issue, no
// two of them claim the same number, and the board counter lands exactly on
// the number of issues written.
func TestConcurrentCreateIssueUnderHeavyContention(t *testing.T) {
	svc := newConcurrentBoardService(t)
	board := newBoard(t, svc, "ENG")

	numbers, errs := createIssuesConcurrently(t, svc, board.ID, heavyIssueWriters)

	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d failed to create an issue: %v", i, err)
		}
	}

	assertDistinctNumbers(t, numbers)
	if len(numbers) != heavyIssueWriters {
		t.Fatalf("expected %d numbers, got %d", heavyIssueWriters, len(numbers))
	}

	var seq uint64
	if err := svc.DB.Model(&model.Board{}).Where("id = ?", board.ID).Select("issue_seq").Scan(&seq).Error; err != nil {
		t.Fatal(err)
	}
	if seq != uint64(heavyIssueWriters) {
		t.Fatalf("expected the board counter to be %d, got %d", heavyIssueWriters, seq)
	}

	var rows int64
	if err := svc.DB.Model(&model.Issue{}).Where("board_id = ?", board.ID).Count(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if rows != int64(heavyIssueWriters) {
		t.Fatalf("expected %d issue rows, got %d", heavyIssueWriters, rows)
	}
}
