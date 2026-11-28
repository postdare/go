package project

import (
	"context"
	"errors"

	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// DeleteProject retires a project and everything that belongs to it.
//
// A project that is still deploying is refused rather than retired: a pending
// or running task is a deployment in progress, and removing the project
// underneath it would leave the task running with nothing to deploy to.
//
// What goes with the project and what does not is a deliberate choice. The
// deploy history goes: the reports and the stage records belong to the
// project, and a project that is gone has no history to keep. The issues
// themselves outlive the project -- work is not undone by retiring the
// service that shipped it -- so a board keeps its cards and simply loses the
// link to the project that was serving them.
func (s *ProjectService) DeleteProject(ctx context.Context, projectID uint64) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var project model.Project
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&project, projectID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrProjectNotFound
			}
			return err
		}

		var activeCount int64
		if err := tx.Model(&model.DeployTask{}).
			Where("project_id = ? AND status IN ?", projectID, []string{model.TaskPending, model.TaskRunning}).
			Count(&activeCount).Error; err != nil {
			return err
		}
		if activeCount > 0 {
			return ErrProjectHasActiveTask
		}

		var taskIDs []uint64
		if err := tx.Model(&model.DeployTask{}).Where("project_id = ?", projectID).Pluck("id", &taskIDs).Error; err != nil {
			return err
		}
		if len(taskIDs) > 0 {
			if err := tx.Where("task_id IN ?", taskIDs).Delete(&model.Report{}).Error; err != nil {
				return err
			}
			// The issues themselves outlive the project -- work is not undone by
			// retiring the service that shipped it.
			if err := tx.Where("task_id IN ?", taskIDs).Delete(&model.DeployTaskStage{}).Error; err != nil {
				return err
			}
			if err := tx.Where("project_id = ?", projectID).Delete(&model.DeployTask{}).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("project_id = ? OR project_key = ?", projectID, project.ProjectKey).Delete(&model.WebhookEvent{}).Error; err != nil {
			return err
		}
		// A board keeps its issues and simply loses the project link.
		if err := tx.Model(&model.Board{}).Where("project_id = ?", projectID).Update("project_id", nil).Error; err != nil {
			return err
		}
		if err := tx.Delete(&project).Error; err != nil {
			return err
		}
		return nil
	})
}
