package user

import (
	"context"
	"time"

	"github.com/hellodeveye/postdare-go/internal/model"
	"golang.org/x/crypto/bcrypt"
)

// MinPasswordLength is the shortest a new password may be.
const MinPasswordLength = 8

// Account is a user as the login answer carries it: the fields the API hands
// out, in the order the API hands them out.
//
// The password hash is not one of them. It is not merely hidden by a json
// tag here -- it is absent -- so a credential cannot reach a response body
// by accident, and a later refactor cannot put it there by forgetting a tag.
type Account struct {
	ID                 uint64    `json:"id"`
	Username           string    `json:"username"`
	Role               string    `json:"role"`
	MustChangePassword bool      `json:"must_change_password"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// Profile is a user as the "who am I" answer needs it: only the fields a
// client is allowed to see, and no credential among them.
type Profile struct {
	ID                 uint64 `json:"id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	MustChangePassword bool   `json:"must_change_password"`
}

// Authenticate checks a username and a password against the stored
// credential, and answers the account it belongs to.
//
// A wrong username and a wrong password answer the same thing -- the same
// error, with the same wording -- because telling them apart would tell a
// stranger which accounts exist. Every failure along the way answers
// ErrInvalidCredentials, so the caller has no way to leak the difference.
func (s *UserService) Authenticate(ctx context.Context, username, password string) (*Account, error) {
	var row model.User
	if err := s.DB.WithContext(ctx).Where("username = ?", username).First(&row).Error; err != nil {
		return nil, ErrInvalidCredentials
	}
	if err := bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte(password)); err != nil {
		return nil, ErrInvalidCredentials
	}
	return accountOf(row), nil
}

// Profile reads the account as the "who am I" answer needs it: only the
// fields a client may see, and no credential among them.
func (s *UserService) Profile(ctx context.Context, userID uint64) (*Profile, error) {
	var row model.User
	if err := s.DB.WithContext(ctx).First(&row, userID).Error; err != nil {
		return nil, ErrUserNotFound
	}
	return &Profile{
		ID:                 row.ID,
		Username:           row.Username,
		Role:               row.Role,
		MustChangePassword: row.MustChangePassword,
	}, nil
}

// ChangePassword replaces an account's credential and clears the flag that
// asks for a change to be made.
//
// The current password has to be given first: it is the check that the
// person asking is the person holding the account.
func (s *UserService) ChangePassword(ctx context.Context, userID uint64, oldPassword, newPassword string) error {
	if len(newPassword) < MinPasswordLength {
		return ErrPasswordTooShort
	}
	var row model.User
	if err := s.DB.WithContext(ctx).First(&row, userID).Error; err != nil {
		return ErrUserNotFound
	}
	if err := bcrypt.CompareHashAndPassword([]byte(row.PasswordHash), []byte(oldPassword)); err != nil {
		return ErrOldPasswordIncorrect
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return ErrPasswordUpdateFailed
	}
	if err := s.DB.WithContext(ctx).Model(&row).Updates(map[string]interface{}{
		"password_hash":        string(hash),
		"must_change_password": false,
	}).Error; err != nil {
		return ErrPasswordUpdateFailed
	}
	return nil
}

// PasswordChangeRequired reports whether the account still has to change its
// password before it may go on.
//
// Only the two columns the answer needs are read: the credential is not part
// of the question, so it is not taken off the database either.
func (s *UserService) PasswordChangeRequired(ctx context.Context, userID uint64) (bool, error) {
	var row model.User
	if err := s.DB.WithContext(ctx).Select("id", "must_change_password").First(&row, userID).Error; err != nil {
		return false, ErrUserNotFound
	}
	return row.MustChangePassword, nil
}

// accountOf copies the fields the API hands out off a stored account. The
// credential is not among them, and is not copied.
func accountOf(row model.User) *Account {
	return &Account{
		ID:                 row.ID,
		Username:           row.Username,
		Role:               row.Role,
		MustChangePassword: row.MustChangePassword,
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
	}
}
