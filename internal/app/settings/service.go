// Package settings is the application layer for the settings domain: the
// metadata a person may store through the API, and the rule that decides
// which of it they may change.
//
// It knows nothing about HTTP. The handler under internal/handler keeps the
// transport -- parse the request, call here, wrap the answer -- so the same
// questions can also be asked by a caller that is not a web request.
//
// The settings this package stores are free-form metadata. The values that
// actually run the server -- the port, the JWT secret, the MCP token, the
// deploy log directory -- come from config.yaml and are read at startup, so
// changing one of them here would be a lie: the API would answer with a value
// the server is not using. That is what ErrSettingReadOnly is for.
package settings

import (
	"context"
	"errors"
	"strings"

	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrSettingReadOnly answers an attempt to write a setting that lives in
// config.yaml rather than in the database.
var ErrSettingReadOnly = errors.New("setting is read only")

// SettingsService holds the rules and the queries that decide what the
// settings are.
//
// The configuration is part of the service because the answer to "what are the
// settings" is half configuration and half database, and the rule about which
// half may be written is a rule about the two together.
type SettingsService struct {
	DB     *gorm.DB
	Config *config.Config
}

// New builds the application layer over a database and the configuration the
// server booted with.
func New(database *gorm.DB, cfg *config.Config) *SettingsService {
	return &SettingsService{DB: database, Config: cfg}
}

// readOnlyPrefixes are the namespaces config.yaml owns. A key under one of
// them describes how the server runs, and the server reads it at startup, so
// storing a different value in the database would change nothing.
var readOnlyPrefixes = []string{
	"server.",
	"database.",
	"jwt.",
	"deploy.",
	"app_log.",
	"mcp.",
}

// isReadOnly reports whether a setting may be written through the API.
//
// Two things make a key read only. The first is its namespace: the
// server.*, database.*, jwt.*, deploy.*, app_log.* and mcp.* prefixes are
// the ones config.yaml owns. The second is its name: a key that says
// "secret" or "token" anywhere in it names a credential, and a credential
// that is stored in a table anybody can read is a credential that leaks.
//
// The comparison is on the lower-cased key, so "JWT.Secret" is caught by the
// same rule as "jwt.secret".
//
// The rule is package-private because it is the package's own: the caller
// asks whether a setting may be written by trying to write it, and the
// refusal comes back as ErrSettingReadOnly. A caller that wants to ask the
// question first has no need for the answer to be spelled out here.
func isReadOnly(key string) bool {
	lower := strings.ToLower(key)
	if strings.Contains(lower, "secret") || strings.Contains(lower, "token") {
		return true
	}
	for _, prefix := range readOnlyPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// listSettings returns the stored settings, ordered by key.
//
// The order is by key and not by insertion, because the settings are a set of
// named values rather than a log: a reader wants them in a stable order they
// can scan, and a key that changes value keeps its place in it.
func (s *SettingsService) listSettings(ctx context.Context) ([]model.Setting, error) {
	var settings []model.Setting
	err := s.DB.WithContext(ctx).Order(clause.OrderByColumn{Column: clause.Column{Name: "key"}}).Find(&settings).Error
	return settings, err
}

// UpdateSetting stores one setting.
//
// A key that is already there is updated, a key that is not is created: one
// call is both, which is what the API has always done.
//
// The value is written as given, including an empty one. Storing an empty
// value is how a setting is cleared, and it is not the same as not touching
// the key: an empty value leaves the row as it was, because the update only
// writes the fields that are set.
//
// A key that names a runtime value or a credential is refused with
// ErrSettingReadOnly, because the server reads those from config.yaml at
// startup and would keep using the old value.
func (s *SettingsService) UpdateSetting(ctx context.Context, key string, value string) error {
	if isReadOnly(key) {
		return ErrSettingReadOnly
	}
	setting := model.Setting{Key: key, Value: value}
	return s.DB.WithContext(ctx).Where("`key` = ?", key).Assign(setting).FirstOrCreate(&setting).Error
}
