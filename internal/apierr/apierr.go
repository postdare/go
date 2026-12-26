// Package apierr holds the error codes the API answers with.
//
// A code is part of the contract with whoever reads it: a client branches on
// "PROJECT_NOT_FOUND", a script greps for it, a person's runbook names it.
// The string values here are therefore exactly the ones the server has always
// answered with, and they must not change.
//
// The codes were written as literals scattered across the handlers, which
// meant two things nobody wanted: nothing said a code could not be
// misspelled, and nothing said where the set of codes was. This package is
// that set, in one place.
//
// A test in internal/handler asserts that every error code passed to
// util.Error is defined here, so a new code has to be added to this file
// before it can reach a client. That is the whole point: the codes stop
// being free-floating text and become a list someone maintains.
package apierr

// General and validation codes.
const (
	ASSIGNEE_NOT_FOUND   = "ASSIGNEE_NOT_FOUND"
	CONFIRM_REQUIRED     = "CONFIRM_REQUIRED"
	INVALID_APP_LOG_PATH = "INVALID_APP_LOG_PATH"
	INVALID_CREDENTIALS  = "INVALID_CREDENTIALS"
	INVALID_ID           = "INVALID_ID"
	INVALID_PASSWORD     = "INVALID_PASSWORD"
	INVALID_PAYLOAD      = "INVALID_PAYLOAD"
	INVALID_PROJECT      = "INVALID_PROJECT"
	INVALID_REQUEST      = "INVALID_REQUEST"
	INVALID_SETTINGS     = "INVALID_SETTINGS"
	NOT_FOUND            = "NOT_FOUND"
	UNAUTHORIZED         = "UNAUTHORIZED"
)

// APP_LOG codes.
const (
	APP_LOG_NOT_CONFIGURED = "APP_LOG_NOT_CONFIGURED"
	APP_LOG_NOT_FOUND      = "APP_LOG_NOT_FOUND"
	APP_LOG_STREAM_FAILED  = "APP_LOG_STREAM_FAILED"
)

// ATTACHMENT codes.
const (
	ATTACHMENT_EMPTY            = "ATTACHMENT_EMPTY"
	ATTACHMENT_MISSING          = "ATTACHMENT_MISSING"
	ATTACHMENT_NOT_FOUND        = "ATTACHMENT_NOT_FOUND"
	ATTACHMENT_TOO_LARGE        = "ATTACHMENT_TOO_LARGE"
	ATTACHMENT_TYPE_UNSUPPORTED = "ATTACHMENT_TYPE_UNSUPPORTED"
	ATTACHMENT_UPLOAD_FAILED    = "ATTACHMENT_UPLOAD_FAILED"
)

// BOARD codes.
const (
	BOARD_DELETE_FAILED = "BOARD_DELETE_FAILED"
	BOARD_HAS_ISSUES    = "BOARD_HAS_ISSUES"
	BOARD_KEY_INVALID   = "BOARD_KEY_INVALID"
	BOARD_KEY_TAKEN     = "BOARD_KEY_TAKEN"
	BOARD_LIST_FAILED   = "BOARD_LIST_FAILED"
	BOARD_NAME_REQUIRED = "BOARD_NAME_REQUIRED"
	BOARD_NOT_FOUND     = "BOARD_NOT_FOUND"
	BOARD_UPDATE_FAILED = "BOARD_UPDATE_FAILED"
)

// COMMENT codes.
const (
	COMMENT_BODY_REQUIRED = "COMMENT_BODY_REQUIRED"
	COMMENT_FORBIDDEN     = "COMMENT_FORBIDDEN"
	COMMENT_LIST_FAILED   = "COMMENT_LIST_FAILED"
	COMMENT_NOT_FOUND     = "COMMENT_NOT_FOUND"
	COMMENT_TOO_LONG      = "COMMENT_TOO_LONG"
	COMMENT_WRITE_FAILED  = "COMMENT_WRITE_FAILED"
)

// DEPLOY_TASK codes.
const (
	DEPLOY_TASK_CREATE_FAILED  = "DEPLOY_TASK_CREATE_FAILED"
	DEPLOY_TASK_LIST_FAILED    = "DEPLOY_TASK_LIST_FAILED"
	DEPLOY_TASK_NOT_CANCELABLE = "DEPLOY_TASK_NOT_CANCELABLE"
	DEPLOY_TASK_NOT_FOUND      = "DEPLOY_TASK_NOT_FOUND"
)

// ISSUE codes.
const (
	ISSUE_LIST_FAILED      = "ISSUE_LIST_FAILED"
	ISSUE_NOT_FOUND        = "ISSUE_NOT_FOUND"
	ISSUE_PRIORITY_INVALID = "ISSUE_PRIORITY_INVALID"
	ISSUE_STATUS_INVALID   = "ISSUE_STATUS_INVALID"
	ISSUE_TITLE_REQUIRED   = "ISSUE_TITLE_REQUIRED"
	ISSUE_UPDATE_FAILED    = "ISSUE_UPDATE_FAILED"
	ISSUE_WRITE_FAILED     = "ISSUE_WRITE_FAILED"
)

