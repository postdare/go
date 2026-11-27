package handler

import (
	"net/http"
	"runtime"

	"github.com/gin-gonic/gin"
)

// GetVersion answers the one endpoint a client can call before it has a
// token.
//
// It answers flat, not in the envelope, and that is deliberate: the shape of
// this response is a contract that predates the envelope. A probe reads the
// top-level version field -- `curl /api/v1/version | jq -r .version` -- and
// moving the field under "data" breaks every such client without telling
// them. The envelope is the rule for the endpoints inside /api/v1 that carry
// a payload; this one carries two strings and is read by scripts.
//
// The exception is declared in response_envelope_test.go, so the fact that
// this file writes a body directly is recorded rather than remembered.
func (h *Handler) GetVersion(c *gin.Context) {
	version := h.AppVersion
	if version == "" {
		version = "dev"
	}
	c.JSON(http.StatusOK, gin.H{"version": version, "go": runtime.Version()})
}
