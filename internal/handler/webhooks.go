package handler

import (
	"crypto/subtle"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	appproject "github.com/hellodeveye/postdare-go/internal/app/project"
	appwebhook "github.com/hellodeveye/postdare-go/internal/app/webhook"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/util"
	"github.com/hellodeveye/postdare-go/internal/webhook"
)

func (h *Handler) ListWebhookEvents(c *gin.Context) {
	page, pageSize, offset := util.ParsePagination(c)
	filter := appwebhook.EventFilter{
		Provider:  c.Query("provider"),
		ProjectID: c.Query("project_id"),
	}
	events, total, err := h.Webhooks.ListEvents(c.Request.Context(), filter, pageSize, offset)
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.WEBHOOK_EVENT_LIST_FAILED, "Failed to list webhook events", nil)
		return
	}
	util.List(c, events, util.Pagination{Page: page, PageSize: pageSize, Total: total})
}

func (h *Handler) GetWebhookEvent(c *gin.Context) {
	id, ok := parseUintParam(c, "event_id")
	if !ok {
		return
	}
	event, err := h.Webhooks.LoadEvent(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusNotFound, apierr.WEBHOOK_EVENT_NOT_FOUND, "Webhook event not found", nil)
		return
	}
	util.OK(c, event)
}

func (h *Handler) HandleGiteeWebhook(c *gin.Context) {
	h.handleWebhook(c, model.GitProviderGitee, webhook.GiteeWebhookParser{})
}

func (h *Handler) HandleGitHubWebhook(c *gin.Context) {
	h.handleWebhook(c, model.GitProviderGitHub, webhook.GitHubWebhookParser{})
}

// handleWebhook takes an inbound push off the wire.
//
// The transport's share is small: read the payload, ask the protocol layer
// what it says and whether it is authentic, and put the answer on the wire.
// What a push means is the application layer's business.
func (h *Handler) handleWebhook(c *gin.Context, provider string, parser webhook.WebhookParser) {
	projectKey := c.Param("project_key")
	body, err := c.GetRawData()
	if err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_PAYLOAD, "Failed to read webhook payload", nil)
		return
	}
	// The protocol layer decides what the payload says and whether it is
	// authentic; the application layer decides what to do about it. The
	// project is resolved by the application layer, which owns it, and the
	// secret it holds is what the signature is checked against -- so the
	// check is handed over as a question and answered here.
	ev, parseErr := parser.Parse(c.Request.Header, body)
	if parseErr != nil {
		ev = &webhook.Event{Provider: webhook.GitProvider(provider), RawPayload: body}
	}
	verify := func(secret string) bool {
		valid := parser.VerifySignature(secret, c.Request.Header, body)
		if provider == model.GitProviderGitee && secret != "" {
			valid = valid || subtle.ConstantTimeCompare([]byte(c.Query("token")), []byte(secret)) == 1
		}
		return valid
	}

	decision, err := h.Webhooks.HandlePush(c.Request.Context(), appwebhook.Incoming{
		Provider:   provider,
		ProjectKey: projectKey,
		Body:       body,
		Event:      ev,
		Verify:     verify,
	})
	if err != nil {
		h.deployTaskError(c, err)
		return
	}
	if !decision.Handled {
		util.Accepted(c, gin.H{"handled": false, "ignored_reason": decision.IgnoredReason})
		return
	}
	util.Accepted(c, gin.H{"handled": true, "task": appproject.MaskTask(*decision.Task)})
}
