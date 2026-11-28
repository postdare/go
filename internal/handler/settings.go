package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	"github.com/hellodeveye/postdare-go/internal/app/settings"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// GetSettings answers the runtime configuration and the stored metadata.
//
// The runtime half is read from the configuration the server booted with, so
// it is what the server is actually using rather than what somebody once
// asked for. The stored half is the metadata a person may change through the
// API.
func (h *Handler) GetSettings(c *gin.Context) {
	view := h.Settings.View(c.Request.Context())
	util.OK(c, gin.H{
		"server":  gin.H{"port": view.Server.Port, "cors_origins": view.Server.CORSOrigins},
		"deploy":  gin.H{"log_dir": view.Deploy.LogDir, "command_timeout_minutes": view.Deploy.CommandTimeoutMinutes},
		"app_log": view.AppLog,
		"mcp": gin.H{
			"enabled":              view.MCP.Enabled,
			"allow_mutation_tools": view.MCP.AllowMutationTools,
			"api_token":            util.MaskSecret(view.MCP.APIToken),
		},
		"settings": view.Settings,
	})
}

// PatchSettings stores the metadata a person may change.
//
// A key that names a runtime value or a credential is refused: those live in
// config.yaml and are read at startup, so writing one here would change
// nothing while looking like it changed something.
func (h *Handler) PatchSettings(c *gin.Context) {
	var payload map[string]string
	if err := c.ShouldBindJSON(&payload); err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_SETTINGS, "Invalid settings payload", err.Error())
		return
	}
	for key, value := range payload {
		if err := h.Settings.UpdateSetting(c.Request.Context(), key, value); err != nil {
			if errors.Is(err, settings.ErrSettingReadOnly) {
				util.Error(c, http.StatusUnprocessableEntity, apierr.SETTING_READ_ONLY, "Runtime and secret settings are managed in config.yaml", gin.H{"key": key})
				return
			}
			util.Error(c, http.StatusInternalServerError, apierr.SETTING_UPDATE_FAILED, "Failed to update setting", err.Error())
			return
		}
	}
	h.GetSettings(c)
}
