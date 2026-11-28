package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/hellodeveye/postdare-go/internal/apierr"
	"github.com/hellodeveye/postdare-go/internal/app/user"
	"github.com/hellodeveye/postdare-go/internal/middleware"
	"github.com/hellodeveye/postdare-go/internal/util"
)

type loginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type changePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required"`
}

// Login answers with a token for the account whose credentials were given.
//
// The lookup and the credential check belong to the user application layer.
// A wrong username and a wrong password are answered by the same thing
// there, so nobody can learn which accounts exist by trying to log in.
func (h *Handler) Login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_REQUEST, "Invalid login request", err.Error())
		return
	}
	account, err := h.User.Authenticate(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		util.Error(c, http.StatusUnauthorized, apierr.INVALID_CREDENTIALS, "Invalid username or password", nil)
		return
	}
	expires := time.Now().Add(h.Config.JWTDuration())
	claims := middleware.Claims{
		UserID:   account.ID,
		Username: account.Username,
		Role:     account.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expires),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Subject:   strconv.FormatUint(account.ID, 10),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(h.Config.JWT.Secret))
	if err != nil {
		util.Error(c, http.StatusInternalServerError, apierr.TOKEN_CREATE_FAILED, "Failed to create token", nil)
		return
	}
	util.OK(c, gin.H{"token": token, "expires_at": expires, "user": account})
}

// Me answers who the caller is.
//
// The four fields below are the whole of the answer. The password hash is
// not among them and never was: the application layer hands back a
// projection that names the fields a client may see.
func (h *Handler) Me(c *gin.Context) {
	if middleware.IsMCP(c) {
		util.OK(c, gin.H{
			"role":                 c.GetString(middleware.RoleKey),
			"actor":                c.GetString(middleware.ActorKey),
			"must_change_password": false,
		})
		return
	}
	userID, _ := c.Get(middleware.UserIDKey)
	id, _ := userID.(uint64)
	profile, err := h.User.Profile(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusUnauthorized, apierr.UNAUTHORIZED, "User not found", nil)
		return
	}
	util.OK(c, gin.H{
		"id":                   profile.ID,
		"username":             profile.Username,
		"role":                 profile.Role,
		"actor":                c.GetString(middleware.ActorKey),
		"must_change_password": profile.MustChangePassword,
	})
}

func (h *Handler) Logout(c *gin.Context) {
	util.OK(c, gin.H{"ok": true})
}

// ChangePassword replaces the caller's own password.
//
// The rule that a new password must be long enough, the check that the
// current password is right, and the write that stores the new one all
// belong to the user application layer.
func (h *Handler) ChangePassword(c *gin.Context) {
	userID, ok := c.Get(middleware.UserIDKey)
	if !ok {
		util.Error(c, http.StatusUnauthorized, apierr.UNAUTHORIZED, "User token is required", nil)
		return
	}
	var req changePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		util.Error(c, http.StatusBadRequest, apierr.INVALID_REQUEST, "Invalid password request", err.Error())
		return
	}
	id, _ := userID.(uint64)
	switch err := h.User.ChangePassword(c.Request.Context(), id, req.OldPassword, req.NewPassword); {
	case err == nil:
	case errors.Is(err, user.ErrPasswordTooShort):
		util.Error(c, http.StatusBadRequest, apierr.INVALID_PASSWORD, fmt.Sprintf("New password must be at least %d characters", user.MinPasswordLength), nil)
		return
	case errors.Is(err, user.ErrUserNotFound):
		util.Error(c, http.StatusUnauthorized, apierr.UNAUTHORIZED, "User not found", nil)
		return
	case errors.Is(err, user.ErrOldPasswordIncorrect):
		util.Error(c, http.StatusUnauthorized, apierr.INVALID_CREDENTIALS, "Old password is incorrect", nil)
		return
	default:
		util.Error(c, http.StatusInternalServerError, apierr.PASSWORD_UPDATE_FAILED, "Failed to update password", nil)
		return
	}
	util.OK(c, gin.H{"ok": true})
}

// RequirePasswordReady turns a request away from an account that still has
// to change its password. The check itself belongs to the user application
// layer; what is left here is what to do with the answer.
func (h *Handler) RequirePasswordReady(c *gin.Context) {
	if middleware.IsMCP(c) {
		c.Next()
		return
	}
	userID, ok := c.Get(middleware.UserIDKey)
	if !ok {
		util.Error(c, http.StatusUnauthorized, apierr.UNAUTHORIZED, "User token is required", nil)
		c.Abort()
		return
	}
	id, _ := userID.(uint64)
	required, err := h.User.PasswordChangeRequired(c.Request.Context(), id)
	if err != nil {
		util.Error(c, http.StatusUnauthorized, apierr.UNAUTHORIZED, "User not found", nil)
		c.Abort()
		return
	}
	if required {
		util.Error(c, http.StatusForbidden, apierr.PASSWORD_CHANGE_REQUIRED, "Password change is required before continuing", nil)
		c.Abort()
		return
	}
	c.Next()
}