// LABEL codes.
const (
	LABEL_LIST_FAILED = "LABEL_LIST_FAILED"
)

// LOG codes.
const (
	LOG_NOT_FOUND = "LOG_NOT_FOUND"
)

// MCP codes.
const (
	MCP_ACCEPT_UNSUPPORTED           = "MCP_ACCEPT_UNSUPPORTED"
	MCP_BODY_TOO_LARGE               = "MCP_BODY_TOO_LARGE"
	MCP_BODY_UNREADABLE              = "MCP_BODY_UNREADABLE"
	MCP_METHOD_NOT_ALLOWED           = "MCP_METHOD_NOT_ALLOWED"
	MCP_MUTATION_DISABLED            = "MCP_MUTATION_DISABLED"
	MCP_ORIGIN_REJECTED              = "MCP_ORIGIN_REJECTED"
	MCP_PROTOCOL_VERSION_UNSUPPORTED = "MCP_PROTOCOL_VERSION_UNSUPPORTED"
	MCP_TOKEN_REQUIRED               = "MCP_TOKEN_REQUIRED"
)

// PASSWORD codes.
const (
	PASSWORD_CHANGE_REQUIRED = "PASSWORD_CHANGE_REQUIRED"
	PASSWORD_UPDATE_FAILED   = "PASSWORD_UPDATE_FAILED"
)

// PROJECT codes.
const (
	PROJECT_CREATE_FAILED   = "PROJECT_CREATE_FAILED"
	PROJECT_DELETE_FAILED   = "PROJECT_DELETE_FAILED"
	PROJECT_DEPLOY_RUNNING  = "PROJECT_DEPLOY_RUNNING"
	PROJECT_HAS_ACTIVE_TASK = "PROJECT_HAS_ACTIVE_TASK"
	PROJECT_LIST_FAILED     = "PROJECT_LIST_FAILED"
	PROJECT_NOT_FOUND       = "PROJECT_NOT_FOUND"
	PROJECT_UPDATE_FAILED   = "PROJECT_UPDATE_FAILED"
	REPO_URL_NOT_CONFIGURED = "REPO_URL_NOT_CONFIGURED"
	INVALID_REF_TYPE        = "INVALID_REF_TYPE"
)

// RECENT codes.
const (
	RECENT_TASKS_FAILED = "RECENT_TASKS_FAILED"
)

// REPORT codes.
const (
	REPORT_LIST_FAILED         = "REPORT_LIST_FAILED"
	REPORT_LOAD_FAILED         = "REPORT_LOAD_FAILED"
	REPORT_NOT_FOUND           = "REPORT_NOT_FOUND"
	REPORT_SHARE_FAILED        = "REPORT_SHARE_FAILED"
	REPORT_SHARE_REVOKE_FAILED = "REPORT_SHARE_REVOKE_FAILED"
	REPORT_TOKEN_REQUIRED      = "REPORT_TOKEN_REQUIRED"
)

// ROLLBACK codes.
const (
	ROLLBACK_CMD_REQUIRED = "ROLLBACK_CMD_REQUIRED"
)

// SERVICE codes.
const (
	SERVICE_SHUTTING_DOWN = "SERVICE_SHUTTING_DOWN"
)

// SETTING codes.
const (
	SETTING_READ_ONLY     = "SETTING_READ_ONLY"
	SETTING_UPDATE_FAILED = "SETTING_UPDATE_FAILED"
)

// STAGE codes.
const (
	STAGE_LIST_FAILED = "STAGE_LIST_FAILED"
)

// TASK codes.
const (
	TASK_CANCEL_FAILED = "TASK_CANCEL_FAILED"
)

// TOKEN codes.
const (
	TOKEN_CREATE_FAILED = "TOKEN_CREATE_FAILED"
)

// USER codes.
const (
	USER_LIST_FAILED = "USER_LIST_FAILED"
)

// WEBHOOK codes.
const (
	WEBHOOK_EVENT_LIST_FAILED = "WEBHOOK_EVENT_LIST_FAILED"
	WEBHOOK_EVENT_NOT_FOUND   = "WEBHOOK_EVENT_NOT_FOUND"
)

// WEB_UI codes.
const (
	WEB_UI_FILE_NOT_FOUND = "WEB_UI_FILE_NOT_FOUND"
	WEB_UI_UNAVAILABLE    = "WEB_UI_UNAVAILABLE"
)

