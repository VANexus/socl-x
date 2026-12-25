package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"socl-x/internal/auth"
	"socl-x/internal/engineclient"
	"socl-x/internal/jwxt"
	"socl-x/internal/oms"
	"socl-x/internal/schedule"
	"socl-x/internal/store"
	"socl-x/internal/telemetry"
)

type Server struct {
	store     *store.Store
	authSvc   *auth.Service
	vault     *auth.Vault
	jwxt      *jwxt.Client
	engine    *engineclient.Client
	oms       *oms.Manager
	hub       *telemetry.Hub
	nextURL   string
	sampleCSV string

	capMu    sync.Mutex
	tempSess map[string]string
}

func New(
	s *store.Store,
	authSvc *auth.Service,
	vault *auth.Vault,
	jwxtClient *jwxt.Client,
	engine *engineclient.Client,
	omsMgr *oms.Manager,
	hub *telemetry.Hub,
	nextURL string,
	sampleCSV string,
) *Server {
	return &Server{
		store:     s,
		authSvc:   authSvc,
		vault:     vault,
		jwxt:      jwxtClient,
		engine:    engine,
		oms:       omsMgr,
		hub:       hub,
		nextURL:   nextURL,
		sampleCSV: sampleCSV,
		tempSess:  make(map[string]string),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Auth (Direct JWXT Login + Auto-Name Detection)
	mux.HandleFunc("GET /api/auth/captcha", s.handlePublicCaptcha)
	mux.HandleFunc("POST /api/auth/jwxt-login", s.handlePublicJwxtLogin)
	mux.HandleFunc("POST /api/auth/jwxt-session", s.handlePublicJwxtSession)
	mux.HandleFunc("POST /api/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.authSvc.RequireAuth(s.handleMe))

	// JWXT dual-mode connect & keep-alive
	mux.HandleFunc("GET /api/jwxt/captcha", s.authSvc.RequireAuth(s.handleCaptcha))
	mux.HandleFunc("POST /api/jwxt/login", s.authSvc.RequireAuth(s.handleJwxtLogin))
	mux.HandleFunc("POST /api/jwxt/session", s.authSvc.RequireAuth(s.handleJwxtImportSession))
	mux.HandleFunc("GET /api/jwxt/status", s.authSvc.RequireAuth(s.handleJwxtStatus))
	mux.HandleFunc("POST /api/jwxt/check", s.authSvc.RequireAuth(s.handleJwxtCheck))

	// Courses & global settings
	mux.HandleFunc("GET /api/settings/public", s.authSvc.RequireAuth(s.handleGetPublicSettings))
	mux.HandleFunc("PUT /api/admin/settings", s.authSvc.RequireAdmin(s.handleUpdateGlobalSettings))
	mux.HandleFunc("GET /api/courses", s.authSvc.RequireAuth(s.handleListCourses))
	mux.HandleFunc("POST /api/courses/sync", s.authSvc.RequireAdmin(s.handleSyncCourses))
	mux.HandleFunc("POST /api/courses/import-sample", s.authSvc.RequireAdmin(s.handleImportSample))
	mux.HandleFunc("POST /api/courses/conflicts", s.authSvc.RequireAuth(s.handleConflicts))

	// OMS Jobs
	mux.HandleFunc("GET /api/jobs", s.authSvc.RequireAuth(s.handleListJobs))
	mux.HandleFunc("POST /api/jobs", s.authSvc.RequireAuth(s.handleCreateJob))
	mux.HandleFunc("GET /api/jobs/{id}", s.authSvc.RequireAuth(s.handleGetJob))
	mux.HandleFunc("DELETE /api/jobs/{id}", s.authSvc.RequireAuth(s.handleDeleteJob))
	mux.HandleFunc("POST /api/jobs/{id}/arm", s.authSvc.RequireAuth(s.handleArmJob))
	mux.HandleFunc("POST /api/jobs/{id}/disarm", s.authSvc.RequireAuth(s.handleDisarmJob))
	mux.HandleFunc("POST /api/jobs/{id}/fire", s.authSvc.RequireAuth(s.handleFireJob))
	mux.HandleFunc("GET /api/jobs/{id}/attempts", s.authSvc.RequireAuth(s.handleJobAttempts))

	// Quant Engine & SSE Telemetry
	mux.HandleFunc("GET /api/engine/health", s.handleEngineHealth)
	mux.HandleFunc("POST /api/engine/calibrate", s.authSvc.RequireAuth(s.handleCalibrate))
	mux.HandleFunc("GET /api/stream", s.authSvc.RequireAuth(s.handleStream))

	// Admin Invite Codes & Users
	mux.HandleFunc("GET /api/admin/invites", s.authSvc.RequireAdmin(s.handleListInvites))
	mux.HandleFunc("POST /api/admin/invites", s.authSvc.RequireAdmin(s.handleCreateInvite))
	mux.HandleFunc("DELETE /api/admin/invites/{code}", s.authSvc.RequireAdmin(s.handleDeleteInvite))
	mux.HandleFunc("GET /api/admin/users", s.authSvc.RequireAdmin(s.handleListUsers))
	mux.HandleFunc("POST /api/admin/users/{id}/kick", s.authSvc.RequireAdmin(s.handleKickUser))
	mux.HandleFunc("POST /api/admin/users/{id}/unban", s.authSvc.RequireAdmin(s.handleUnbanUser))

	// Reverse proxy to Next.js 16.5.3
	target, err := url.Parse(s.nextURL)
	if err == nil {
		proxy := httputil.NewSingleHostReverseProxy(target)
		proxy.FlushInterval = -1
		mux.Handle("/", proxy)
	}

	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handlePublicCaptcha(w http.ResponseWriter, r *http.Request) {
	tempSess, img, ct, err := s.jwxt.FetchCaptcha(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "无法拉取教务验证码: " + err.Error()})
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "jwxt_captcha_sid",
		Value:    tempSess,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   300,
	})
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(img)
}

