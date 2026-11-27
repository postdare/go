package board

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/rank"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

// IssueMove describes where a dragged card landed: the column it was dropped in
// and the two cards it came to rest between. Neighbours are named by issue id
// rather than by index because the client's view of the column may already be
// one move out of date.
type IssueMove struct {
	Status   string
	AfterID  uint64
	BeforeID uint64
}

// CreateIssue allocates the board-local number and the initial ordering key,
// then inserts the card at the top of its column.
func (s *BoardService) CreateIssue(ctx context.Context, boardID uint64, issue *model.Issue) error {
	issue.Title = strings.TrimSpace(issue.Title)
	if issue.Title == "" {
		return ErrIssueTitleEmpty
	}
	if issue.Status == "" {
		issue.Status = model.IssueBacklog
	}
	if !model.IsIssueStatus(issue.Status) {
		return ErrInvalidStatus
	}
	if issue.Priority == "" {
		issue.Priority = model.IssuePriorityNone
	}
	if !model.IsIssuePriority(issue.Priority) {
		return ErrInvalidPriority
	}
	if model.IssueClosed(issue.Status) && issue.CompletedAt == nil {
		now := time.Now()
		issue.CompletedAt = &now
	}
	if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The board row is locked so two issues created at the same instant get
		// two different numbers; the unique index on (board_id, number) is the
		// backstop for databases where the lock is a no-op.
		var board model.Board
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&board, boardID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrBoardNotFound
			}
			return err
		}
		board.IssueSeq++
		if err := tx.Model(&board).Update("issue_seq", board.IssueSeq).Error; err != nil {
			return err
		}
		issue.BoardID = board.ID
		issue.Number = board.IssueSeq
		issue.Position = topPosition(tx, board.ID, issue.Status)
		if issue.Labels == nil {
			issue.Labels = []string{}
		}
		return tx.Create(issue).Error
	}); err != nil {
		return err
	}
	s.BindIssueAttachments(ctx, issue.ID, issue.Description)
	s.publishBoard(issue.BoardID, "issue.created", issue.ID)
	return nil
}

// MoveIssue puts an issue in a column between two neighbours. Only the moved
// row is written: the ordering key is computed to fall between the neighbours
// that are already stored, so a concurrent move elsewhere in the column is not
// overwritten.
func (s *BoardService) MoveIssue(ctx context.Context, issueID uint64, move IssueMove) (*model.Issue, error) {
	if !model.IsIssueStatus(move.Status) {
		return nil, ErrInvalidStatus
	}
	var issue model.Issue
	if err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&issue, issueID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrIssueNotFound
			}
			return err
		}
		position, err := s.positionBetween(tx, issue.BoardID, move, issueID)
		if err != nil {
			return err
		}
		updates := map[string]interface{}{"status": move.Status, "position": position}
		// completed_at tracks when the work actually finished, so it is set when
		// a card enters a closed column and cleared when it is dragged back out.
		switch {
		case model.IssueClosed(move.Status) && !model.IssueClosed(issue.Status):
			updates["completed_at"] = time.Now()
		case !model.IssueClosed(move.Status) && model.IssueClosed(issue.Status):
			updates["completed_at"] = nil
		}
		if err := tx.Model(&issue).Updates(updates).Error; err != nil {
			return err
		}
		return tx.First(&issue, issueID).Error
	}); err != nil {
		return nil, err
	}
	s.publishBoard(issue.BoardID, "issue.moved", issue.ID)
	return &issue, nil
}

// positionBetween resolves the neighbour ids to ordering keys and returns a key
// between them, rebalancing the column when the stored keys cannot be split.
func (s *BoardService) positionBetween(tx *gorm.DB, boardID uint64, move IssueMove, movingID uint64) (string, error) {
	if position, ok := s.tryPositionBetween(tx, boardID, move, movingID); ok {
		return position, nil
	}
	// The column's keys cannot express the drop: rows written before ordering
	// keys existed, or a gap split past its limit. Rewrite the column evenly and
	// try once more -- the client's neighbours still name the right slot, so the
	// card lands where it was dropped.
	if err := s.rebalanceColumn(tx, boardID, move.Status, movingID); err != nil {
		return "", err
	}
	if position, ok := s.tryPositionBetween(tx, boardID, move, movingID); ok {
		return position, nil
	}
	return bottomPosition(tx, boardID, move.Status, movingID), nil
}

func (s *BoardService) tryPositionBetween(tx *gorm.DB, boardID uint64, move IssueMove, movingID uint64) (string, bool) {
	after, afterOK := s.neighbourPosition(tx, boardID, move.Status, move.AfterID, movingID)
	before, beforeOK := s.neighbourPosition(tx, boardID, move.Status, move.BeforeID, movingID)
	if !afterOK || !beforeOK {
		return "", false
	}
	position, err := rank.Between(after, before)
	if err != nil {
		return "", false
	}
	return position, true
}

