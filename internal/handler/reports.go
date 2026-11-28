package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	"github.com/hellodeveye/postdare-go/internal/app/report"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
)

func (h *Handler) ListDeployTaskReports(c *gin.Context) {
	taskID, ok := parseUintParam(c, "task_id")
	if !ok {
		return
	}
	reports, err := h.Reports.ListTaskReports(c.Request.Context(), taskID)
	if err != nil {
		if errors.Is(err, report.ErrDeployTaskNotFound) {
			util.Error(c, http.StatusNotFound, apierr.DEPLOY_TASK_NOT_FOUND, "Deploy task not found", nil)
			return
		}
		util.Error(c, http.StatusInternalServerError, apierr.REPORT_LIST_FAILED, "Failed to list reports", nil)
		return
	}
	out := make([]report.ReportResponse, 0, len(reports))
	for _, row := range reports {
		response, err := h.Reports.ReportResponse(c.Request.Context(), row)
		if err == nil {
			out = append(out, response)
		}
	}
	c.Header("Cache-Control", "no-store")
	util.OK(c, out)
}

func (h *Handler) GetReport(c *gin.Context) {
	row, ok := h.loadReport(c)
	if !ok {
		return
	}
	response, err := h.Reports.ReportResponse(c.Request.Context(), *row)
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.REPORT_LOAD_FAILED, "Failed to load report", nil)
		return
	}
	c.Header("Cache-Control", "no-store")
	util.OK(c, response)
}

func (h *Handler) ShareReport(c *gin.Context) {
	id, ok := parseUintParam(c, "report_id")
	if !ok {
		return
	}
	row, token, url, err := h.Reports.RotateReportShare(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, report.ErrReportNotFound) {
			util.Error(c, http.StatusNotFound, apierr.REPORT_NOT_FOUND, "Report not found", nil)
			return
		}
		util.Error(c, http.StatusInternalServerError, apierr.REPORT_SHARE_FAILED, "Failed to share report", nil)
		return
	}
	c.Header("Cache-Control", "no-store")
	util.OK(c, gin.H{"report_id": row.ID, "token": token, "url": url})
}

func (h *Handler) RevokeReportShare(c *gin.Context) {
	id, ok := parseUintParam(c, "report_id")
	if !ok {
		return
	}
	if err := h.Reports.RevokeReportShare(c.Request.Context(), id); err != nil {
		if errors.Is(err, report.ErrReportNotFound) {
			util.Error(c, http.StatusNotFound, apierr.REPORT_NOT_FOUND, "Report not found", nil)
			return
		}
		util.Error(c, http.StatusInternalServerError, apierr.REPORT_SHARE_REVOKE_FAILED, "Failed to revoke report share", nil)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusNoContent)
}

func (h *Handler) GetPublicReport(c *gin.Context) {
	id, ok := parseUintParam(c, "report_id")
	if !ok {
		return
	}
	token := strings.TrimSpace(c.GetHeader("X-Report-Token"))
	if token == "" {
		util.Error(c, http.StatusUnauthorized, apierr.REPORT_TOKEN_REQUIRED, "Report token is required", nil)
		return
	}
	row, err := h.Reports.LoadSharedReport(c.Request.Context(), id, token)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.REPORT_NOT_FOUND, "Report not found", nil)
		return
	}
	response, err := h.Reports.ReportResponse(c.Request.Context(), *row)
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.REPORT_LOAD_FAILED, "Failed to load report", nil)
		return
	}
	// Diff excerpts are served here too: a shared report exists so a reader without
	// repo access can check a finding, and the excerpt is what makes that possible.
	// The trade is deliberate -- whoever holds the share link reads the reviewed
	// source with it -- so revoke a link that has spread rather than one that has not.
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	util.OK(c, response)
}

func (h *Handler) loadReport(c *gin.Context) (*model.Report, bool) {
	id, ok := parseUintParam(c, "report_id")
	if !ok {
		return nil, false
	}
	row, err := h.Reports.LoadReport(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.REPORT_NOT_FOUND, "Report not found", nil)
		return nil, false
	}
	return row, true
}
