package board

import (
	"context"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// TestDeleteBoardRefusesWhileIssuesRemain checks that a board holding work is
// not deleted out from under it.
func TestDeleteBoardRefusesWhileIssuesRemain(t *testing.T) {
	svc := newBoardService(t)
	board := newBoard(t, svc, "ENG")
	issue := model.Issue{BoardID: board.ID, Number: 1, Title: "x", Status: model.IssueTodo, Position: "a"}
	if err := svc.DB.Create(&issue).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.DeleteBoard(context.Background(), board.ID); err != ErrBoardHasIssues {
		t.Fatalf("expected ErrBoardHasIssues, got %v", err)
	}
	if err := svc.DB.Delete(&issue).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteBoard(context.Background(), board.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteBoard(context.Background(), board.ID); err != ErrBoardNotFound {
		t.Fatalf("expected ErrBoardNotFound, got %v", err)
	}
}
