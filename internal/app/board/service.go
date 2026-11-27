// Package board is the application layer for the board, issue and comment
// domain: the queries that read a board and the rules that decide what it
// holds.
//
// It knows nothing about HTTP. The handlers under internal/handler keep the
// transport -- parse the request, call here, wrap the answer -- so the same
// questions can also be asked by a caller that is not a web request.
package board

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var (
	// ErrBoardNotFound answers a request for a board that is not there.
	ErrBoardNotFound = errors.New("board not found")
	// ErrIssueNotFound answers a request for an issue that is not there.
	ErrIssueNotFound = errors.New("issue not found")
	// ErrInvalidStatus answers a status that names no column on the board.
	ErrInvalidStatus = errors.New("unknown issue status")
	// ErrInvalidPriority answers a priority that is not one of the known ones.
	ErrInvalidPriority = errors.New("unknown issue priority")
	// ErrIssueTitleEmpty answers an issue with no title.
	ErrIssueTitleEmpty = errors.New("issue title is required")
	// ErrBoardHasIssues answers a delete of a board that still holds work.
	ErrBoardHasIssues = errors.New("board still has issues")
	// ErrProjectNotFound answers a link to a project that is not there.
	ErrProjectNotFound = errors.New("linked project not found")
	// ErrAssigneeNotFound answers an assignment to a user that is not there.
	ErrAssigneeNotFound = errors.New("assignee not found")
	// ErrCommentNotFound answers a request for a comment that is not there.
	ErrCommentNotFound = errors.New("comment not found")
	// ErrCommentEmpty answers a comment with no body.
	ErrCommentEmpty = errors.New("comment body is required")
	// ErrCommentTooLong answers a comment past the length a remark may reach.
	ErrCommentTooLong = errors.New("comment is too long")
)

// Attachments is the attachment bookkeeping this package needs but does not
// own: binding the images a description refers to to their issue, and taking
// them away with the issue.
//
// It is asked for through this port rather than imported, so the board's rules
// do not depend on where the images are stored.
type Attachments interface {
	BindAttachments(ctx context.Context, issueID uint64, description string)
	DeleteAttachmentsForIssue(ctx context.Context, issueID uint64)
}

// BoardService holds the rules and the queries that decide what a board
// contains. It is the one place that knows how a board is put together.
type BoardService struct {
	DB          *gorm.DB
	Hub         *sse.Hub
	Logger      *zap.Logger
	Attachments Attachments
}

// New builds the application layer over a database, the hub its events go to,
// the logger it reports through, and the attachment bookkeeping it borrows.
func New(database *gorm.DB, hub *sse.Hub, logger *zap.Logger, attachments Attachments) *BoardService {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &BoardService{DB: database, Hub: hub, Logger: logger, Attachments: attachments}
}

// publishBoard notifies open board views that something changed. The payload
// names the change rather than carrying the row: every client refetches the
// board, which is what keeps a viewer from having to merge a partial update
// into a card they are in the middle of dragging.
func (s *BoardService) publishBoard(boardID uint64, event string, subjectID uint64) {
	if s.Hub == nil || boardID == 0 {
		return
	}
	payload, err := json.Marshal(map[string]interface{}{"event": event, "board_id": boardID, "subject_id": subjectID})
	if err != nil {
		return
	}
	s.Hub.Publish(sse.BoardTopic(boardID), string(payload))
}

// usernames resolves a set of user ids to their names in one query, so a
// board renders every card without asking the database once per card.
func (s *BoardService) usernames(ctx context.Context, ids map[uint64]bool) map[uint64]string {
	names := map[uint64]string{}
	if len(ids) == 0 {
		return names
	}
	list := make([]uint64, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	var users []model.User
	if err := s.DB.WithContext(ctx).Select("id", "username").Where("id IN ?", list).Find(&users).Error; err != nil {
		return names
	}
	for _, user := range users {
		names[user.ID] = user.Username
	}
	return names
}
