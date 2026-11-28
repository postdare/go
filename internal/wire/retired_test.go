package wire

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// The package that used to hold the wiring is gone.
//
// internal/service held the attachment bookkeeping and then the wiring that
// builds the application layers. Both moved: the attachments into
// internal/app/attachment, the wiring into this package.
//
// A name that no longer names anything is a small thing to leave behind.
// It is worth a check because a reader who remembers internal/service will
// look for it, and because the check that keeps it gone is the same check
// that would catch it coming back.
//
// The check is on the source, not on the build: a package that exists but is
// imported by nothing is still a package, and the import path is what a
// reader would type.
// ---------------------------------------------------------------------------

// moduleRoot is the module's root directory, relative to this package.
const moduleRoot = "../.."

// The import path of the package that is gone.
//
// It is assembled from its parts rather than written out, because this file
// mentions it -- and a check that mentions the thing it forbids will find
// itself and fail forever. The check is about the import path as it appears
// in an import statement, which is what a reader would type.
var retiredServicePath = strings.Join([]string{
	"github.com/hellodeveye/postdare-go",
	"internal",
	"service",
}, "/")

// directoriesTheScanSkips are the directories that hold no Go source the
// server builds.
var directoriesTheScanSkips = map[string]bool{
	"web":          true,
	"docs":         true,
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"bin":          true,
	"data":         true,
}

// TestTheRetiredServicePackageIsGone asserts that nothing imports the package
// that used to hold the wiring.
//
// It reads every Go file in the module rather than only the ones the build
// compiles, so a file that is not part of the build yet -- a leftover, a
// draft -- is caught too.
func TestTheRetiredServicePackageIsGone(t *testing.T) {
	var offenders []string

	err := filepath.Walk(moduleRoot, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			name := info.Name()
			if path != moduleRoot && (strings.HasPrefix(name, ".") || directoriesTheScanSkips[name]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(source), retiredServicePath) {
			offenders = append(offenders, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk the module: %v", err)
	}

	if len(offenders) > 0 {
		t.Fatalf("these files still import the package that was retired:\n  %s\n"+
			"The wiring lives in internal/wire now, and the attachment bookkeeping in "+
			"internal/app/attachment. An import of the old path will not compile, and a file "+
			"that names it is a file a reader would follow.",
			strings.Join(offenders, "\n  "))
	}
}

// TestTheRetiredServiceDirectoryIsGone asserts that the directory itself is
// gone, not merely that nothing imports it.
//
// An empty package that nothing imports still compiles and still shows up in
// every listing of the tree. It is a place a reader would look for the
// attachment rules, and find nothing.
func TestTheRetiredServiceDirectoryIsGone(t *testing.T) {
	path := filepath.Join(moduleRoot, "internal", "service")
	info, err := os.Stat(path)
	if err == nil {
		t.Fatalf("%s still exists", path)
	}
	if !os.IsNotExist(err) {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info != nil {
		t.Fatalf("%s still exists", path)
	}
}

// TestTheAttachmentLayerIsWhereTheAttachmentRulesLive asserts that the
// attachment domain has a home of its own.
//
// The rules are the point of the move: the content type is sniffed out of
// the bytes, an SVG is refused, the name on disk is generated here. If they
// went back to being somebody else's business, the layers would be back to
// being one package with two jobs.
func TestTheAttachmentLayerIsWhereTheAttachmentRulesLive(t *testing.T) {
	path := filepath.Join(moduleRoot, "internal", "app", "attachment")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("the attachment application layer is missing: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("%s is not a directory", path)
	}

	// The rules themselves, checked by name, in the layer that owns them.
	source, err := os.ReadFile(filepath.Join(path, "attachment.go"))
	if err != nil {
		t.Fatalf("read the attachment layer: %v", err)
	}
	text := string(source)
	for _, rule := range []string{
		"func sniffImageType(",   // the content type is sniffed, not taken from the client
		"func randomStoredName(", // the name on disk is generated here
		"func safeDisplayName(",  // the display name is kept apart from the stored one
		"func attachmentPath(",   // the path is confined to the attachment directory
		"func (s *AttachmentService) SaveAttachment(",
		"func (s *AttachmentService) OpenAttachment(",
		"func (s *AttachmentService) BindAttachments(",
		"func (s *AttachmentService) DeleteAttachmentsForIssue(",
		"func (s *AttachmentService) SweepOrphanAttachments(",
	} {
		if !strings.Contains(text, rule) {
			t.Errorf("the attachment layer does not hold %s", rule)
		}
	}
}
