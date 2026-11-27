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
	// ErrProjectNotFound answers a link to a project that is not there.
	ErrProjectNotFound = errors.New("linked project not found")
	// ErrAssigneeNotFound answers an assignment to a user that is not there.
	ErrAssigneeNotFound = errors.New("assignee not found")
)

// BoardService holds the rules and the queries that decide what a board
// contains. It is the one place that knows how a board is put together.
type BoardService struct {
	DB     *gorm.DB
	Hub    *sse.Hub
	Logger *zap.Logger
}

// New builds the application layer over a database, the hub its events go to,
// and the logger it reports through.
func New(database *gorm.DB, hub *sse.Hub, logger *zap.Logger) *BoardService {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &BoardService{DB: database, Hub: hub, Logger: logger}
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
