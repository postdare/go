package settings

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"gorm.io/gorm"
)

// newTestService builds the application layer over a fresh database.
func newTestService(t *testing.T) *SettingsService {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "postdare-go-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Setting{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.Server.Port = 8088
	cfg.Server.CORSOrigins = []string{"http://localhost:5173"}
	cfg.Deploy.LogDir = "/tmp/logs"
	cfg.Deploy.CommandTimeoutMinutes = 30
	cfg.MCP.Enabled = true
	cfg.MCP.APIToken = "please-change-this-token"
	return New(database, cfg)
}

// TestListSettingsIsOrderedByKey asserts that the settings come back in a
// stable order, because a reader scans them and a key that changes value
// keeps its place.
func TestListSettingsIsOrderedByKey(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for _, key := range []string{"zeta", "alpha", "middle"} {
		if err := svc.DB.Create(&model.Setting{Key: key, Value: "v"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	settings, err := svc.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, s := range settings {
		keys = append(keys, s.Key)
	}
	want := []string{"alpha", "middle", "zeta"}
	if len(keys) != len(want) {
		t.Fatalf("expected %d settings, got %d (%v)", len(want), len(keys), keys)
	}
	for i, key := range want {
		if keys[i] != key {
			t.Fatalf("expected order %v, got %v", want, keys)
		}
	}
}

// TestUpdateSettingCreatesThenUpdates asserts the upsert: a key that is not
// there is created, and the same key afterwards is updated in place.
func TestUpdateSettingCreatesThenUpdates(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	if err := svc.UpdateSetting(ctx, "theme", "dark"); err != nil {
		t.Fatal(err)
	}
	settings, err := svc.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings) != 1 || settings[0].Value != "dark" {
		t.Fatalf("expected the setting to be created with value dark, got %+v", settings)
	}
	created := settings[0]

	if err := svc.UpdateSetting(ctx, "theme", "light"); err != nil {
		t.Fatal(err)
	}
	settings, err = svc.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings) != 1 {
		t.Fatalf("expected the update not to add a row, got %+v", settings)
	}
	if settings[0].Value != "light" {
		t.Fatalf("expected the value to become light, got %q", settings[0].Value)
	}
	if settings[0].ID != created.ID {
		t.Fatalf("expected the same row to be updated (id %d), got id %d", created.ID, settings[0].ID)
	}
}

// TestUpdateSettingRefusesReadOnlyKeys asserts that the runtime and secret
// namespaces are refused, because the server reads those from config.yaml at
// startup and would keep using the old value.
func TestUpdateSettingRefusesReadOnlyKeys(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for _, key := range []string{
		"server.port",
		"database.dsn",
		"jwt.secret",
		"deploy.log_dir",
		"app_log.max_tail_lines",
		"mcp.api_token",
		"my.secret",
		"my_token",
		"JWT.Secret",
	} {
		if !IsReadOnly(key) {
			t.Errorf("%s should be read only", key)
		}
		if err := svc.UpdateSetting(ctx, key, "v"); err != ErrSettingReadOnly {
			t.Errorf("%s: expected ErrSettingReadOnly, got %v", key, err)
		}
	}
	settings, err := svc.ListSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings) != 0 {
		t.Fatalf("expected no settings to be stored, got %+v", settings)
	}
}

// TestUpdateSettingAllowsFreeFormKeys asserts that ordinary metadata is
// writable: the read-only rule is about the runtime, not about everything.
func TestUpdateSettingAllowsFreeFormKeys(t *testing.T) {
	svc := newTestService(t)
	ctx := context.Background()
	for _, key := range []string{"theme", "board.default_view", "notify.email"} {
		if IsReadOnly(key) {
			t.Errorf("%s should be writable", key)
		}
		if err := svc.UpdateSetting(ctx, key, "v"); err != nil {
			t.Errorf("%s: %v", key, err)
		}
	}
}
