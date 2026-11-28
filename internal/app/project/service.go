// Package project is the application layer for the project domain: the rules
// that decide what a project may look like, the queries that read one, and the
// transaction that retires one.
//
// It knows nothing about HTTP. The handlers under internal/handler keep the
// transport -- parse the request, call here, wrap the answer -- so the same
// questions can also be asked by a caller that is not a web request.
package project

import (
	"errors"

	"gorm.io/gorm"
)

var (
	// ErrProjectNotFound answers a request for a project that is not there.
	ErrProjectNotFound = errors.New("project not found")
	// ErrProjectHasActiveTask answers a delete of a project that is still
	// deploying: a pending or running task is a deployment in progress, and
	// retiring the project underneath it would leave the task pointing at
	// nothing.
	ErrProjectHasActiveTask = errors.New("project has pending or running deploy task")
)

// InvalidProjectError answers a payload the project's own rules refuse.
//
// It carries the rule's own words, so the caller can show the message as it
// was written rather than a generic "invalid project". A refusal and a
// failure to write are different answers: one is the client's fault, the
// other is the server's, and only one of them is worth retrying.
type InvalidProjectError struct {
	Message string
}

// Error is the rule's message, unchanged.
func (e *InvalidProjectError) Error() string {
	return e.Message
}

// invalidProject wraps a rule's error so the caller can tell a refusal from a
// failure to write.
func invalidProject(err error) error {
	return &InvalidProjectError{Message: err.Error()}
}

// ProjectService holds the rules and the queries that decide what a project
// is. It is the one place that knows how a project is put together.
type ProjectService struct {
	DB *gorm.DB
}

// New builds the application layer over a database.
func New(database *gorm.DB) *ProjectService {
	return &ProjectService{DB: database}
}
