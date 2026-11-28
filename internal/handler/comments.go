package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	"github.com/hellodeveye/postdare-go/internal/app/board"
	"github.com/hellodeveye/postdare-go/internal/middleware"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// ListIssueComments returns the issue's thread.
func (h *Handler) ListIssueComments(c *gin.Context) {
	issue, _, ok := h.loadIssue(c)
	if !ok {
		return
	}
	comments, err := h.Board.ListIssueComments(c.Request.Context(), issue.ID)
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.COMMENT_LIST_FAILED, "Failed to list comments", nil)
		return
	}
	util.OK(c, h.Board.CommentResponses(c.Request.Context(), comments))
}

// CreateIssueComment posts one comment. The body is markdown, stored as typed:
// it is rendered, never interpolated into a page, and the reader sanitizes it.
func (h *Handler) CreateIssueComment(c *gin.Context) {
	issue, _, ok := h.loadIssue(c)
	if !ok {
		return
	}
	var payload struct {
		Body string `json:"body"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_PAYLOAD, "Invalid comment payload", nil)
		return
	}
	comment, err := h.Board.CreateIssueComment(c.Request.Context(), issue.ID, currentUserID(c), payload.Body)
	if err != nil {
		h.commentError(c, err)
		return
	}
	util.Created(c, h.Board.OneCommentResponse(c.Request.Context(), *comment))
}

// UpdateIssueComment rewrites a comment the caller is allowed to rewrite.
func (h *Handler) UpdateIssueComment(c *gin.Context) {
	comment, ok := h.loadComment(c)
	if !ok {
		return
	}
	if !h.mayWriteComment(c, comment) {
		return
	}
	var payload struct {
		Body string `json:"body"`
	}
	if err := c.ShouldBindJSON(&payload); err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_PAYLOAD, "Invalid comment payload", nil)
		return
	}
	updated, err := h.Board.UpdateIssueComment(c.Request.Context(), comment.ID, payload.Body)
	if err != nil {
		h.commentError(c, err)
		return
	}
	util.OK(c, h.Board.OneCommentResponse(c.Request.Context(), *updated))
}

// DeleteIssueComment removes a comment the caller is allowed to remove.
func (h *Handler) DeleteIssueComment(c *gin.Context) {
	comment, ok := h.loadComment(c)
	if !ok {
		return
	}
	if !h.mayWriteComment(c, comment) {
		return
	}
	if err := h.Board.DeleteIssueComment(c.Request.Context(), comment.ID); err != nil {
		h.commentError(c, err)
		return
	}
	util.NoContent(c)
}

func (h *Handler) loadComment(c *gin.Context) (model.IssueComment, bool) {
	id, ok := parseUintParam(c, "comment_id")
	if !ok {
		return model.IssueComment{}, false
	}
	comment, err := h.Board.LoadIssueComment(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.COMMENT_NOT_FOUND, "Comment not found", nil)
		return model.IssueComment{}, false
	}
	return *comment, true
}

// mayWriteComment answers who can edit or delete one: the person who wrote it,
// and an admin. A remark is attributed, so letting anyone rewrite it would put
// words in someone else's name; an admin keeps a way to remove what should not
// stand on the board.
func (h *Handler) mayWriteComment(c *gin.Context, comment model.IssueComment) bool {
	if strings.EqualFold(c.GetString(middleware.RoleKey), "admin") {
		return true
	}
	userID := currentUserID(c)
	if userID != nil && comment.AuthorID != nil && *userID == *comment.AuthorID {
		return true
	}
	util.Error(c, http.StatusForbidden, apierr.COMMENT_FORBIDDEN, "Only the author can change this comment", nil)
	return false
}

func (h *Handler) commentError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, board.ErrIssueNotFound):
		util.Error(c, http.StatusNotFound, apierr.ISSUE_NOT_FOUND, "Issue not found", nil)
	case errors.Is(err, board.ErrCommentNotFound):
		util.Error(c, http.StatusNotFound, apierr.COMMENT_NOT_FOUND, "Comment not found", nil)
	case errors.Is(err, board.ErrCommentEmpty):
		util.Error(c, http.StatusUnprocessableEntity, apierr.COMMENT_BODY_REQUIRED, "Comment body is required", nil)
	case errors.Is(err, board.ErrCommentTooLong):
		util.Error(c, http.StatusUnprocessableEntity, apierr.COMMENT_TOO_LONG, "Comment is too long", gin.H{"max_length": model.MaxIssueCommentLength})
	default:
		util.Error(c, http.StatusInternalServerError, apierr.COMMENT_WRITE_FAILED, "Failed to write comment", nil)
	}
}
