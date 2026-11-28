package middleware

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/hellodeveye/postdare-go/internal/apierr"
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
//
// A handful of routes are exempt, and the exemptions are named routes, not
// methods or prefixes: see gateExempt.
func MCPMutationGate(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !IsMCP(c) || !isWriteMethod(c.Request.Method) || isGateExempt(c) {
			c.Next()
			return
		}
		if !cfg.MCP.AllowMutationTools {
			util.Error(c, http.StatusForbidden, apierr.MCP_MUTATION_DISABLED, "MCP mutation tools are disabled", nil)
			c.Abort()
			return
		}
		if !requestConfirms(c) {
			util.Error(c, http.StatusUnprocessableEntity, apierr.CONFIRM_REQUIRED, "confirm=true is required for MCP mutation tools", nil)
			c.Abort()
			return
		}
		c.Next()
	}
}

// gateExempt names the write routes the gate does not close, and why.
//
// The exemption is by exact route, not by method and not by prefix. A
// prefix exemption -- "/api/v1/auth" -- would silently open every route
// under /auth that is added tomorrow, which is the opposite of what a gate
// is for. An exact route can only exempt the route that was thought about,
// so the list is read one entry at a time.
//
// The two entries here are the two routes where the gate would be wrong
// rather than merely strict:
//
//   - POST /api/v1/auth/logout has no side effect. It answers {"ok": true}
//     and revokes nothing: the JWT is stateless and the server keeps no
//     session to delete. Refusing it as a "mutation" refuses an operation
//     that changes nothing, which is a false refusal of a harmless call.
//
//   - PUT /api/v1/auth/password is a user-credential route. The MCP actor
//     has no user id, so the handler answers 401 UNAUTHORIZED however it is
//     reached. Gating it would not protect anything -- the answer is the
//     same either way -- it would only replace the error a client already
//     handles (401 UNAUTHORIZED) with one it does not (403
//     MCP_MUTATION_DISABLED). The error code and status of an existing
//     route are part of its contract, and the gate must not change them.
//
// Everything else on the secured group is gated, including every route that
// changes a row.
var gateExempt = map[string]string{
	"POST /api/v1/auth/logout":  "No side effect: the JWT is stateless and the server keeps no session to revoke. Refusing a call that changes nothing is a false refusal.",
	"PUT /api/v1/auth/password": "The MCP actor has no user id, so the handler answers 401 UNAUTHORIZED either way. Gating it would change the error code of an existing route without protecting anything.",
}

// GateExemptRoutes returns the routes the MCP write gate does not close, and
// the reason for each.
//
// It exists so the gate's exemptions can be checked from the outside: a
// sweep test can assert that the exempt set is exactly the two routes it
// expects, so a third exemption cannot be added without a red test.
func GateExemptRoutes() map[string]string {
	exempt := make(map[string]string, len(gateExempt))
	for route, reason := range gateExempt {
		exempt[route] = reason
	}
	return exempt
}

// isGateExempt reports whether the request names one of the exempt routes.
//
// The route is matched by the path gin resolved for the request, so it is
// the registered route pattern and not whatever the caller typed. That
// makes the match exact: there is no prefix and no pattern matching to get
// wrong.
func isGateExempt(c *gin.Context) bool {
	path := c.FullPath()
	if path == "" {
		// No route matched, so there is nothing to exempt. The request is
		// about to be answered 404 by the router.
		return false
	}
	_, exempt := gateExempt[c.Request.Method+" "+path]
	return exempt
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
