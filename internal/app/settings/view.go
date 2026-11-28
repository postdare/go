package settings

import (
	"context"

	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
)

// SettingsView is the settings as the API answers them: the runtime
// configuration the server is actually using, and the stored metadata.
//
// The fields are written in the order encoding/json writes a map's keys in,
// which is dictionary order, because the answer used to be a map. A struct is
// written in declaration order instead, so the declaration order has to match
// that dictionary order for the response body to stay byte for byte what it
// was.
//
// AppLog is the configuration's own struct, which carries only yaml tags and
// so is written by encoding/json under its Go field names. It is left as it
// is rather than restated here, so that what a reader sees is what the
// configuration holds.
type SettingsView struct {
	AppLog   config.AppLogConfig `json:"app_log"`
	Deploy   DeployView          `json:"deploy"`
	MCP      MCPView             `json:"mcp"`
	Server   ServerView          `json:"server"`
	Settings []model.Setting     `json:"settings"`
}

// ServerView is the part of the configuration that describes the listener.
type ServerView struct {
	CORSOrigins []string `json:"cors_origins"`
	Port        int      `json:"port"`
}

// DeployView is the part of the configuration that describes the deploys.
type DeployView struct {
	CommandTimeoutMinutes int    `json:"command_timeout_minutes"`
	LogDir                string `json:"log_dir"`
}

// MCPView is the part of the configuration that describes the MCP server.
//
// The API token is the raw value. Masking it is the transport's business, the
// same way masking a project's webhook secret is: the value belongs to the
// server, and what a reader gets to see is decided where the answer is
// written.
type MCPView struct {
	AllowMutationTools bool   `json:"allow_mutation_tools"`
	APIToken           string `json:"api_token"`
	Enabled            bool   `json:"enabled"`
}

// View assembles the settings as the API answers them.
//
// The runtime half comes from the configuration the server booted with, so it
// is what the server is actually using rather than what somebody once asked
// for. The stored half comes from the database.
//
// A read of the stored half that fails leaves it out rather than failing the
// whole answer: the runtime half is still worth showing. This is the
// behaviour the API has always had, and a settings page that shows nothing
// because one row could not be read is worse than one that shows the
// configuration and no metadata.
//
// The error is dropped on purpose, and so is whatever the failed read left
// behind. A read that failed before it scanned anything leaves the slice
// empty, and the answer then carries no stored settings at all rather than
// an empty list, which is what the API has always answered.
func (s *SettingsService) View(ctx context.Context) SettingsView {
	stored, _ := s.ListSettings(ctx)
	return SettingsView{
		AppLog: s.Config.AppLog,
		Deploy: DeployView{
			CommandTimeoutMinutes: s.Config.Deploy.CommandTimeoutMinutes,
			LogDir:                s.Config.Deploy.LogDir,
		},
		MCP: MCPView{
			AllowMutationTools: s.Config.MCP.AllowMutationTools,
			APIToken:           s.Config.MCP.APIToken,
			Enabled:            s.Config.MCP.Enabled,
		},
		Server: ServerView{
			CORSOrigins: s.Config.Server.CORSOrigins,
			Port:        s.Config.Server.Port,
		},
		Settings: stored,
	}
}
