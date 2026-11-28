// Package user is the application layer for the user domain: the accounts
// the console authenticates, the credentials they hold, and the rules about
// changing them.
//
// It knows nothing about HTTP. The handlers under internal/handler keep the
// transport -- parse the request, call here, wrap the answer -- so the same
// questions can also be asked by a caller that is not a web request.
//
// The credential -- the password hash -- does not leave this package. Every
// method that answers a caller returns a projection that names the fields a
// client may see, so a hash cannot reach a response body by accident, and a
// future refactor cannot put it there by forgetting a struct tag.
package user

import (
	"errors"

	"gorm.io/gorm"
)

var (
	// ErrInvalidCredentials answers a login whose username or password does
	// not match an account. It says nothing about which of the two was
	// wrong: telling them apart would tell a stranger which accounts
	// exist.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrUserNotFound answers a request for an account that is not there.
	ErrUserNotFound = errors.New("user not found")
	// ErrOldPasswordIncorrect answers a password change whose current
	// password does not match the stored one.
	ErrOldPasswordIncorrect = errors.New("old password is incorrect")
	// ErrPasswordTooShort answers a new password below the length a
	// password may reach.
	ErrPasswordTooShort = errors.New("new password is too short")
	// ErrPasswordUpdateFailed answers a password change that could not be
	// written.
	ErrPasswordUpdateFailed = errors.New("failed to update password")
)

// UserService holds the rules and the queries that decide what a user
// account is and what may be done with it. It is the one place that knows how
// an account is found and how a credential is checked.
type UserService struct {
	DB *gorm.DB
}

// New builds the application layer over a database.
func New(database *gorm.DB) *UserService {
	return &UserService{DB: database}
}
