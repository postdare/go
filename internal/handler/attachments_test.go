package handler

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	"github.com/hellodeveye/postdare-go/internal/app/attachment"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/model"
	"github.com/hellodeveye/postdare-go/internal/service"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

func setupAttachmentTest(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.Board{}, &model.Issue{}, &model.User{}, &model.Attachment{}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.DataDir = t.TempDir()
	hub := sse.NewHub()
	h := &Handler{Config: cfg, Service: service.New(database, cfg, hub, zap.NewNop()), Attachments: attachment.New(database, cfg, zap.NewNop()), Hub: hub}
	router := gin.New()
	router.POST("/attachments", h.UploadAttachment)
	return database, router
}

// postAttachment uploads one file part named "file" and returns the response.
func postAttachment(t *testing.T, router *gin.Engine, filename string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/attachments", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	return res
}

func attachmentErrorCode(t *testing.T, res *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body %q: %v", res.Body.String(), err)
	}
	return body.Error.Code
}

// One byte past the cap is what the service refuses. The request body itself
// is capped a kilobyte higher, so the file has to stay just under that limit
// for the size check -- not the body reader -- to be the one that refuses it.
func oversizedAttachment(t *testing.T) []byte {
	t.Helper()
	content := make([]byte, attachment.MaxAttachmentBytes+1)
	copy(content, []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	return content
}

func TestUploadAttachmentRejectsOversizedFile(t *testing.T) {
	_, router := setupAttachmentTest(t)
	res := postAttachment(t, router, "huge.png", oversizedAttachment(t))
	if res.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", res.Code, res.Body.String())
	}
	if code := attachmentErrorCode(t, res); code != apierr.ATTACHMENT_TOO_LARGE {
		t.Fatalf("expected ATTACHMENT_TOO_LARGE, got %q", code)
	}
}

func TestUploadAttachmentRejectsUnsupportedType(t *testing.T) {
	_, router := setupAttachmentTest(t)
	res := postAttachment(t, router, "note.txt", []byte("this is not an image"))
	if res.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415, got %d: %s", res.Code, res.Body.String())
	}
	if code := attachmentErrorCode(t, res); code != apierr.ATTACHMENT_TYPE_UNSUPPORTED {
		t.Fatalf("expected ATTACHMENT_TYPE_UNSUPPORTED, got %q", code)
	}
}

func TestUploadAttachmentRejectsEmptyFile(t *testing.T) {
	_, router := setupAttachmentTest(t)
	res := postAttachment(t, router, "empty.png", nil)
	if res.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", res.Code, res.Body.String())
	}
	if code := attachmentErrorCode(t, res); code != apierr.ATTACHMENT_EMPTY {
		t.Fatalf("expected ATTACHMENT_EMPTY, got %q", code)
	}
}

// A database that will not take the row is the server's own failure. Telling
// the user their picture is too large sends them off to shrink an image that
// was never the problem, so this must not come back as a 413.
func TestUploadAttachmentReportsStorageFailureAsServerError(t *testing.T) {
	database, router := setupAttachmentTest(t)
	if err := database.Migrator().DropTable(&model.Attachment{}); err != nil {
		t.Fatal(err)
	}
	res := postAttachment(t, router, "shot.png", []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a})
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", res.Code, res.Body.String())
	}
	code := attachmentErrorCode(t, res)
	if code == apierr.ATTACHMENT_TOO_LARGE {
		t.Fatalf("a storage failure was reported as an oversized file: %q", code)
	}
	if code != apierr.ATTACHMENT_UPLOAD_FAILED {
		t.Fatalf("expected ATTACHMENT_UPLOAD_FAILED, got %q", code)
	}
}