// All is every code defined in this package.
//
// The handler test uses it to assert that the codes the server answers with
// are a subset of this set: a code that is not here was never defined, so
// it was a free-floating literal that nobody wrote down.
var All = map[string]bool{
	APP_LOG_NOT_CONFIGURED:           true,
	APP_LOG_NOT_FOUND:                true,
	APP_LOG_STREAM_FAILED:            true,
	ASSIGNEE_NOT_FOUND:               true,
	ATTACHMENT_EMPTY:                 true,
	ATTACHMENT_MISSING:               true,
	ATTACHMENT_NOT_FOUND:             true,
	ATTACHMENT_TOO_LARGE:             true,
	ATTACHMENT_TYPE_UNSUPPORTED:      true,
	ATTACHMENT_UPLOAD_FAILED:         true,
	BOARD_DELETE_FAILED:              true,
	BOARD_HAS_ISSUES:                 true,
	BOARD_KEY_INVALID:                true,
	BOARD_KEY_TAKEN:                  true,
	BOARD_LIST_FAILED:                true,
	BOARD_NAME_REQUIRED:              true,
	BOARD_NOT_FOUND:                  true,
	BOARD_UPDATE_FAILED:              true,
	COMMENT_BODY_REQUIRED:            true,
	COMMENT_FORBIDDEN:                true,
	COMMENT_LIST_FAILED:              true,
	COMMENT_NOT_FOUND:                true,
	COMMENT_TOO_LONG:                 true,
	COMMENT_WRITE_FAILED:             true,
	CONFIRM_REQUIRED:                 true,
	DEPLOY_TASK_CREATE_FAILED:        true,
	DEPLOY_TASK_LIST_FAILED:          true,
	DEPLOY_TASK_NOT_CANCELABLE:       true,
	DEPLOY_TASK_NOT_FOUND:            true,
	INVALID_APP_LOG_PATH:             true,
	INVALID_CREDENTIALS:              true,
	INVALID_ID:                       true,
	INVALID_PASSWORD:                 true,
	INVALID_PAYLOAD:                  true,
	INVALID_PROJECT:                  true,
	INVALID_REQUEST:                  true,
	INVALID_SETTINGS:                 true,
	ISSUE_LIST_FAILED:                true,
	ISSUE_NOT_FOUND:                  true,
	ISSUE_PRIORITY_INVALID:           true,
	ISSUE_STATUS_INVALID:             true,
	ISSUE_TITLE_REQUIRED:             true,
	ISSUE_UPDATE_FAILED:              true,
	ISSUE_WRITE_FAILED:               true,
	LABEL_LIST_FAILED:                true,
	LOG_NOT_FOUND:                    true,
	MCP_ACCEPT_UNSUPPORTED:           true,
	MCP_BODY_TOO_LARGE:               true,
	MCP_BODY_UNREADABLE:              true,
	MCP_METHOD_NOT_ALLOWED:           true,
	MCP_MUTATION_DISABLED:            true,
	MCP_ORIGIN_REJECTED:              true,
	MCP_PROTOCOL_VERSION_UNSUPPORTED: true,
	MCP_TOKEN_REQUIRED:               true,
	NOT_FOUND:                        true,
	PASSWORD_CHANGE_REQUIRED:         true,
	PASSWORD_UPDATE_FAILED:           true,
	PROJECT_CREATE_FAILED:            true,
	PROJECT_DELETE_FAILED:            true,
	PROJECT_DEPLOY_RUNNING:           true,
	PROJECT_HAS_ACTIVE_TASK:          true,
	PROJECT_LIST_FAILED:              true,
	PROJECT_NOT_FOUND:                true,
	PROJECT_UPDATE_FAILED:            true,
	REPO_URL_NOT_CONFIGURED:          true,
	INVALID_REF_TYPE:                 true,
	RECENT_TASKS_FAILED:              true,
	REPORT_LIST_FAILED:               true,
	REPORT_LOAD_FAILED:               true,
	REPORT_NOT_FOUND:                 true,
	REPORT_SHARE_FAILED:              true,
	REPORT_SHARE_REVOKE_FAILED:       true,
	REPORT_TOKEN_REQUIRED:            true,
	ROLLBACK_CMD_REQUIRED:            true,
	SERVICE_SHUTTING_DOWN:            true,
	SETTING_READ_ONLY:                true,
	SETTING_UPDATE_FAILED:            true,
	STAGE_LIST_FAILED:                true,
	TASK_CANCEL_FAILED:               true,
	TOKEN_CREATE_FAILED:              true,
	UNAUTHORIZED:                     true,
	USER_LIST_FAILED:                 true,
	WEBHOOK_EVENT_LIST_FAILED:        true,
	WEBHOOK_EVENT_NOT_FOUND:          true,
	WEB_UI_FILE_NOT_FOUND:            true,
	WEB_UI_UNAVAILABLE:               true,
}
