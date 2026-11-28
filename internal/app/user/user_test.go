package user

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/hellodeveye/postdare-go/internal/model"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// newTestService builds the application layer over a fresh database with one
// account in it.
func newTestService(t *testing.T, mustChangePassword bool) (*UserService, *gorm.DB, model.User) {
	t.Helper()
	database, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "postdare-go-test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte("old-password"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	row := model.User{
		Username:           "admin",
		PasswordHash:       string(hash),
		Role:               "admin",
		MustChangePassword: mustChangePassword,
	}
	if err := database.Create(&row).Error; err != nil {
		t.Fatal(err)
	}
	return New(database), database, row
}

// The credential must not be able to reach a response body. This is the
// check that matters most in this package: the hash is what a leak of this
// table would take, and a projection that names the fields a client may see
// is what keeps it out.
//
// The struct tag on model.User would also have kept it out, but a tag is a
// promise on a type that also lives in the handler's reach; the projection
// is a promise made by the type that actually leaves the package.
func TestNoProjectionCarriesThePasswordHash(t *testing.T) {
	service, _, row := newTestService(t, false)

	account, err := service.Authenticate(context.Background(), "admin", "old-password")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := service.Profile(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}

	for name, value := range map[string]interface{}{"account": account, "profile": profile} {
		body, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		text := string(body)
		if strings.Contains(text, row.PasswordHash) {
			t.Fatalf("the %s carries the password hash: %s", name, text)
		}
		if strings.Contains(text, "password_hash") {
			t.Fatalf("the %s names the password hash field: %s", name, text)
		}
		if strings.Contains(text, "$2a$") || strings.Contains(text, "$2b$") {
			t.Fatalf("the %s carries a bcrypt hash: %s", name, text)
		}
	}
}

// A wrong username and a wrong password have to be the same thing. If they
// are not, the login endpoint tells a stranger which accounts exist.
func TestAFailedLoginDoesNotTellTheTwoFailuresApart(t *testing.T) {
	service, _, _ := newTestService(t, false)

	_, noSuchUser := service.Authenticate(context.Background(), "nobody", "old-password")
	_, wrongPassword := service.Authenticate(context.Background(), "admin", "wrong-password")

	if !errors.Is(noSuchUser, ErrInvalidCredentials) {
		t.Fatalf("an unknown username answered %v, want ErrInvalidCredentials", noSuchUser)
	}
	if !errors.Is(wrongPassword, ErrInvalidCredentials) {
		t.Fatalf("a wrong password answered %v, want ErrInvalidCredentials", wrongPassword)
	}
	if noSuchUser.Error() != wrongPassword.Error() {
		t.Fatalf("the two failures read differently: %q and %q", noSuchUser, wrongPassword)
	}
}

// The password-change check reads two columns, not the whole row. The
// credential is not part of the question, so it must not be taken off the
// database either.
func TestThePasswordChangeCheckReadsOnlyTheTwoColumnsItNeeds(t *testing.T) {
	service, database, _ := newTestService(t, true)

	var seen []string
	if err := database.Callback().Query().After("gorm:query").Register("capture:user-test", func(tx *gorm.DB) {
		seen = append(seen, tx.Statement.SQL.String())
	}); err != nil {
		t.Fatal(err)
	}

	required, err := service.PasswordChangeRequired(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !required {
		t.Fatal("expected the account to be asked to change its password")
	}
	if len(seen) == 0 {
		t.Fatal("no query was recorded")
	}
	for _, sql := range seen {
		if strings.Contains(sql, "password_hash") {
			t.Fatalf("the check read the credential: %s", sql)
		}
	}
}

// Changing a password needs the current one, and it clears the flag that
// asked for the change.
func TestChangingThePassword(t *testing.T) {
	service, database, row := newTestService(t, true)

	if err := service.ChangePassword(context.Background(), row.ID, "wrong-password", "new-password"); !errors.Is(err, ErrOldPasswordIncorrect) {
		t.Fatalf("a wrong current password answered %v, want ErrOldPasswordIncorrect", err)
	}
	if err := service.ChangePassword(context.Background(), row.ID, "old-password", "short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("a short new password answered %v, want ErrPasswordTooShort", err)
	}

	if err := service.ChangePassword(context.Background(), row.ID, "old-password", "new-password"); err != nil {
		t.Fatal(err)
	}

	var stored model.User
	if err := database.Where("username = ?", "admin").First(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(stored.PasswordHash), []byte("new-password")); err != nil {
		t.Fatal("the new password does not match the stored hash")
	}
	if stored.MustChangePassword {
		t.Fatal("expected the flag asking for a change to be cleared")
	}

	required, err := service.PasswordChangeRequired(context.Background(), row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if required {
		t.Fatal("expected the account to be ready after the change")
	}
}

// An account that is not there is not the same thing as a failed login, and
// the two have to stay apart: the login endpoint answers 401 for both, but
// the change-password endpoint answers 401 for a missing account and 401 for
// a wrong current password too -- with a different code each.
func TestAnAccountThatIsNotThereIsItsOwnAnswer(t *testing.T) {
	service, _, _ := newTestService(t, false)

	if _, err := service.Profile(context.Background(), 4242); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("a missing account answered %v, want ErrUserNotFound", err)
	}
	if _, err := service.PasswordChangeRequired(context.Background(), 4242); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("a missing account answered %v, want ErrUserNotFound", err)
	}
	if err := service.ChangePassword(context.Background(), 4242, "old-password", "new-password"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("a missing account answered %v, want ErrUserNotFound", err)
	}
}
