package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	"github.com/hellodeveye/postdare-go/internal/app/project"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
)

func (h *Handler) ListProjects(c *gin.Context) {
	page, pageSize, offset := util.ParsePagination(c)
	projects, total, err := h.Project.ListProjects(c.Request.Context(), project.ProjectFilter{
		Provider: c.Query("provider"),
		Sort:     c.Query("sort"),
		Limit:    pageSize,
		Offset:   offset,
	})
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.PROJECT_LIST_FAILED, "Failed to list projects", nil)
		return
	}
	util.List(c, project.MaskProjects(projects), util.Pagination{Page: page, PageSize: pageSize, Total: total})
}

func (h *Handler) CreateProject(c *gin.Context) {
	var projectRow model.Project
	if err := c.ShouldBindJSON(&projectRow); err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_PROJECT, "Invalid project payload", err.Error())
		return
	}
	if err := h.Project.CreateProject(c.Request.Context(), &projectRow); err != nil {
		if isInvalidProject(err) {
			util.Error(c, http.StatusUnprocessableEntity, apierr.INVALID_PROJECT, err.Error(), nil)
			return
		}
		util.Error(c, http.StatusConflict, apierr.PROJECT_CREATE_FAILED, "Failed to create project", err.Error())
		return
	}
	util.Created(c, project.MaskProject(projectRow))
}

func (h *Handler) GetProject(c *gin.Context) {
	projectRow, ok := h.loadProject(c)
	if !ok {
		return
	}
	util.OK(c, project.MaskProject(*projectRow))
}

func (h *Handler) UpdateProject(c *gin.Context) {
	projectRow, ok := h.loadProject(c)
	if !ok {
		return
	}
	var payload map[string]interface{}
	if err := c.ShouldBindJSON(&payload); err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_PROJECT, "Invalid project payload", err.Error())
		return
	}
	updated, err := h.Project.UpdateProject(c.Request.Context(), projectRow, payload)
	if err != nil {
		if isInvalidProject(err) {
			util.Error(c, http.StatusUnprocessableEntity, apierr.INVALID_PROJECT, err.Error(), nil)
			return
		}
		util.Error(c, http.StatusConflict, apierr.PROJECT_UPDATE_FAILED, "Failed to update project", err.Error())
		return
	}
	util.OK(c, project.MaskProject(*updated))
}

func (h *Handler) DeleteProject(c *gin.Context) {
	id, ok := parseUintParam(c, "project_id")
	if !ok {
		return
	}
	if err := h.Project.DeleteProject(c.Request.Context(), id); err != nil {
		switch {
		case errors.Is(err, project.ErrProjectHasActiveTask):
			util.Error(c, http.StatusConflict, apierr.PROJECT_HAS_ACTIVE_TASK, "Project has a pending or running deploy task", nil)
		case errors.Is(err, project.ErrProjectNotFound):
			util.Error(c, http.StatusNotFound, apierr.PROJECT_NOT_FOUND, "Project not found", nil)
		default:
			util.Error(c, http.StatusInternalServerError, apierr.PROJECT_DELETE_FAILED, "Failed to delete project", nil)
		}
		return
	}
	util.NoContent(c)
}

// isInvalidProject reports whether the application layer refused the project
// on its own rules rather than failing to write it.
//
// A refusal is the client's to fix and is answered with the rule's own
// words; a failure to write is the server's, and is answered as one.
func isInvalidProject(err error) bool {
	var invalid *project.InvalidProjectError
	return errors.As(err, &invalid)
}

func (h *Handler) loadProject(c *gin.Context) (*model.Project, bool) {
	id, ok := parseUintParam(c, "project_id")
	if !ok {
		return nil, false
	}
	projectRow, err := h.Project.LoadProject(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.PROJECT_NOT_FOUND, "Project not found", nil)
		return nil, false
	}
	return projectRow, true
}
