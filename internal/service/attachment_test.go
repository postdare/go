package service

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hellodeveye/postdare-go/internal/model"
)

func newAttachmentService(t *testing.T) *Service {
	t.Helper()
	svc := newTestService(t)
	if err := svc.DB.AutoMigrate(&model.Attachment{}); err != nil {
		t.Fatal(err)
	}
	svc.Config.DataDir = t.TempDir()
	return svc
}

// A one-pixel PNG: enough bytes for the sniffer to recognise the format.
func pngBytes() []byte {
	return []byte{
		0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a,
		0x00, 0x00, 0x00, 0x0d, 'I', 'H', 'D', 'R',
		0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
		0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
		0x89,
	}
}

func gifBytes() []byte { return append([]byte("GIF89a"), bytes.Repeat([]byte{0x00}, 16)...) }
func jpegBytes() []byte {
	return append([]byte{0xff, 0xd8, 0xff, 0xe0}, bytes.Repeat([]byte{0x00}, 16)...)
}

func webpBytes() []byte {
	data := []byte("RIFF")
	data = append(data, 0x20, 0x00, 0x00, 0x00)
	data = append(data, []byte("WEBPVP8 ")...)
	return append(data, bytes.Repeat([]byte{0x00}, 16)...)
}

func TestSaveAttachmentAcceptsRasterImages(t *testing.T) {
	svc := newAttachmentService(t)
	cases := map[string][]byte{"image/png": pngBytes(), "image/jpeg": jpegBytes(), "image/gif": gifBytes(), "image/webp": webpBytes()}
	for wantType, data := range cases {
		attachment, err := svc.SaveAttachment(context.Background(), bytes.NewReader(data), "shot.png", nil)
		if err != nil {
			t.Fatalf("%s: %v", wantType, err)
		}
		if attachment.ContentType != wantType {
			t.Fatalf("expected %s, got %s", wantType, attachment.ContentType)
		}
		if attachment.Size != int64(len(data)) {
			t.Fatalf("expected size %d, got %d", len(data), attachment.Size)
		}
		path := filepath.Join(svc.Config.AttachmentDir(), attachment.StoredName)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s: stored file missing: %v", wantType, err)
		}
	}
}

// An SVG served from this origin can run script, and the session token lives in
// the browser's storage, so accepting one would be an account takeover for
// anyone who opens the issue. This is the test that must never be relaxed.
func TestSaveAttachmentRejectsSVG(t *testing.T) {
	svc := newAttachmentService(t)
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if _, err := svc.SaveAttachment(context.Background(), bytes.NewReader(svg), "logo.svg", nil); err != ErrAttachmentType {
		t.Fatalf("expected ErrAttachmentType, got %v", err)
	}
	entries, err := os.ReadDir(svc.Config.AttachmentDir())
	if err == nil && len(entries) > 0 {
		t.Fatalf("a refused upload must not reach the disk, found %d files", len(entries))
	}
}

// The name and the declared type are both chosen by the uploader, so neither may
// decide what the file is served as -- only the bytes may.
func TestSaveAttachmentIgnoresClaimedNameAndType(t *testing.T) {
	svc := newAttachmentService(t)
	script := []byte("<!doctype html><script>alert(1)</script>")
	if _, err := svc.SaveAttachment(context.Background(), bytes.NewReader(script), "totally.png", nil); err != ErrAttachmentType {
		t.Fatalf("expected HTML named .png to be refused, got %v", err)
	}

	attachment, err := svc.SaveAttachment(context.Background(), bytes.NewReader(pngBytes()), "screenshot.jpg", nil)
	if err != nil {
		t.Fatal(err)
	}
	if attachment.ContentType != "image/png" || !strings.HasSuffix(attachment.StoredName, ".png") {
		t.Fatalf("expected the bytes to decide the type, got %s / %s", attachment.ContentType, attachment.StoredName)
	}
}

// The stored name is generated, so an upload name cannot choose where the bytes
// land or collide with another upload.
func TestSaveAttachmentGeneratesItsOwnStoredName(t *testing.T) {
	svc := newAttachmentService(t)
	first, err := svc.SaveAttachment(context.Background(), bytes.NewReader(pngBytes()), "../../etc/passwd", nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.SaveAttachment(context.Background(), bytes.NewReader(pngBytes()), "../../etc/passwd", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, attachment := range []*model.Attachment{first, second} {
		if strings.ContainsAny(attachment.StoredName, `/\`) || strings.Contains(attachment.StoredName, "..") {
			t.Fatalf("stored name is not a bare filename: %q", attachment.StoredName)
		}
	}
	if first.StoredName == second.StoredName {
		t.Fatalf("two uploads shared a stored name: %q", first.StoredName)
	}
	if first.Filename != "passwd" {
		t.Fatalf("expected the display name to be stripped to its base, got %q", first.Filename)
	}
}

func TestSaveAttachmentRejectsEmptyAndOversized(t *testing.T) {
	svc := newAttachmentService(t)
	if _, err := svc.SaveAttachment(context.Background(), bytes.NewReader(nil), "empty.png", nil); err != ErrAttachmentEmpty {
		t.Fatalf("expected ErrAttachmentEmpty, got %v", err)
	}
	huge := append(pngBytes(), bytes.Repeat([]byte{0x00}, MaxAttachmentBytes)...)
	if _, err := svc.SaveAttachment(context.Background(), bytes.NewReader(huge), "huge.png", nil); !errors.Is(err, ErrAttachmentTooLarge) {
		t.Fatalf("expected ErrAttachmentTooLarge, got %v", err)
	}
}

func TestOpenAttachmentConfinesPath(t *testing.T) {
	svc := newAttachmentService(t)
	attachment, err := svc.SaveAttachment(context.Background(), bytes.NewReader(pngBytes()), "shot.png", nil)
	if err != nil {
		t.Fatal(err)
	}
	loaded, data, err := svc.OpenAttachment(context.Background(), attachment.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ContentType != "image/png" || !bytes.Equal(data, pngBytes()) {
		t.Fatalf("unexpected attachment content")
	}

	// A row whose stored name has been tampered with must not read outside the
	// attachment directory.
	secret := filepath.Join(filepath.Dir(svc.Config.AttachmentDir()), "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.DB.Model(&model.Attachment{}).Where("id = ?", attachment.ID).Update("stored_name", "../secret.txt").Error; err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.OpenAttachment(context.Background(), attachment.ID); err != ErrAttachmentNotFound {
		t.Fatalf("expected a traversal to be refused, got %v", err)
	}

	if _, _, err := svc.OpenAttachment(context.Background(), 9999); err != ErrAttachmentNotFound {
		t.Fatalf("expected ErrAttachmentNotFound, got %v", err)
	}
}

func reloadAttachment(t *testing.T, svc *Service, id uint64) model.Attachment {
	t.Helper()
	var attachment model.Attachment
	if err := svc.DB.First(&attachment, id).Error; err != nil {
		t.Fatal(err)
	}
	return attachment
}

func countAttachments(t *testing.T, svc *Service, id uint64) int64 {
	t.Helper()
	var count int64
	if err := svc.DB.Model(&model.Attachment{}).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	return count
}
