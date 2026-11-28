package wire

import (
	"bytes"
	"context"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/app/attachment"
	"github.com/hellodeveye/postdare-go/internal/app/board"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// The implementation side of the board layer's Attachments port is the
// attachment application layer.
//
// This is a compile-time assertion: if the port's shape and the
// implementation's shape ever drift apart, the build stops here rather than
// at some call site that happens to pass the wrong thing. The runtime
// assertion below checks the other half -- that the board layer is handed
// the very layer the server built, and not one of its own.
var _ board.Attachments = (*attachment.AttachmentService)(nil)

// newTestServer builds the assembled server over a fresh database.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "postdare-go-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Board{}, &model.Issue{}, &model.User{}, &model.Attachment{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.DataDir = t.TempDir()
	cfg.Deploy.LogDir = t.TempDir()
	return New(database, cfg, sse.NewHub(), zap.NewNop())
}

// The layers that borrow from one another are wired to each other and not to
// themselves: the deploy pipeline captures reports, the report layer records
// its capture on a deploy stage, the board layer borrows the attachment
// bookkeeping, and the webhook layer borrows the deploy pipeline.
//
// This is the wiring that has no other home. The layers cannot build each
// other -- the task layer and the report layer each need the other to exist
// first -- so it is done here, and a mistake here is invisible: the code
// compiles, the server starts, and the feature quietly does nothing.
func TestLayersAreWiredToEachOther(t *testing.T) {
	srv := newTestServer(t)

	if srv.Tasks.Reports != srv.Reports {
		t.Fatal("the deploy pipeline does not capture reports")
	}
	if srv.Reports.Stages != srv.Tasks {
		t.Fatal("the report layer does not record its capture on a deploy stage")
	}
	if srv.Reports.Deploy != srv.Tasks {
		t.Fatal("the report layer does not ask the deploy what commits it covers")
	}
	if srv.Board.Attachments != srv.Attachments {
		t.Fatal("the board layer does not borrow the attachment bookkeeping")
	}
	if srv.Webhooks.Deploys != srv.Tasks {
		t.Fatal("the webhook layer does not borrow the deploy pipeline")
	}
}

// Every layer is built over the same database, configuration and hub, so a
// layer that was handed the wrong one would read a different server's rows.
func TestLayersShareOneDatabaseAndConfiguration(t *testing.T) {
	srv := newTestServer(t)

	if srv.Board.DB != srv.DB || srv.Tasks.DB != srv.DB || srv.Attachments.DB != srv.DB {
		t.Fatal("the layers do not share one database")
	}
	if srv.Tasks.Config != srv.Config || srv.Attachments.Config != srv.Config {
		t.Fatal("the layers do not share one configuration")
	}
	if srv.Board.Hub != srv.Hub || srv.Tasks.Hub != srv.Hub {
		t.Fatal("the layers do not share one hub")
	}
}

// The board layer asks the attachment layer to bind an image to the issue
// whose description refers to it. The wiring above is only worth anything if
// the port actually reaches the attachment rules, so one image is bound and
// the row is read back.
func TestTheAttachmentPortReachesTheAttachmentRules(t *testing.T) {
	srv := newTestServer(t)

	attachment, err := srv.Attachments.SaveAttachment(context.Background(), bytes.NewReader(pngBytes()), "shot.png", nil)
	if err != nil {
		t.Fatal(err)
	}
	srv.Board.BindIssueAttachments(context.Background(), 42, "![shot](/api/v1/attachments/"+itoa(attachment.ID)+")")

	var stored model.Attachment
	if err := srv.DB.First(&stored, attachment.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.IssueID == nil || *stored.IssueID != 42 {
		t.Fatalf("expected the image to be bound to issue 42, got %#v", stored.IssueID)
	}
}

// pngBytes is a one-pixel PNG: enough bytes for the sniffer to recognise the
// format.
func pngBytes() []byte {
	return []byte{
		0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89,
	}
}

// itoa renders an id for the markdown an issue description carries.
func itoa(value uint64) string {
	return strconv.FormatUint(value, 10)
}
