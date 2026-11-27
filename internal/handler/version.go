package handler

import (
	"runtime"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/util"
)

func (h *Handler) GetVersion(c *gin.Context) {
	version := h.AppVersion
	if version == "" {
		version = "dev"
	}
	// The envelope, like every other answer: a client that reads one field
	// the same way everywhere should not have to special-case this endpoint.
	util.OK(c, gin.H{"version": version, "go": runtime.Version()})
}
