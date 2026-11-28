// Package attachment is the application layer for the attachment domain: the
// images an issue refers to, where they are stored, and the bookkeeping that
// ties them to an issue and takes them away with it.
//
// It knows nothing about HTTP. The handler under internal/handler keeps the
// transport -- read the upload, call here, wrap the answer -- so the same
// rules apply to a caller that is not a web request.
//
// The domain is small but not trivial, because an upload is bytes a stranger
// chose and a name that stranger chose as well. Everything here treats both
// as untrusted: the content type is sniffed out of the bytes, the name on
// disk is generated here, and the name the uploader gave is kept apart from
// both, for the alt text and the download name only.
package attachment

import (
	"errors"
	"time"

	"github.com/hellodeveye/postdare-go/internal/config"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

var (
	// ErrAttachmentNotFound answers a request for an attachment that is not
	// there.
	ErrAttachmentNotFound = errors.New("attachment not found")
	// ErrAttachmentType answers an upload whose bytes are not one of the
	// allowed raster formats.
	ErrAttachmentType = errors.New("attachment must be a PNG, JPEG, GIF or WebP image")
	// ErrAttachmentEmpty answers an upload with no bytes in it.
	ErrAttachmentEmpty = errors.New("attachment is empty")
	// ErrAttachmentTooLarge is the one upload failure the caller can act on:
	// the bytes are over the cap, so the user has to send a smaller image.
	// Every other failure -- a read error, a directory that cannot be
	// created, a write that fails, a database that refuses the row -- is the
	// server's fault and must never be reported as the user's.
	ErrAttachmentTooLarge = errors.New("attachment is larger than the allowed size")
)

// MaxAttachmentBytes caps one upload. Screenshots are the case this exists for,
// and a screenshot that does not fit in 10MB is a screen recording.
const MaxAttachmentBytes = 10 << 20

// OrphanAttachmentAge is how long an upload may stay unbound before it is swept.
// An image is uploaded while its issue is still being written, so a row with no
// issue is normal for minutes; a day later it means the issue was never saved.
const OrphanAttachmentAge = 24 * time.Hour

// AttachmentService holds the rules about the images an issue carries: where
// they are stored, how they are named, and how they are bound to an issue. It
// is the one place that knows how an attachment is put together.
type AttachmentService struct {
	DB     *gorm.DB
	Config *config.Config
	Logger *zap.Logger
}

// New builds the application layer over a database, the configuration that
// says where the files live, and the logger it reports through.
func New(database *gorm.DB, cfg *config.Config, logger *zap.Logger) *AttachmentService {
	if logger == nil {
		logger = zap.NewNop()
	}
	return &AttachmentService{DB: database, Config: cfg, Logger: logger}
}
