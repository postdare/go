package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/config"
	"github.com/hellodeveye/postdare-go/internal/service"
	"github.com/hellodeveye/postdare-go/internal/sse"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

// GET /api/v1/version is the one endpoint a client can call before it has a
// token, so it is the endpoint a probe is most likely to point at. Its
// answer is flat -- {"version": ..., "go": ...} -- and clients read the
// top-level fields.
//
// That shape is a contract, and a contract that only lives in a comment is
// a contract that gets broken by a well-meaning refactor. The envelope
// refactor moved this endpoint into the envelope and the answer a probe
// reads became null; nothing failed, because the envelope test had an
// allowlist entry rather than a shape assertion.
//
// So the shape is asserted here: the two fields are at the top level, and
// there is no "data" wrapper around them.
func TestVersionEndpointAnswersFlat(t *testing.T) {
	gin.SetMode(gin.TestMode)
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	hub := sse.NewHub()
	router := gin.New()
	RegisterRoutes(router, &Handler{
		DB:         database,
		Config:     cfg,
		Service:    service.New(database, cfg, hub, zap.NewNop()),
		Hub:        hub,
		AppVersion: "1.2.3",
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/version", nil))

	if recorder.Code != http.StatusOK {
		t.Fatalf("version: got %d %s, want 200", recorder.Code, recorder.Body.String())
	}

	var body map[string]interface{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("version: %v (%s)", err, recorder.Body.String())
	}

	if got := body["version"]; got != "1.2.3" {
		t.Errorf("version: top-level version is %v, want %q; the body is %s", got, "1.2.3", recorder.Body.String())
	}
	if got := body["go"]; got != runtime.Version() {
		t.Errorf("version: top-level go is %v, want %q; the body is %s", got, runtime.Version(), recorder.Body.String())
	}
	if _, wrapped := body["data"]; wrapped {
		t.Errorf("version: the answer is wrapped in an envelope: %s", recorder.Body.String())
	}
}
