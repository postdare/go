package board

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
)

// BoardResponse is a board as the API answers it: the row itself, the name of
// the project it is linked to, and how many cards each column holds.
type BoardResponse struct {
	model.Board
	ProjectName string         `json:"project_name,omitempty"`
	IssueCounts map[string]int `json:"issue_counts"`
}

// UserSummary is a user as the assignee picker needs them.
type UserSummary struct {
	ID uint64 `json:"id"`
	// Role comes before Username on purpose. The endpoint this replaced
	// answered with a map, and encoding/json writes a map's keys in
	// dictionary order -- id, role, username. A struct is written in
	// declaration order instead, so the field order has to match that
	// dictionary order for the response body to stay byte for byte what it
	// was.
	Role     string `json:"role"`
	Username string `json:"username"`
}

// ListBoards returns the boards still in use. Archived ones are withheld unless
// asked for by name -- the index is a list of where work is happening, and a
// board is archived precisely to stop it answering that question.
func (s *BoardService) ListBoards(ctx context.Context, archived bool) ([]model.Board, error) {
	query := s.DB.WithContext(ctx)
	if archived {
		query = query.Where("archived_at IS NOT NULL")
	} else {
		query = query.Where("archived_at IS NULL")
	}
	var boards []model.Board
	if err := query.Order("id asc").Find(&boards).Error; err != nil {
		return nil, err
	}
	return boards, nil
}

// LoadBoard reads one board. A board that is not there answers
// ErrBoardNotFound.
func (s *BoardService) LoadBoard(ctx context.Context, id uint64) (*model.Board, error) {
	var board model.Board
	if err := s.DB.WithContext(ctx).First(&board, id).Error; err != nil {
		return nil, ErrBoardNotFound
	}
	return &board, nil
}

// BoardResponse assembles a board for the wire: the issue count per column,
// and the name of the project it is linked to.
func (s *BoardService) BoardResponse(ctx context.Context, board model.Board) BoardResponse {
	response := BoardResponse{Board: board, IssueCounts: map[string]int{}}
	for _, status := range model.IssueStatuses() {
		response.IssueCounts[status] = 0
	}
	var rows []struct {
		Status string
		Count  int
	}
	if err := s.DB.WithContext(ctx).Model(&model.Issue{}).Select("status, COUNT(*) as count").Where("board_id = ?", board.ID).Group("status").Scan(&rows).Error; err == nil {
		for _, row := range rows {
			response.IssueCounts[row.Status] = row.Count
		}
	}
	if board.ProjectID != nil {
		var project model.Project
		if err := s.DB.WithContext(ctx).Select("id", "name").First(&project, *board.ProjectID).Error; err == nil {
			response.ProjectName = project.Name
		}
	}
	return response
}

// ListBoardUsers serves the assignee picker. Only the fields a picker needs are
// selected, so the password hash never leaves the database.
func (s *BoardService) ListBoardUsers(ctx context.Context) ([]UserSummary, error) {
	var users []model.User
	if err := s.DB.WithContext(ctx).Select("id", "username", "role").Order("id asc").Find(&users).Error; err != nil {
		return nil, err
	}
	out := make([]UserSummary, 0, len(users))
	for _, user := range users {
		out = append(out, UserSummary{ID: user.ID, Username: user.Username, Role: user.Role})
	}
	return out, nil
}

// ListBoardLabels serves the board's label vocabulary: the distinct labels its
// issues already use. Labels are free text rather than a configured set, so the
// only way to offer a choice instead of a retype is to read back what the board
// has been using.
func (s *BoardService) ListBoardLabels(ctx context.Context, boardID uint64) ([]string, error) {
	var issues []model.Issue
	if err := s.DB.WithContext(ctx).Select("labels").Where("board_id = ?", boardID).Find(&issues).Error; err != nil {
		return nil, err
	}
	// The column is a JSON array, so the distinct set is built here rather than
	// asked of the database, which cannot index into it portably.
	seen := map[string]string{}
	for _, issue := range issues {
		for _, label := range issue.Labels {
			key := strings.ToLower(strings.TrimSpace(label))
			if key == "" {
				continue
			}
			if _, ok := seen[key]; !ok {
				seen[key] = strings.TrimSpace(label)
			}
		}
	}
	labels := make([]string, 0, len(seen))
	for _, label := range seen {
		labels = append(labels, label)
	}
	sort.Slice(labels, func(i, j int) bool { return strings.ToLower(labels[i]) < strings.ToLower(labels[j]) })
	return labels, nil
}

// ProjectExists reports whether a project can be linked to a board.
func (s *BoardService) ProjectExists(ctx context.Context, projectID uint64) error {
	if projectID == 0 {
		return nil
	}
	var count int64
	if err := s.DB.WithContext(ctx).Model(&model.Project{}).Where("id = ?", projectID).Count(&count).Error; err != nil || count == 0 {
		return ErrProjectNotFound
	}
	return nil
}

// AssigneeExists reports whether a user can be assigned to an issue.
func (s *BoardService) AssigneeExists(ctx context.Context, assigneeID uint64) error {
	if assigneeID == 0 {
		return nil
	}
	var count int64
	if err := s.DB.WithContext(ctx).Model(&model.User{}).Where("id = ?", assigneeID).Count(&count).Error; err != nil || count == 0 {
		return ErrAssigneeNotFound
	}
	return nil
}

// CreateBoard files a new board. A key that is already in use is refused by
// the unique index rather than by a check of its own.
func (s *BoardService) CreateBoard(ctx context.Context, board *model.Board) error {
	return s.DB.WithContext(ctx).Create(board).Error
}

// UpdateBoard writes the named changes to a board and reads it back.
func (s *BoardService) UpdateBoard(ctx context.Context, board *model.Board, updates map[string]interface{}) error {
	if len(updates) > 0 {
		if err := s.DB.WithContext(ctx).Model(board).Updates(updates).Error; err != nil {
			return err
		}
	}
	return s.DB.WithContext(ctx).First(board, board.ID).Error
}

// DeleteBoard removes an empty board. A board with issues is refused rather
// than cascaded: deleting a board is not the way anyone means to delete work.
func (s *BoardService) DeleteBoard(ctx context.Context, boardID uint64) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var board model.Board
		if err := tx.First(&board, boardID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrBoardNotFound
			}
			return err
		}
		var count int64
		if err := tx.Model(&model.Issue{}).Where("board_id = ?", boardID).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			return ErrBoardHasIssues
		}
		return tx.Delete(&board).Error
	})
}