// neighbourPosition reads a neighbour's ordering key. It reports ok=false when
// the neighbour is really there but its stored key is unusable, which is what
// separates "this card sits at the open end of the column" from "this column's
// keys need rebuilding" -- an empty key would otherwise read as the former and
// silently leave the broken rows in place.
func (s *BoardService) neighbourPosition(tx *gorm.DB, boardID uint64, status string, neighbourID uint64, movingID uint64) (string, bool) {
	if neighbourID == 0 || neighbourID == movingID {
		return "", true
	}
	var neighbour model.Issue
	if err := tx.Select("id", "position", "status", "board_id").First(&neighbour, neighbourID).Error; err != nil {
		return "", true
	}
	if neighbour.BoardID != boardID || neighbour.Status != status {
		return "", true
	}
	if neighbour.Position == "" || !rank.Valid(neighbour.Position) {
		return "", false
	}
	return neighbour.Position, true
}

func (s *BoardService) rebalanceColumn(tx *gorm.DB, boardID uint64, status string, excludeID uint64) error {
	var issues []model.Issue
	query := tx.Select("id", "position").Where("board_id = ? AND status = ?", boardID, status)
	if excludeID != 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if err := query.Order("position asc, id asc").Find(&issues).Error; err != nil {
		return err
	}
	keys := rank.Rebalance(len(issues))
	for i, issue := range issues {
		if err := tx.Model(&model.Issue{}).Where("id = ?", issue.ID).Update("position", keys[i]).Error; err != nil {
			return err
		}
	}
	return nil
}

func topPosition(tx *gorm.DB, boardID uint64, status string) string {
	var first model.Issue
	err := tx.Select("id", "position").Where("board_id = ? AND status = ?", boardID, status).Order("position asc").First(&first).Error
	if err != nil {
		return rank.First()
	}
	position, err := rank.Between("", first.Position)
	if err != nil {
		return rank.First()
	}
	return position
}

func bottomPosition(tx *gorm.DB, boardID uint64, status string, excludeID uint64) string {
	var last model.Issue
	query := tx.Select("id", "position").Where("board_id = ? AND status = ?", boardID, status)
	if excludeID != 0 {
		query = query.Where("id <> ?", excludeID)
	}
	if err := query.Order("position desc").First(&last).Error; err != nil {
		return rank.First()
	}
	position, err := rank.Between(last.Position, "")
	if err != nil {
		return rank.First()
	}
	return position
}

// UpdateIssueFields writes the named columns of an issue.
//
// The columns are carried on a model value rather than in a map. A map update
// bypasses the field's serializer, so Labels -- a []string stored as JSON --
// would be handed to the driver as a bare slice and rejected as a row value.
// The columns are named rather than inferred from the struct, so a deliberate
// zero -- an emptied description, a cleared assignee, the last label removed --
// is written instead of being skipped as an unset field.
func (s *BoardService) UpdateIssueFields(ctx context.Context, issueID uint64, changes *model.Issue, columns []string) error {
	return s.DB.WithContext(ctx).Model(&model.Issue{}).Where("id = ?", issueID).Select(columns).Updates(changes).Error
}

// ReloadIssue reads an issue back into the given value.
func (s *BoardService) ReloadIssue(ctx context.Context, issue *model.Issue) error {
	return s.DB.WithContext(ctx).First(issue, issue.ID).Error
}

// BindIssueAttachments ties the attachments a description refers to to their
// issue, so that deleting the issue can later take its images with it.
func (s *BoardService) BindIssueAttachments(ctx context.Context, issueID uint64, description string) {
	if s.Attachments == nil {
		return
	}
	s.Attachments.BindAttachments(ctx, issueID, description)
}

// DeleteIssueAttachments removes an issue's images, rows and files both.
func (s *BoardService) DeleteIssueAttachments(ctx context.Context, issueID uint64) {
	if s.Attachments == nil {
		return
	}
	s.Attachments.DeleteAttachmentsForIssue(ctx, issueID)
}

// DeleteIssue removes an issue with the thread and attachments hanging off it.
func (s *BoardService) DeleteIssue(ctx context.Context, issueID uint64) error {
	var issue model.Issue
	if err := s.DB.WithContext(ctx).First(&issue, issueID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrIssueNotFound
		}
		return err
	}
	if err := s.DB.WithContext(ctx).Delete(&issue).Error; err != nil {
		return err
	}
	s.deleteCommentsForIssue(ctx, issue.ID)
	s.DeleteIssueAttachments(ctx, issue.ID)
	s.publishBoard(issue.BoardID, "issue.deleted", issue.ID)
	return nil
}

// deleteCommentsForIssue clears a deleted issue's thread. A failure is logged
// rather than returned: the issue is gone either way, and a stranded thread is
// unreachable rather than harmful.
func (s *BoardService) deleteCommentsForIssue(ctx context.Context, issueID uint64) {
	if err := s.DB.WithContext(ctx).Where("issue_id = ?", issueID).Delete(&model.IssueComment{}).Error; err != nil {
		s.Logger.Warn("delete issue comments failed", zap.Uint64("issue_id", issueID), zap.Error(err))
	}
}

// PublishIssueChanged lets a caller that wrote an issue directly -- editing a
// field, attaching a release -- notify the board's open views the same way the
// service's own writes do.
func (s *BoardService) PublishIssueChanged(boardID uint64, issueID uint64) {
	s.publishBoard(boardID, "issue.updated", issueID)
}
