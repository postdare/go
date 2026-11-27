package board

import (
	"context"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/model"
)

// IssueFilter narrows a board's issues.
type IssueFilter struct {
	Status     string
	AssigneeID string
	Priority   string
	Search     string
}

// IssueResponse is an issue as the API answers it: the row itself, the
// identifier the board gives it, and the names of the people attached to it.
type IssueResponse struct {
	model.Issue
	Identifier   string `json:"identifier"`
	BoardKey     string `json:"board_key"`
	AssigneeName string `json:"assignee_name,omitempty"`
	CreatorName  string `json:"creator_name,omitempty"`
	// CommentCount lets a card show that a conversation is happening on it
	// without the board fetching every thread.
	CommentCount int `json:"comment_count"`
}

// ListBoardIssues returns every issue on the board, ordered the way the columns
// render. A board is loaded whole rather than paged: a kanban view has to place
// every card to be correct, and a page of cards is not a board.
func (s *BoardService) ListBoardIssues(ctx context.Context, boardID uint64, filter IssueFilter) ([]model.Issue, error) {
	query := s.DB.WithContext(ctx).Where("board_id = ?", boardID)
	if filter.Status != "" {
		query = query.Where("status = ?", filter.Status)
	}
	if filter.AssigneeID != "" {
		if filter.AssigneeID == "none" {
			query = query.Where("assignee_id IS NULL")
		} else {
			query = query.Where("assignee_id = ?", filter.AssigneeID)
		}
	}
	if filter.Priority != "" {
		query = query.Where("priority = ?", filter.Priority)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		query = query.Where("LOWER(title) LIKE ? OR LOWER(description) LIKE ?", like, like)
	}
	var issues []model.Issue
	if err := query.Order("position asc, id asc").Find(&issues).Error; err != nil {
		return nil, err
	}
	return issues, nil
}

// LoadIssue reads one issue and the board it belongs to. An issue that is not
// there answers ErrIssueNotFound; one whose board is gone answers
// ErrBoardNotFound.
func (s *BoardService) LoadIssue(ctx context.Context, id uint64) (*model.Issue, *model.Board, error) {
	var issue model.Issue
	if err := s.DB.WithContext(ctx).First(&issue, id).Error; err != nil {
		return nil, nil, ErrIssueNotFound
	}
	var board model.Board
	if err := s.DB.WithContext(ctx).First(&board, issue.BoardID).Error; err != nil {
		return nil, nil, ErrBoardNotFound
	}
	return &issue, &board, nil
}

// IssueResponse resolves the assignee and creator names for a whole column at
// once: a board renders every card, so per-card lookups would be one query per
// card.
func (s *BoardService) IssueResponse(ctx context.Context, board model.Board, issues []model.Issue) []IssueResponse {
	out := make([]IssueResponse, 0, len(issues))
	if len(issues) == 0 {
		return out
	}
	userIDs := map[uint64]bool{}
	for _, issue := range issues {
		if issue.AssigneeID != nil {
			userIDs[*issue.AssigneeID] = true
		}
		if issue.CreatorID != nil {
			userIDs[*issue.CreatorID] = true
		}
	}
	names := s.usernames(ctx, userIDs)
	issueIDs := make([]uint64, 0, len(issues))
	for _, issue := range issues {
		issueIDs = append(issueIDs, issue.ID)
	}
	commentCounts := s.CountIssueComments(ctx, issueIDs)
	for _, issue := range issues {
		if issue.Labels == nil {
			issue.Labels = []string{}
		}
		response := IssueResponse{
			Issue:        issue,
			Identifier:   issue.Identifier(board.Key),
			BoardKey:     board.Key,
			CommentCount: commentCounts[issue.ID],
		}
		if issue.AssigneeID != nil {
			response.AssigneeName = names[*issue.AssigneeID]
		}
		if issue.CreatorID != nil {
			response.CreatorName = names[*issue.CreatorID]
		}
		out = append(out, response)
	}
	return out
}

// OneIssueResponse resolves a single card the same way a whole column is
// resolved.
func (s *BoardService) OneIssueResponse(ctx context.Context, board model.Board, issue model.Issue) IssueResponse {
	return s.IssueResponse(ctx, board, []model.Issue{issue})[0]
}

// NormalizeLabels trims, de-duplicates and caps the label list so a card cannot
// carry blank chips or an unbounded JSON blob.
func NormalizeLabels(labels []string) []string {
	out := make([]string, 0, len(labels))
	seen := map[string]bool{}
	for _, label := range labels {
		label = strings.TrimSpace(label)
		if label == "" || len(label) > 40 || seen[strings.ToLower(label)] {
			continue
		}
		seen[strings.ToLower(label)] = true
		out = append(out, label)
		if len(out) == 10 {
			break
		}
	}
	return out
}
