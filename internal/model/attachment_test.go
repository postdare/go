package model

import (
	"net/http"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// The allow list of the image types an issue may carry.
//
// It is the list that decides what may be stored and, because the stored
// content type is what the download response declares, what may be served
// back from this origin.
//
// The list is raster-only on purpose, and the reason is a security one: an
// SVG served from this origin can run script, and the session token lives in
// the browser's local storage. Accepting one would hand anyone who can file
// an issue a way to take over the account of anyone who reads it.
//
// The rejection test in the attachment layer covers the behaviour, but it
// covers it with one kind of SVG. This test covers the list itself, so the
// list cannot quietly grow a type that the behaviour test would not notice.
// ---------------------------------------------------------------------------

// TestTheAttachmentAllowListIsRasterOnly asserts that every type on the
// list is a raster format.
//
// A type that can execute is the failure this guards. The list is checked
// against what the standard library's sniffer can actually report, because
// a type the sniffer never produces can never be stored -- but it is still
// checked, because the list is what a reader trusts.
func TestTheAttachmentAllowListIsRasterOnly(t *testing.T) {
	allowed := AttachmentContentTypes()
	if len(allowed) == 0 {
		t.Fatal("the attachment allow list is empty")
	}

	for contentType, extension := range allowed {
		if !strings.HasPrefix(contentType, "image/") {
			t.Errorf("%s is on the allow list but is not an image type", contentType)
		}
		if strings.Contains(strings.ToLower(contentType), "svg") {
			t.Errorf("%s is on the allow list; an SVG can run script from this origin", contentType)
		}
		if !strings.HasPrefix(extension, ".") {
			t.Errorf("%s maps to %q, which is not an extension", contentType, extension)
		}
	}
}

// TestTheAllowListHoldsExactlyTheFourRasterFormats asserts the list itself,
// not just its shape.
//
// The four formats are the ones a screenshot arrives in. A type added here
// has to be a deliberate decision, so the list is pinned: adding one is a
// red test until somebody says why.
func TestTheAllowListHoldsExactlyTheFourRasterFormats(t *testing.T) {
	allowed := AttachmentContentTypes()

	want := map[string]string{
		"image/png":  ".png",
		"image/jpeg": ".jpg",
		"image/gif":  ".gif",
		"image/webp": ".webp",
	}
	if len(allowed) != len(want) {
		t.Fatalf("the allow list holds %d types, want %d: %v", len(allowed), len(want), allowed)
	}
	for contentType, extension := range want {
		got, listed := allowed[contentType]
		if !listed {
			t.Errorf("%s is not on the allow list any more", contentType)
			continue
		}
		if got != extension {
			t.Errorf("%s maps to %q, want %q", contentType, got, extension)
		}
	}
}

// TestNoSniffedTypeOutsideTheListIsAccepted is the other direction: whatever
// the sniffer reports for bytes that are not one of the four, the list must
// refuse.
//
// This is what makes the refusal a property of the list rather than of one
// hand-written SVG. A file whose bytes are a script, an archive or a
// renamed anything else is reported by the sniffer as some type that is not
// on the list, and the list must say no to it.
func TestNoSniffedTypeOutsideTheListIsAccepted(t *testing.T) {
	cases := map[string][]byte{
		"an svg":               []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"an svg with a prolog": []byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"a script":             []byte(`<!doctype html><script>alert(1)</script>`),
		"text":                 []byte("this is not an image"),
		"an archive":           []byte("PK\x03\x04rest of a zip file"),
		"a pdf":                []byte("%PDF-1.4\nrest of a pdf"),
	}

	for name, data := range cases {
		detected := http.DetectContentType(data)
		detected = strings.ToLower(strings.TrimSpace(strings.SplitN(detected, ";", 2)[0]))
		if extension := AttachmentExtension(detected); extension != "" {
			t.Errorf("%s is sniffed as %s and the list accepts it as %q", name, detected, extension)
		}
	}
}

// TestTheAllowListIsTheOnlyWayIn asserts that the extension of a stored file
// comes from the list.
//
// The stored file's extension is what the download response declares the
// type from. A type outside the list has no extension here, so a file
// cannot be stored under a name that would make the server serve it as
// something executable.
func TestTheAllowListIsTheOnlyWayIn(t *testing.T) {
	for _, contentType := range []string{
		"image/svg+xml",
		"image/svg",
		"text/xml",
		"application/xml",
		"text/html",
		"application/javascript",
		"text/plain",
		"application/octet-stream",
	} {
		if extension := AttachmentExtension(contentType); extension != "" {
			t.Errorf("%s gets the extension %q; the list must refuse it", contentType, extension)
		}
	}
}
