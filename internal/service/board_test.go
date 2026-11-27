package service

import (
	"context"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

func newBoardService(t *testing.T) *Service {
	t.Helper()
	svc := newTestService(t)
	if err := svc.DB.AutoMigrate(&model.Board{}, &model.Issue{}, &model.User{}); err != nil {
		t.Fatal(err)
	}
	return svc
}

func newBoard(t *testing.T, svc *Service, key string) model.Board {
	t.Helper()
	board := model.Board{Name: key + " board", Key: key}
	if err := svc.DB.Create(&board).Error; err != nil {
		t.Fatal(err)
	}
	return board
}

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
