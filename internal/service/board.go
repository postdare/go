package service

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"gorm.io/gorm"
)

var (
	ErrBoardNotFound  = errors.New("board not found")
	ErrBoardHasIssues = errors.New("board still has issues")
)

// DeleteBoard removes an empty board. A board with issues is refused rather
// than cascaded: deleting a board is not the way anyone means to delete work.
func (s *Service) DeleteBoard(ctx context.Context, boardID uint64) error {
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

// publishBoard notifies open board views that something changed. The payload
// names the change rather than carrying the row: every client refetches the
// board, which is what keeps a viewer from having to merge a partial update
// into a card they are in the middle of dragging.
func (s *Service) publishBoard(boardID uint64, event string, subjectID uint64) {
	if s.Hub == nil || boardID == 0 {
		return
	}
	payload, err := json.Marshal(map[string]interface{}{"event": event, "board_id": boardID, "subject_id": subjectID})
	if err != nil {
		return
	}
	s.Hub.Publish(sse.BoardTopic(boardID), string(payload))
}