func (s *Server) handlePublicJwxtLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		StudentNo  string `json:"studentNo"`
		Password   string `json:"password"`
		Captcha    string `json:"captcha"`
		InviteCode string `json:"inviteCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	tempSess := ""
	if c, err := r.Cookie("jwxt_captcha_sid"); err == nil {
		tempSess = c.Value
	}
	cookie, err := s.jwxt.Login(r.Context(), tempSess, strings.TrimSpace(body.StudentNo), body.Password, strings.TrimSpace(body.Captcha))
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	detectedID, realName := s.jwxt.FetchStudentProfile(r.Context(), cookie)
	studentNo := strings.TrimSpace(body.StudentNo)
	if studentNo == "" {
		studentNo = detectedID
	}
	u, token, err := s.authSvc.LoginOrEnrollDirect(r.Context(), studentNo, realName, body.InviteCode)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	pwEnc, _ := s.vault.Encrypt(body.Password)
	ckEnc, _ := s.vault.Encrypt(cookie)
	now := time.Now().UnixMilli()
	_ = s.store.UpsertJwxtAccount(r.Context(), store.JwxtAccount{
		UserID:                  u.ID,
		StudentNo:               studentNo,
		PasswordCiphertext:      pwEnc,
		SessionCookieCiphertext: ckEnc,
		LastVerifiedAt:          now,
		Status:                  "active",
		UpdatedAt:               now,
	})
	s.authSvc.SetSessionCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]any{"user": u, "jwxtStatus": "active"})
}

func (s *Server) handlePublicJwxtSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		StudentNo  string `json:"studentNo"`
		JSESSIONID string `json:"jsessionid"`
		InviteCode string `json:"inviteCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	cookie := strings.TrimSpace(strings.TrimPrefix(body.JSESSIONID, "JSESSIONID="))
	if cookie == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSESSIONID 不能为空"})
		return
	}
	_ = s.jwxt.EnterSelectionContext(r.Context(), cookie, jwxt.DefaultBatchID)
	if ok, msg := s.jwxt.CheckSession(r.Context(), cookie); !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg})
		return
	}
	detectedID, realName := s.jwxt.FetchStudentProfile(r.Context(), cookie)
	studentNo := strings.TrimSpace(body.StudentNo)
	if studentNo == "" {
		studentNo = detectedID
	}
	if studentNo == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "未能自动识别学号，请填写学号"})
		return
	}
	u, token, err := s.authSvc.LoginOrEnrollDirect(r.Context(), studentNo, realName, body.InviteCode)
	if err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
		return
	}
	ckEnc, _ := s.vault.Encrypt(cookie)
	now := time.Now().UnixMilli()
	_ = s.store.UpsertJwxtAccount(r.Context(), store.JwxtAccount{
		UserID:                  u.ID,
		StudentNo:               studentNo,
		SessionCookieCiphertext: ckEnc,
		LastVerifiedAt:          now,
		Status:                  "active",
		UpdatedAt:               now,
	})
	s.authSvc.SetSessionCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]any{"user": u, "jwxtStatus": "active"})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
		Password    string `json:"password"`
		InviteCode  string `json:"inviteCode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	u, token, err := s.authSvc.Register(r.Context(), body.Username, body.DisplayName, body.Password, body.InviteCode)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.authSvc.SetSessionCookie(w, token)
	writeJSON(w, http.StatusCreated, map[string]any{"user": u})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	u, token, err := s.authSvc.Login(r.Context(), body.Username, body.Password)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	s.authSvc.SetSessionCookie(w, token)
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.SessionCookieName); err == nil {
		s.authSvc.Logout(r.Context(), c.Value)
	}
	s.authSvc.ClearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleCaptcha(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	tempSess, img, ct, err := s.jwxt.FetchCaptcha(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "无法拉取教务验证码: " + err.Error()})
		return
	}
	s.capMu.Lock()
	s.tempSess[u.ID] = tempSess
	s.capMu.Unlock()
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(img)
}

func (s *Server) handleJwxtLogin(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	var body struct {
		StudentNo string `json:"studentNo"`
		Password  string `json:"password"`
		Captcha   string `json:"captcha"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	s.capMu.Lock()
	tempSess := s.tempSess[u.ID]
	s.capMu.Unlock()
	cookie, err := s.jwxt.Login(r.Context(), tempSess, body.StudentNo, body.Password, body.Captcha)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	pwEnc, _ := s.vault.Encrypt(body.Password)
	ckEnc, _ := s.vault.Encrypt(cookie)
	now := time.Now().UnixMilli()
	if err := s.store.UpsertJwxtAccount(r.Context(), store.JwxtAccount{
		UserID:                  u.ID,
		StudentNo:               body.StudentNo,
		PasswordCiphertext:      pwEnc,
		SessionCookieCiphertext: ckEnc,
		LastVerifiedAt:          now,
		Status:                  "active",
		UpdatedAt:               now,
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.hub.Publish(u.ID, "session_heartbeat", map[string]any{"status": "active", "verifiedAt": now})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": "active", "verifiedAt": now})
}

func (s *Server) handleJwxtImportSession(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	var body struct {
		StudentNo  string `json:"studentNo"`
		JSESSIONID string `json:"jsessionid"`
		SkipVerify bool   `json:"skipVerify"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	cookie := strings.TrimSpace(strings.TrimPrefix(body.JSESSIONID, "JSESSIONID="))
	if cookie == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "JSESSIONID 不能为空"})
		return
	}
	status := "active"
	lastErr := ""
	if !body.SkipVerify {
		_ = s.jwxt.EnterSelectionContext(r.Context(), cookie, jwxt.DefaultBatchID)
		ok, msg := s.jwxt.CheckSession(r.Context(), cookie)
		if !ok {
			status = "expired"
			lastErr = msg
		}
	}
	ckEnc, _ := s.vault.Encrypt(cookie)
	now := time.Now().UnixMilli()
	if err := s.store.UpsertJwxtAccount(r.Context(), store.JwxtAccount{
		UserID:                  u.ID,
		StudentNo:               body.StudentNo,
		SessionCookieCiphertext: ckEnc,
		LastVerifiedAt:          now,
		Status:                  status,
		LastError:               lastErr,
		UpdatedAt:               now,
	}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": status == "active", "status": status, "message": lastErr})
}

func (s *Server) handleJwxtStatus(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	acc, err := s.store.GetJwxtAccount(r.Context(), u.ID)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"status": "disconnected", "studentNo": "", "lastVerifiedAt": 0, "lastError": ""})
		return
	}
	writeJSON(w, http.StatusOK, acc)
}

func (s *Server) handleJwxtCheck(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	acc, err := s.store.GetJwxtAccount(r.Context(), u.ID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "尚未绑定教务账号"})
		return
	}
	cookie, err := s.vault.Decrypt(acc.SessionCookieCiphertext)
	if err != nil || cookie == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无有效会话"})
		return
	}
	ok, msg := s.jwxt.CheckSession(r.Context(), cookie)
	now := time.Now().UnixMilli()
	status := "expired"
	if ok {
		status = "active"
		msg = ""
	}
	_ = s.store.UpdateJwxtStatus(r.Context(), u.ID, status, msg, now)
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "status": status, "message": msg, "verifiedAt": now})
}

func (s *Server) handleGetPublicSettings(w http.ResponseWriter, r *http.Request) {
	gs, err := s.store.GetGlobalSettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, gs)
}

func (s *Server) handleUpdateGlobalSettings(w http.ResponseWriter, r *http.Request) {
	cur, err := s.store.GetGlobalSettings(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	var body store.GlobalSettings
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if body.FireAt > 0 {
		cur.FireAt = body.FireAt
	}
	cur.LeadMs = body.LeadMs
	if body.WaveIntervalMs > 0 {
		cur.WaveIntervalMs = body.WaveIntervalMs
	}
	if body.MaxWaves > 0 {
		cur.MaxWaves = body.MaxWaves
	}
	if body.MaxConcurrentGroups > 0 {
		cur.MaxConcurrentGroups = body.MaxConcurrentGroups
	}
	if err := s.store.SaveGlobalSettings(r.Context(), *cur); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleListCourses(w http.ResponseWriter, r *http.Request) {
	courses, err := s.store.ListGlobalCourses(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if len(courses) == 0 {
		csvPath := s.sampleCSV
		if csvPath == "" {
			csvPath = filepath.Join("recon", "courses-all.csv")
		}
		if seeded, err := jwxt.ImportReconCSV("__global__", csvPath); err == nil && len(seeded) > 0 {
			_ = s.store.ReplaceGlobalCourses(r.Context(), seeded)
			courses = seeded
			if gs, err := s.store.GetGlobalSettings(r.Context()); err == nil {
				gs.CatalogSyncedAt = time.Now().UnixMilli()
				_ = s.store.SaveGlobalSettings(r.Context(), *gs)
			}
		}
	}
	gs, _ := s.store.GetGlobalSettings(r.Context())
	var syncedAt int64
	if gs != nil {
		syncedAt = gs.CatalogSyncedAt
	}
	writeJSON(w, http.StatusOK, map[string]any{"courses": courses, "total": len(courses), "syncedAt": syncedAt})
}

func (s *Server) handleSyncCourses(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	acc, err := s.store.GetJwxtAccount(r.Context(), u.ID)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请先连接教务系统"})
		return
	}
	cookie, err := s.vault.Decrypt(acc.SessionCookieCiphertext)
	if err != nil || cookie == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "无有效教务会话"})
		return
	}
	courses, err := s.jwxt.SyncCourses(r.Context(), "__global__", cookie)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.ReplaceGlobalCourses(r.Context(), courses); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	now := time.Now().UnixMilli()
	if gs, err := s.store.GetGlobalSettings(r.Context()); err == nil {
		gs.CatalogSyncedAt = now
		_ = s.store.SaveGlobalSettings(r.Context(), *gs)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(courses), "syncedAt": now})
}

func (s *Server) handleImportSample(w http.ResponseWriter, r *http.Request) {
	csvPath := s.sampleCSV
	if csvPath == "" {
		csvPath = filepath.Join("recon", "courses-all.csv")
	}
	courses, err := jwxt.ImportReconCSV("__global__", csvPath)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := s.store.ReplaceGlobalCourses(r.Context(), courses); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	now := time.Now().UnixMilli()
	if gs, err := s.store.GetGlobalSettings(r.Context()); err == nil {
		gs.CatalogSyncedAt = now
		_ = s.store.SaveGlobalSettings(r.Context(), *gs)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "count": len(courses), "syncedAt": now})
}

func (s *Server) handleConflicts(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Items []schedule.Item `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"conflicts": schedule.DetectConflicts(body.Items)})
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	jobs, err := s.store.ListJobsByUser(r.Context(), u.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	var body struct {
		Name                string `json:"name"`
		Mode                string `json:"mode"`
		FireAt              int64  `json:"fireAt"`
		LeadMs              int64  `json:"leadMs"`
		WaveIntervalMs      uint64 `json:"waveIntervalMs"`
		MaxWaves            int    `json:"maxWaves"`
		MaxConcurrentGroups int    `json:"maxConcurrentGroups"`
		WatchIntervalMs     int    `json:"watchIntervalMs"`
		ArmNow              bool   `json:"armNow"`
		Targets             []struct {
			GroupKey    string `json:"groupKey"`
			Priority    int    `json:"priority"`
			ClassID     string `json:"classId"`
			Endpoint    string `json:"endpoint"`
			CourseName  string `json:"courseName"`
			Teacher     string `json:"teacher"`
			ScheduleRaw string `json:"scheduleRaw"`
		} `json:"targets"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	if len(body.Targets) == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "请至少选择一门课程"})
		return
	}
	if body.Mode != "watch" {
		body.Mode = "scheduled"
	}
	if body.Name == "" {
		body.Name = "抢课任务 " + time.Now().Format("01-02 15:04")
	}
	if body.Mode == "scheduled" {
		if gs, err := s.store.GetGlobalSettings(r.Context()); err == nil {
			if body.FireAt == 0 || u.Role != "admin" {
				body.FireAt = gs.FireAt
			}
			if u.Role != "admin" {
				body.LeadMs = gs.LeadMs
				body.WaveIntervalMs = gs.WaveIntervalMs
				body.MaxWaves = gs.MaxWaves
				body.MaxConcurrentGroups = gs.MaxConcurrentGroups
			}
		}
	}
	if body.WaveIntervalMs == 0 {
		body.WaveIntervalMs = 35
	}
	if body.MaxWaves == 0 {
		body.MaxWaves = 12
	}
	if body.MaxConcurrentGroups == 0 {
		body.MaxConcurrentGroups = 2
	}
	if body.WatchIntervalMs == 0 {
		body.WatchIntervalMs = 1500
	}
	status := "draft"
	if body.ArmNow {
		status = "armed"
	}
	jobID := uuid.NewString()
	job := store.Job{
		ID:                  jobID,
		UserID:              u.ID,
		Name:                body.Name,
		Mode:                body.Mode,
		FireAt:              body.FireAt,
		LeadMs:              body.LeadMs,
		WaveIntervalMs:      body.WaveIntervalMs,
		MaxWaves:            body.MaxWaves,
		MaxConcurrentGroups: body.MaxConcurrentGroups,
		WatchIntervalMs:     body.WatchIntervalMs,
		Status:              status,
	}
	targets := make([]store.JobTarget, 0, len(body.Targets))
	for i, t := range body.Targets {
		ep := t.Endpoint
		if ep == "" {
			ep = "bxxkOper"
		}
		gk := t.GroupKey
		if gk == "" {
			gk = t.CourseName
		}
		prio := t.Priority
		if prio == 0 {
			prio = i + 1
		}
		targets = append(targets, store.JobTarget{
			ID:          uuid.NewString(),
			JobID:       jobID,
			GroupKey:    gk,
			Priority:    prio,
			ClassID:     t.ClassID,
			Endpoint:    ep,
			CourseName:  t.CourseName,
			Teacher:     t.Teacher,
			ScheduleRaw: t.ScheduleRaw,
		})
	}
	if err := s.store.CreateJob(r.Context(), job, targets); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	job.Targets = targets
	writeJSON(w, http.StatusCreated, map[string]any{"job": job})
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	job, err := s.store.GetJob(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "任务不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": job})
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	if err := s.store.DeleteJob(r.Context(), u.ID, r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleArmJob(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	job, err := s.store.GetJob(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "任务不存在"})
		return
	}
	if job.Status == "running" {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "任务正在执行"})
		return
	}
	if err := s.store.UpdateJobStatus(r.Context(), job.ID, "armed", ""); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": "armed"})
}

func (s *Server) handleDisarmJob(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	job, err := s.store.GetJob(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "任务不存在"})
		return
	}
	s.oms.Cancel(r.Context(), job.ID)
	_ = s.store.UpdateJobStatus(r.Context(), job.ID, "draft", "")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": "draft"})
}

func (s *Server) handleFireJob(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	if err := s.oms.FireNow(r.Context(), u.ID, r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "status": "running"})
}

func (s *Server) handleJobAttempts(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	job, err := s.store.GetJob(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "任务不存在"})
		return
	}
	attempts, err := s.store.ListAttempts(r.Context(), job.ID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attempts": attempts})
}

func (s *Server) handleEngineHealth(w http.ResponseWriter, r *http.Request) {
	h, err := s.engine.Health(r.Context())
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) handleCalibrate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		TargetURL string `json:"targetUrl"`
		Samples   int    `json:"samples"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.TargetURL == "" {
		body.TargetURL = s.jwxt.BaseURL
	}
	if body.Samples == 0 {
		body.Samples = 8
	}
	res, err := s.engine.Calibrate(r.Context(), body.TargetURL, body.Samples)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	u, _ := auth.UserFromContext(r.Context())
	s.hub.Publish(u.ID, "clock_sample", res)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch, unsub := s.hub.Subscribe(u.ID)
	defer unsub()

	_, _ = fmt.Fprintf(w, "data: {\"type\":\"connected\",\"atUnixMs\":%d}\n\n", time.Now().UnixMilli())
	flusher.Flush()

	keepAlive := time.NewTicker(15 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case evt, open := <-ch:
			if !open {
				return
			}
			b, err := json.Marshal(evt)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		case <-keepAlive.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleListInvites(w http.ResponseWriter, r *http.Request) {
	invites, err := s.store.ListInviteCodes(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": invites})
}

func (s *Server) handleCreateInvite(w http.ResponseWriter, r *http.Request) {
	u, _ := auth.UserFromContext(r.Context())
	var body struct {
		Code           string `json:"code"`
		MaxUses        int    `json:"maxUses"`
		ExpiresInHours int    `json:"expiresInHours"`
		Note           string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}
	code := strings.ToUpper(strings.TrimSpace(body.Code))
	if code == "" {
		raw, err := auth.RandomToken(6)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		code = strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(raw, "-", "X"), "_", "Y"))
	}
	var expiresAt int64
	if body.ExpiresInHours > 0 {
		expiresAt = time.Now().Add(time.Duration(body.ExpiresInHours) * time.Hour).UnixMilli()
	}
	ic := store.InviteCode{
		Code:      code,
		MaxUses:   body.MaxUses,
		UsedCount: 0,
		ExpiresAt: expiresAt,
		Note:      strings.TrimSpace(body.Note),
		CreatedBy: u.Username,
		CreatedAt: time.Now().UnixMilli(),
	}
	if err := s.store.CreateInviteCode(r.Context(), ic); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "邀请码已存在"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"invite": ic})
}

func (s *Server) handleDeleteInvite(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteInviteCode(r.Context(), r.PathValue("code")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsersForAdmin(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleKickUser(w http.ResponseWriter, r *http.Request) {
	admin, _ := auth.UserFromContext(r.Context())
	targetID := r.PathValue("id")
	if targetID == admin.ID {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "不能踢出自己"})
		return
	}
	cancelled, err := s.store.KickUser(r.Context(), targetID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for _, jobID := range cancelled {
		s.oms.Cancel(r.Context(), jobID)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelledJobs": len(cancelled)})
}

func (s *Server) handleUnbanUser(w http.ResponseWriter, r *http.Request) {
	if err := s.store.UnbanUser(r.Context(), r.PathValue("id")); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
