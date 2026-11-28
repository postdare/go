package board

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hellodeveye/postdare-go/internal/app/attachment"
	"github.com/hellodeveye/postdare-go/internal/model"
)

// The attachment bookkeeping is the one part of this package it does not own:
// the images a card carries are stored by the attachment application layer and
// borrowed through the Attachments port. These tests guard that boundary --
// what happens to an image when a card is written, and what happens to it when
// the card goes away -- because a port that is wired the wrong way round loses
// files quietly, one card at a time.
//
// They were moved here from internal/service when the issue write path came
// over, and they are kept: the behaviour they pin is the behaviour the port
// exists to preserve.

// newAttachmentBoardService builds the application layer over a database that
// also has the attachment table, with the attachment layer wired in as the
// port.
func newAttachmentBoardService(t *testing.T) *boardFixture {
	t.Helper()
	svc := newBoardService(t)
	if err := svc.DB.AutoMigrate(&model.Attachment{}); err != nil {
		t.Fatal(err)
	}
	svc.Attachments.Config.DataDir = t.TempDir()
	return svc
}

// saveAttachment stores an image through the port's owner and returns it.
func saveAttachment(t *testing.T, svc *boardFixture, name string) *model.Attachment {
	t.Helper()
	attachment, err := svc.Attachments.SaveAttachment(context.Background(), bytes.NewReader(pngBytes()), name, nil)
	if err != nil {
		t.Fatal(err)
	}
	return attachment
}

// reloadAttachment reads an attachment row back.
func reloadAttachment(t *testing.T, svc *boardFixture, id uint64) model.Attachment {
	t.Helper()
	var attachment model.Attachment
	if err := svc.DB.First(&attachment, id).Error; err != nil {
		t.Fatal(err)
	}
	return attachment
}

// countAttachments counts the rows that belong to one upload.
func countAttachments(t *testing.T, svc *boardFixture, id uint64) int64 {
	t.Helper()
	var count int64
	if err := svc.DB.Model(&model.Attachment{}).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}

// An image the card's description refers to belongs to that card; one it does
// not mention stays unbound, so the sweeper can reclaim it later.
func TestBindAttachmentsFollowsTheDescription(t *testing.T) {
	svc := newAttachmentBoardService(t)
	board := newBoard(t, svc, "ENG")
	used := saveAttachment(t, svc, "used.png")
	unused := saveAttachment(t, svc, "unused.png")

	issue := model.Issue{
		Title:       "with a screenshot",
		Description: "before\n\n![shot](/api/v1/attachments/" + itoa(used.ID) + ")\n\nafter",
	}
	if err := svc.CreateIssue(context.Background(), board.ID, &issue); err != nil {
		t.Fatal(err)
	}

	if got := reloadAttachment(t, svc, used.ID); got.IssueID == nil || *got.IssueID != issue.ID {
		t.Fatalf("expected the referenced attachment to be bound, got %#v", got.IssueID)
	}
	if got := reloadAttachment(t, svc, unused.ID); got.IssueID != nil {
		t.Fatalf("expected an unreferenced attachment to stay unbound")
	}
}

// Quoting another issue's image must not steal it, or deleting the quoting
// issue would break the original.
func TestBindAttachmentsDoesNotStealFromAnotherIssue(t *testing.T) {
	svc := newAttachmentBoardService(t)
	board := newBoard(t, svc, "ENG")
	attachment := saveAttachment(t, svc, "shot.png")
	reference := "![shot](/api/v1/attachments/" + itoa(attachment.ID) + ")"

	owner := model.Issue{Title: "owner", Description: reference}
	if err := svc.CreateIssue(context.Background(), board.ID, &owner); err != nil {
		t.Fatal(err)
	}
	quoter := model.Issue{Title: "quoter", Description: "see " + reference}
	if err := svc.CreateIssue(context.Background(), board.ID, &quoter); err != nil {
		t.Fatal(err)
	}

	if got := reloadAttachment(t, svc, attachment.ID); got.IssueID == nil || *got.IssueID != owner.ID {
		t.Fatalf("expected the attachment to stay with its first issue, got %#v", got.IssueID)
	}
}

// A card's images go with it: the row and the file both.
func TestDeleteIssueRemovesItsAttachments(t *testing.T) {
	svc := newAttachmentBoardService(t)
	board := newBoard(t, svc, "ENG")
	attachment := saveAttachment(t, svc, "shot.png")
	issue := model.Issue{Title: "x", Description: "![shot](/api/v1/attachments/" + itoa(attachment.ID) + ")"}
	if err := svc.CreateIssue(context.Background(), board.ID, &issue); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(svc.Attachments.Config.AttachmentDir(), attachment.StoredName)

	if err := svc.DeleteIssue(context.Background(), issue.ID); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := svc.DB.Model(&model.Attachment{}).Where("id = ?", attachment.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("expected the attachment row to be removed with the issue")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected the file to be removed, stat error was %v", err)
	}
}

// An upload that was never claimed by a card is reclaimed after a day; one
// that belongs to a card is never reclaimed, however old it is.
func TestSweepOrphanAttachments(t *testing.T) {
	svc := newAttachmentBoardService(t)
	board := newBoard(t, svc, "ENG")

	fresh := saveAttachment(t, svc, "fresh.png")
	stale := saveAttachment(t, svc, "stale.png")
	bound := saveAttachment(t, svc, "bound.png")
	issue := model.Issue{Title: "x", Description: "![b](/api/v1/attachments/" + itoa(bound.ID) + ")"}
	if err := svc.CreateIssue(context.Background(), board.ID, &issue); err != nil {
		t.Fatal(err)
	}

	old := time.Now().Add(-48 * time.Hour)
	for _, id := range []uint64{stale.ID, bound.ID} {
		if err := svc.DB.Model(&model.Attachment{}).Where("id = ?", id).Update("created_at", old).Error; err != nil {
			t.Fatal(err)
		}
	}

	swept, err := svc.Attachments.SweepOrphanAttachments(context.Background(), attachment.OrphanAttachmentAge)
	if err != nil {
		t.Fatal(err)
	}
	if swept != 1 {
		t.Fatalf("expected only the stale unbound upload to be swept, got %d", swept)
	}
	// A pasted image whose issue is still being written must survive.
	if got := countAttachments(t, svc, fresh.ID); got != 1 {
		t.Fatal("a recent unbound upload was swept")
	}
	// And one that belongs to an issue must survive however old it is.
	if got := countAttachments(t, svc, bound.ID); got != 1 {
		t.Fatal("an attachment belonging to an issue was swept")
	}
	if got := countAttachments(t, svc, stale.ID); got != 0 {
		t.Fatal("the stale unbound upload was not swept")
	}
}
