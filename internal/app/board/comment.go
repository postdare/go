package board

import (
	"context"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"go.uber.org/zap"
)

// CommentResponse is a comment as the API answers it: the row itself, the
// name of the person who wrote it, and whether it was rewritten after it was
// posted.
type CommentResponse struct {
	model.IssueComment
	AuthorName string `json:"author_name,omitempty"`
	// Edited says the body was rewritten after it was posted, so the reader can
	// tell a remark that has been revised from the one they remember.
	Edited bool `json:"edited"`
}

// ListIssueComments returns the issue's thread oldest first, which is the order
// it was written in and the order it reads in. The thread is returned whole
// rather than paged: it is the conversation about one card, and a page of it
// would hide the reply that the last one answers.
func (s *BoardService) ListIssueComments(ctx context.Context, issueID uint64) ([]model.IssueComment, error) {
	var comments []model.IssueComment
	if err := s.DB.WithContext(ctx).Where("issue_id = ?", issueID).Order("created_at asc, id asc").Find(&comments).Error; err != nil {
		return nil, err
	}
	return comments, nil
}

// CountIssueComments returns how many comments each of the given issues has, so
// a board can render the count on every card with one query instead of one per
// card. Issues with no comments are absent from the map rather than zero.
func (s *BoardService) CountIssueComments(ctx context.Context, issueIDs []uint64) map[uint64]int {
	counts := map[uint64]int{}
	if len(issueIDs) == 0 {
		return counts
	}
	var rows []struct {
		IssueID uint64
		Count   int
	}
	if err := s.DB.WithContext(ctx).Model(&model.IssueComment{}).
		Select("issue_id, COUNT(*) as count").
		Where("issue_id IN ?", issueIDs).
		Group("issue_id").Scan(&rows).Error; err != nil {
		s.Logger.Warn("count issue comments failed", zap.Error(err))
		return counts
	}
	for _, row := range rows {
		counts[row.IssueID] = row.Count
	}
	return counts
}

// CommentResponses resolves the author names for a whole thread at once, the
// same way a board resolves a column's assignees.
func (s *BoardService) CommentResponses(ctx context.Context, comments []model.IssueComment) []CommentResponse {
	out := make([]CommentResponse, 0, len(comments))
	if len(comments) == 0 {
		return out
	}
	userIDs := map[uint64]bool{}
	for _, comment := range comments {
		if comment.AuthorID != nil {
			userIDs[*comment.AuthorID] = true
		}
	}
	names := s.usernames(ctx, userIDs)
	for _, comment := range comments {
		response := CommentResponse{
			IssueComment: comment,
			// A row written and never touched again still gets an UpdatedAt a
			// hair past its CreatedAt, so "edited" needs a margin rather than a
			// strict comparison.
			Edited: comment.UpdatedAt.Sub(comment.CreatedAt) > time.Second,
		}
		if comment.AuthorID != nil {
			response.AuthorName = names[*comment.AuthorID]
		}
		out = append(out, response)
	}
	return out
}

// OneCommentResponse resolves a single comment the same way a whole thread is
// resolved.
func (s *BoardService) OneCommentResponse(ctx context.Context, comment model.IssueComment) CommentResponse {
	return s.CommentResponses(ctx, []model.IssueComment{comment})[0]
}
