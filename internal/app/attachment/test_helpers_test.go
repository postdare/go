package attachment

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// newTestService builds the application layer over a fresh database.
func newTestService(t *testing.T) *AttachmentService {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "postdare-go-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Attachment{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.DataDir = t.TempDir()
	return New(database, cfg, zap.NewNop())
}
