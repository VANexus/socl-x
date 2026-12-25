package auth

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"socl-x/internal/store"
)

const SessionCookieName = "socl_session"

type contextKey struct{}

type Service struct {
	store          *store.Store
	inviteRequired bool
}

func NewService(s *store.Store, inviteRequired bool) *Service {
	return &Service{store: s, inviteRequired: inviteRequired}
}

func isAdminUsername(username string) bool {
	raw := os.Getenv("ADMIN_USERNAMES")
	if raw == "" {
		raw = "25251004148"
	}
	for _, part := range strings.Split(raw, ",") {
		if strings.TrimSpace(part) == username {
			return true
		}
	}
	return false
}

func (s *Service) Register(ctx context.Context, username, displayName, password, inviteCode string) (*store.User, string, error) {
	username = strings.TrimSpace(username)
	displayName = strings.TrimSpace(displayName)
	if len(username) < 2 || len(password) < 6 {
		return nil, "", errors.New("学号/用户名至少2位，密码至少6位")
	}
	admin := isAdminUsername(username)
	if s.inviteRequired && !admin {
		ok, err := s.store.ConsumeInviteCode(ctx, strings.TrimSpace(inviteCode))
		if err != nil || !ok {
			return nil, "", errors.New("邀请码无效或已过期")
		}
	}
	hash, err := HashPassword(password)
	if err != nil {
		return nil, "", err
	}
	role := "user"
	if admin {
		role = "admin"
	}
	u := store.User{
		ID:           uuid.NewString(),
		Username:     username,
		DisplayName:  displayName,
		PasswordHash: hash,
		Role:         role,
		CreatedAt:    time.Now().UnixMilli(),
	}
	if err := s.store.CreateUser(ctx, u); err != nil {
		return nil, "", errors.New("用户名已存在")
	}
	token, err := s.issueSession(ctx, u.ID)
	if err != nil {
		return nil, "", err
	}
	return &u, token, nil
}

func (s *Service) LoginOrEnrollDirect(ctx context.Context, studentNo, realName, inviteCode string) (*store.User, string, error) {
	studentNo = strings.TrimSpace(studentNo)
	realName = strings.TrimSpace(realName)
	if studentNo == "" {
		return nil, "", errors.New("学号不能为空")
	}
	admin := isAdminUsername(studentNo)

	if u, err := s.store.GetUserByUsername(ctx, studentNo); err == nil {
		if u.Disabled {
			return nil, "", errors.New("账号已被管理员禁用")
		}
		if admin && u.Role != "admin" {
			_ = s.store.SetUserRole(ctx, u.ID, "admin")
			u.Role = "admin"
		}
		if realName != "" && u.DisplayName != realName {
			_ = s.store.UpdateUserDisplayName(ctx, u.ID, realName)
			u.DisplayName = realName
		}
		token, err := s.issueSession(ctx, u.ID)
		if err != nil {
			return nil, "", err
		}
		return u, token, nil
	}

	if s.inviteRequired && !admin {
		ok, err := s.store.ConsumeInviteCode(ctx, strings.TrimSpace(inviteCode))
		if err != nil || !ok {
			return nil, "", errors.New("首次登录需要有效邀请码")
		}
	}
	randPw, _ := RandomToken(24)
	hash, err := HashPassword(randPw)
	if err != nil {
		return nil, "", err
	}
	role := "user"
	if admin {
		role = "admin"
	}
	u := store.User{
		ID:           uuid.NewString(),
		Username:     studentNo,
		DisplayName:  realName,
		PasswordHash: hash,
		Role:         role,
		CreatedAt:    time.Now().UnixMilli(),
	}
	if err := s.store.CreateUser(ctx, u); err != nil {
		return nil, "", err
	}
	token, err := s.issueSession(ctx, u.ID)
	if err != nil {
		return nil, "", err
	}
	return &u, token, nil
}

func (s *Service) Login(ctx context.Context, username, password string) (*store.User, string, error) {
	u, err := s.store.GetUserByUsername(ctx, strings.TrimSpace(username))
	if err != nil {
		return nil, "", errors.New("用户名或密码错误")
	}
	if !VerifyPassword(u.PasswordHash, password) {
		return nil, "", errors.New("用户名或密码错误")
	}
	if u.Disabled {
		return nil, "", errors.New("账号已被管理员禁用")
	}
	if isAdminUsername(u.Username) && u.Role != "admin" {
		_ = s.store.SetUserRole(ctx, u.ID, "admin")
		u.Role = "admin"
	}
	token, err := s.issueSession(ctx, u.ID)
	if err != nil {
		return nil, "", err
	}
	return u, token, nil
}

func (s *Service) Logout(ctx context.Context, token string) {
	if token != "" {
		_ = s.store.DeleteSession(ctx, token)
	}
}

func (s *Service) issueSession(ctx context.Context, userID string) (string, error) {
	token, err := RandomToken(32)
	if err != nil {
		return "", err
	}
	expiresAt := time.Now().Add(7 * 24 * time.Hour).UnixMilli()
	if err := s.store.CreateSession(ctx, token, userID, expiresAt); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) SetSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 24 * 3600,
	})
}

func (s *Service) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func (s *Service) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(SessionCookieName)
		if err != nil || c.Value == "" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		u, err := s.store.GetSessionUser(r.Context(), c.Value)
		if err != nil {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		ctx := context.WithValue(r.Context(), contextKey{}, u)
		next(w, r.WithContext(ctx))
	}
}

func (s *Service) RequireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return s.RequireAuth(func(w http.ResponseWriter, r *http.Request) {
		u, ok := UserFromContext(r.Context())
		if !ok || u.Role != "admin" {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		next(w, r)
	})
}

func UserFromContext(ctx context.Context) (*store.User, bool) {
	u, ok := ctx.Value(contextKey{}).(*store.User)
	return u, ok
}
