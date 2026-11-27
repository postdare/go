package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/util"
)

// The MCP API token is accepted on every /api/v1 route, so the token's reach
// is the whole API and the question "which writes may it perform" has to be
// answered about the whole API, not about whichever handler remembered to ask.
//
// This middleware is that answer, and it is the only place the answer lives.
// It sits on the secured group, so a write route added tomorrow is gated the
// day it lands: there is no list to keep in step and no handler that can
// forget.
//
// The gate has three states, and it reads the actor before the payload:
//
//   - not the MCP actor: nothing to do, the caller is a signed-in person and
//     is governed by the ordinary authorisation rules;
//   - the MCP actor with mcp.allow_mutation_tools off: 403, no state changes;
//   - the MCP actor with mutations on: the write still has to carry its
//     confirmation, or 422.
//
// The gate runs before the handler, so a refused write never reaches the
// database -- not even far enough to notice that the row it names is missing.
// An MCP caller asking for a resource that does not exist is told the gate
// closed rather than being told 404, which would say more about the
// database than about the permission.
func MCPMutationGate(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !IsMCP(c) || !isWriteMethod(c.Request.Method) {
			c.Next()
			return
		}
		if !cfg.MCP.AllowMutationTools {
			util.Error(c, http.StatusForbidden, "MCP_MUTATION_DISABLED", "MCP mutation tools are disabled", nil)
			c.Abort()
			return
		}
		if !requestConfirms(c) {
			util.Error(c, http.StatusUnprocessableEntity, "CONFIRM_REQUIRED", "confirm=true is required for MCP mutation tools", nil)
			c.Abort()
			return
		}
		c.Next()
	}
}

// isWriteMethod reports whether a method changes something. Reads are not
// gated: the MCP token is meant to read, and a flag that turned reading off
// too would be a different product.
func isWriteMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
		return true
	}
	return false
}

// requestConfirms reports whether the call carries its confirmation.
//
// Two places carry it, because the two are not interchangeable. A JSON body
// can hold a field, and that is what the MCP tools send. A multipart upload
// cannot: its body is the file, and there is no JSON field in it. So the
// query string is accepted as well, which works for any method and any
// content type without the server having to read the body at all.
//
// The query string is not a new idea in this codebase: the SSE endpoints
// already take their token there, for the same reason EventSource cannot
// carry a header.
func requestConfirms(c *gin.Context) bool {
	return queryConfirms(c) || bodyConfirms(c)
}

// queryConfirms reads the confirmation from the query string.
func queryConfirms(c *gin.Context) bool {
	return isTruthy(c.Query("confirm"))
}

// bodyConfirms reads the confirmation from a JSON request body, and puts the
// body back afterwards so the handler still sees it.
//
// A body that is not JSON is left untouched and unread: reading a multipart
// upload into memory only to discover it holds no JSON field would buffer the
// whole file for nothing.
func bodyConfirms(c *gin.Context) bool {
	if c.Request.Body == nil {
		return false
	}
	if contentType := c.GetHeader("Content-Type"); contentType != "" && !isJSONContentType(contentType) {
		return false
	}
	raw, err := c.GetRawData()
	// The body is restored either way: a handler that finds no body sees an
	// empty one, which is what it would have seen if the request had never
	// carried one.
	c.Request.Body = io.NopCloser(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	var payload struct {
		Confirm bool `json:"confirm"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false
	}
	return payload.Confirm
}

// isJSONContentType reports whether a content type names JSON.
func isJSONContentType(contentType string) bool {
	media := strings.TrimSpace(strings.ToLower(contentType))
	if index := strings.IndexByte(media, ';'); index >= 0 {
		media = strings.TrimSpace(media[:index])
	}
	return media == "application/json" || strings.HasSuffix(media, "+json")
}

// isTruthy reads a flag the way an operator writes one: "true", "1", "yes" or
// "on", in any case.
func isTruthy(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
