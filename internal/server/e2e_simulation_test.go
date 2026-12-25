package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"socl-x/internal/auth"
	"socl-x/internal/engineclient"
	"socl-x/internal/jwxt"
	"socl-x/internal/oms"
	"socl-x/internal/store"
	"socl-x/internal/telemetry"
)

func TestFullSimulationE2E(t *testing.T) {
	t.Setenv("NON_ADMIN_DELAY_MS", "0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1. Start realistic Mock JWXT server matching recon/PROTOCOL.md
	var (
		contextInitialized atomic.Bool
		sessionExpired     atomic.Bool
		watchSeats         atomic.Int32
		openAtUnixMs       atomic.Int64
		submitMu           sync.Mutex
		submitCalls        = map[string]int{}
	)
	watchSeats.Store(0)
	openAtUnixMs.Store(time.Now().Add(900 * time.Millisecond).UnixMilli())

	mockJWXT := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case r.Method == http.MethodHead && (path == "/jsxsd" || path == "/jsxsd/" || path == "/"):
			w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)

		case path == "/jsxsd/verifycode.servlet":
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "SIM_SESS_001", Path: "/"})
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0})

		case path == "/jsxsd/xk/LoginToXkLdap":
			_ = r.ParseForm()
			if r.FormValue("RANDOMCODE") != "A1B2" {
				_, _ = w.Write([]byte("验证码错误"))
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "SIM_SESS_001", Path: "/"})
			w.Header().Set("Location", "/jsxsd/framework/xsMain.jsp")
			w.WriteHeader(http.StatusFound)

		case path == "/jsxsd/xsxk/xsxk_index":
			contextInitialized.Store(true)
			_, _ = w.Write([]byte("<html>xsxk_index ok</html>"))

		case path == "/jsxsd/xsxkkc/checkXscj":
			if sessionExpired.Load() {
				_, _ = w.Write([]byte("请先登录系统"))
				return
			}
			_, _ = w.Write([]byte(`{"success":true}`))

		case strings.HasPrefix(path, "/jsxsd/xsxkkc/xsxkBxxk"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sEcho":"1","iTotalRecords":1,"aaData":[{"kch":"21140112","kcmc":"数理统计","xf":"2","skls":"刘娟,","sksj":"1-16周 星期三 7-8节","skdd":"励学楼101","xxrs":"100","syrs":"12","ctsm":"","jx0404id":"202620272003075"}]}`))

		case strings.HasPrefix(path, "/jsxsd/xsxkkc/xsxkGgxxkxk"):
			w.Header().Set("Content-Type", "application/json")
			syrs := "0"
			if watchSeats.Load() > 0 {
				syrs = "1"
			}
			_, _ = w.Write([]byte(`{"sEcho":"1","iTotalRecords":1,"aaData":[{"kch":"99001","kcmc":"体质健康教育","xf":"1","skls":"王建国,","sksj":"9-16周 星期一 5-6节","skdd":"操场","xxrs":"60","syrs":"` + syrs + `","ctsm":"","jx0404id":"202620272007646"}]}`))

		case strings.HasPrefix(path, "/jsxsd/xsxkkc/xsxk"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sEcho":"1","iTotalRecords":0,"aaData":[]}`))

		case strings.HasSuffix(path, "bxxkOper") || strings.HasSuffix(path, "ggxxkxkOper"):
			classID := r.URL.Query().Get("jx0404id")
			submitMu.Lock()
			submitCalls[classID]++
			submitMu.Unlock()

			if sessionExpired.Load() {
				_, _ = w.Write([]byte("请先登录系统"))
				return
			}
			if time.Now().UnixMilli() < openAtUnixMs.Load() {
				_, _ = w.Write([]byte(`{"success":false,"message":"未到选课时间"}`))
				return
			}
			switch classID {
			case "202620272006196":
				_, _ = w.Write([]byte(`{"success":false,"message":"人数已满"}`))
			default:
				_, _ = w.Write([]byte(`{"success":true,"message":"选课成功"}`))
			}

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockJWXT.Close()

	// 2. Start real compiled Rust socl-engine on a temp Unix Domain Socket
	engineBin := filepath.Join("..", "..", "engine", "target", "release", "socl-engine")
	if _, err := os.Stat(engineBin); err != nil {
		t.Fatalf("release engine binary missing at %s: %v", engineBin, err)
	}
	sockPath := filepath.Join(t.TempDir(), "socl-engine.sock")
	engCmd := exec.CommandContext(ctx, engineBin)
	engCmd.Env = append(os.Environ(), "ENGINE_SOCK="+sockPath)
	if err := engCmd.Start(); err != nil {
		t.Fatalf("start socl-engine: %v", err)
	}
	defer func() {
		_ = engCmd.Process.Kill()
		_, _ = engCmd.Process.Wait()
	}()

	engClient := engineclient.New(sockPath)
	ready := false
	for range 40 {
		if h, err := engClient.Health(ctx); err == nil && h.OK {
			ready = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatal("socl-engine did not become healthy on UDS")
	}

	// 3. Wire real Go Control Plane + SQLite WAL + OMS
	st, err := store.Open(filepath.Join(t.TempDir(), "sim.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	vault := auth.NewVault("sim-secret-key")
	authSvc := auth.NewService(st, false)
	hub := telemetry.NewHub()
	jwxtClient := jwxt.NewClient(mockJWXT.URL + "/jsxsd")
	omsMgr := oms.NewManager(st, vault, jwxtClient, engClient, hub)
	go omsMgr.Run(ctx)

	srv := New(st, authSvc, vault, jwxtClient, engClient, omsMgr, hub, "http://127.0.0.1:3000", filepath.Join("..", "..", "recon", "courses-all.csv"))
	apiSrv := httptest.NewServer(srv.Handler())
	defer apiSrv.Close()

	jar, _ := cookiejar.New(nil)
	httpClient := &http.Client{Jar: jar, Timeout: 10 * time.Second}

	doJSON := func(method, path string, body any) (int, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, apiSrv.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		resp, err := httpClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s error: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// 4. SaaS register (using admin username so sync/import-sample admin routes work in E2E)
	code, _ := doJSON(http.MethodPost, "/api/auth/register", map[string]string{
		"username": "25251004148",
		"password": "password123",
	})
	if code != http.StatusCreated {
		t.Fatalf("register expected 201, got %d", code)
	}

	// 5. JWXT captcha + login + selection context check
	capResp, err := httpClient.Get(apiSrv.URL + "/api/jwxt/captcha")
	if err != nil || capResp.StatusCode != http.StatusOK {
		t.Fatalf("captcha fetch failed: %v", err)
	}
	_ = capResp.Body.Close()

	code, _ = doJSON(http.MethodPost, "/api/jwxt/login", map[string]string{
		"studentNo": "20240001",
		"password":  "jwxtpass",
		"captcha":   "A1B2",
	})
	if code != http.StatusOK {
		t.Fatalf("jwxt login expected 200, got %d", code)
	}
	if !contextInitialized.Load() {
		t.Fatal("expected EnterSelectionContext to hit /jsxsd/xsxk/xsxk_index after login")
	}

	// 6. Live sync (verifies xf as string) + offline CSV import + conflict detection
	code, syncRes := doJSON(http.MethodPost, "/api/courses/sync", nil)
	if code != http.StatusOK || syncRes["count"].(float64) < 2 {
		t.Fatalf("course sync failed: code=%d res=%+v", code, syncRes)
	}
	code, impRes := doJSON(http.MethodPost, "/api/courses/import-sample", nil)
	if code != http.StatusOK || impRes["count"].(float64) < 600 {
		t.Fatalf("import sample failed: code=%d res=%+v", code, impRes)
	}

	// 7. Clock calibration accuracy check (no -500ms HTTP Date truncation bias)
	code, calRes := doJSON(http.MethodPost, "/api/engine/calibrate", map[string]any{"samples": 8})
	if code != http.StatusOK {
		t.Fatalf("calibrate failed: code=%d res=%+v", code, calRes)
	}
	offsetMs := calRes["server_offset_ms"].(float64)
	if math.Abs(offsetMs) > 250 {
		t.Fatalf("expected |server_offset_ms| <= 250ms, got %.1fms", offsetMs)
	}

	// 8. Start SSE listener
	var sseMu sync.Mutex
	sseTypes := map[string]int{}
	sseReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, apiSrv.URL+"/api/stream", nil)
	sseResp, err := httpClient.Do(sseReq)
	if err != nil {
		t.Fatalf("sse connect: %v", err)
	}
	defer sseResp.Body.Close()
	go func() {
		sc := bufio.NewScanner(sseResp.Body)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			var evt struct {
				Type string `json:"type"`
			}
			if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &evt) == nil {
				sseMu.Lock()
				sseTypes[evt.Type]++
				sseMu.Unlock()
			}
		}
	}()

	// 9. Scenario A: Scheduled speculative fire + full fallback + idempotency
	openAtUnixMs.Store(time.Now().Add(450 * time.Millisecond).UnixMilli())
	doJSON(http.MethodPut, "/api/admin/settings", map[string]any{
		"fireAt":              time.Now().Add(350 * time.Millisecond).UnixMilli(),
		"leadMs":              40,
		"waveIntervalMs":      35,
		"maxWaves":            25,
		"maxConcurrentGroups": 2,
	})
	code, jobRes := doJSON(http.MethodPost, "/api/jobs", map[string]any{
		"name":                "E2E Scheduled Job",
		"mode":                "scheduled",
		"fireAt":              time.Now().Add(350 * time.Millisecond).UnixMilli(),
		"leadMs":              40,
		"waveIntervalMs":      35,
		"maxWaves":            25,
		"maxConcurrentGroups": 2,
		"armNow":              true,
		"targets": []map[string]any{
			{"groupKey": "stats", "priority": 1, "classId": "202620272003075", "endpoint": "bxxkOper", "courseName": "数理统计"},
			{"groupKey": "english", "priority": 2, "classId": "202620272006196", "endpoint": "bxxkOper", "courseName": "职场英语"},
			{"groupKey": "english", "priority": 3, "classId": "202620272006185", "endpoint": "bxxkOper", "courseName": "职场英语"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create scheduled job failed: code=%d res=%+v", code, jobRes)
	}
	schedJobID := jobRes["job"].(map[string]any)["id"].(string)

	waitJobStatus := func(jobID, want string, timeout time.Duration) {
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			_, res := doJSON(http.MethodGet, "/api/jobs/"+jobID, nil)
			if job, ok := res["job"].(map[string]any); ok {
				if job["status"] == want {
					return
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		_, res := doJSON(http.MethodGet, "/api/jobs/"+jobID, nil)
		t.Fatalf("job %s did not reach %s in %v (last=%+v)", jobID, want, timeout, res)
	}
	waitJobStatus(schedJobID, "succeeded", 8*time.Second)

	_, attRes := doJSON(http.MethodGet, "/api/jobs/"+schedJobID+"/attempts", nil)
	attempts := attRes["attempts"].([]any)
	var sawNotOpen, sawFull, sawFilledFallback bool
	for _, raw := range attempts {
		a := raw.(map[string]any)
		switch a["outcome"] {
		case "not_open_yet":
			sawNotOpen = true
		case "full":
			sawFull = true
		case "filled":
			if a["classId"] == "202620272006185" {
				sawFilledFallback = true
			}
		}
	}
	if !sawNotOpen || !sawFull || !sawFilledFallback {
		t.Fatalf("expected not_open_yet=%v full=%v filledFallback=%v (attempts=%d)", sawNotOpen, sawFull, sawFilledFallback, len(attempts))
	}

	// 10. Scenario B: Order-Book Watch (余量捡漏)
	openAtUnixMs.Store(time.Now().Add(-time.Second).UnixMilli())
	code, watchRes := doJSON(http.MethodPost, "/api/jobs", map[string]any{
		"name":            "E2E Watch Job",
		"mode":            "watch",
		"watchIntervalMs": 1000,
		"armNow":          true,
		"targets": []map[string]any{
			{"groupKey": "pe", "priority": 1, "classId": "202620272007646", "endpoint": "ggxxkxkOper", "courseName": "体质健康教育"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create watch job failed: %d", code)
	}
	watchJobID := watchRes["job"].(map[string]any)["id"].(string)
	time.Sleep(1800 * time.Millisecond)
	watchSeats.Store(1)
	waitJobStatus(watchJobID, "succeeded", 6*time.Second)

	// 11. Scenario C: Circuit Breaker on Session Expiry
	sessionExpired.Store(true)
	code, cbRes := doJSON(http.MethodPost, "/api/jobs", map[string]any{
		"name":   "E2E Circuit Breaker Job",
		"mode":   "scheduled",
		"fireAt": time.Now().Add(time.Hour).UnixMilli(),
		"armNow": false,
		"targets": []map[string]any{
			{"groupKey": "cb", "priority": 1, "classId": "202620272003075", "endpoint": "bxxkOper", "courseName": "数理统计"},
		},
	})
	if code != http.StatusCreated {
		t.Fatalf("create cb job failed: %d", code)
	}
	cbJobID := cbRes["job"].(map[string]any)["id"].(string)
	doJSON(http.MethodPost, "/api/jobs/"+cbJobID+"/fire", nil)
	waitJobStatus(cbJobID, "failed", 5*time.Second)

	sseMu.Lock()
	defer sseMu.Unlock()
	if sseTypes["circuit_tripped"] == 0 || sseTypes["group_completed"] == 0 || sseTypes["job_finished"] == 0 {
		t.Fatalf("missing expected SSE events: %+v", sseTypes)
	}
	t.Logf("Full simulation E2E passed! offset=%.1fms sse=%+v", offsetMs, sseTypes)
}

func TestAdminReusableInviteCodes(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer st.Close()

	vault := auth.NewVault("test-secret")
	authSvc := auth.NewService(st, true) // INVITE_REQUIRED = true
	hub := telemetry.NewHub()
	jwxtClient := jwxt.NewClient("http://127.0.0.1:1/jsxsd")
	engClient := engineclient.New(filepath.Join(t.TempDir(), "unused.sock"))
	omsMgr := oms.NewManager(st, vault, jwxtClient, engClient, hub)
	srv := New(st, authSvc, vault, jwxtClient, engClient, omsMgr, hub, "http://127.0.0.1:3000", "")
	apiSrv := httptest.NewServer(srv.Handler())
	defer apiSrv.Close()

	newClient := func() *http.Client {
		jar, _ := cookiejar.New(nil)
		return &http.Client{Jar: jar, Timeout: 5 * time.Second}
	}
	doJSON := func(c *http.Client, method, path string, body any) (int, map[string]any) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, apiSrv.URL+path, rdr)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// Admin 25251004148 registers without invite code and becomes admin
	adminClient := newClient()
	code, res := doJSON(adminClient, http.MethodPost, "/api/auth/register", map[string]string{
		"username":    "25251004148",
		"displayName": "管理员",
		"password":    "adminpassword",
	})
	if code != http.StatusCreated {
		t.Fatalf("admin register failed: code=%d res=%+v", code, res)
	}
	if res["user"].(map[string]any)["role"] != "admin" {
		t.Fatalf("expected role=admin, got %+v", res["user"])
	}

	// Admin issues a reusable invite code valid for 24h (maxUses=0 => unlimited)
	code, invRes := doJSON(adminClient, http.MethodPost, "/api/admin/invites", map[string]any{
		"code":           "GDUFE2026",
		"maxUses":        0,
		"expiresInHours": 24,
		"note":           "reusable test",
	})
	if code != http.StatusCreated {
		t.Fatalf("create invite failed: code=%d res=%+v", code, invRes)
	}

	// Two different users register with the exact same invite code
	u1 := newClient()
	if c, _ := doJSON(u1, http.MethodPost, "/api/auth/register", map[string]string{
		"username": "student1", "displayName": "张三", "password": "password1", "inviteCode": "GDUFE2026",
	}); c != http.StatusCreated {
		t.Fatalf("student1 register with reusable code failed: %d", c)
	}
	u2 := newClient()
	if c, _ := doJSON(u2, http.MethodPost, "/api/auth/register", map[string]string{
		"username": "student2", "displayName": "李四", "password": "password2", "inviteCode": "GDUFE2026",
	}); c != http.StatusCreated {
		t.Fatalf("student2 register with reusable code failed: %d", c)
	}

	// Admin priority ordering: same fireAt, admin job comes first
	sameFire := time.Now().Add(time.Hour).UnixMilli()
	doJSON(u1, http.MethodPost, "/api/jobs", map[string]any{
		"name": "student job", "mode": "scheduled", "fireAt": sameFire, "armNow": true,
		"targets": []map[string]any{{"groupKey": "g1", "classId": "c1", "endpoint": "bxxkOper", "courseName": "课1"}},
	})
	doJSON(adminClient, http.MethodPost, "/api/jobs", map[string]any{
		"name": "admin job", "mode": "scheduled", "fireAt": sameFire, "armNow": true,
		"targets": []map[string]any{{"groupKey": "g1", "classId": "c1", "endpoint": "bxxkOper", "courseName": "课1"}},
	})
	armed, err := st.ListArmedJobs(ctx)
	if err != nil || len(armed) != 2 || armed[0].UserRole != "admin" {
		t.Fatalf("expected admin job first in armed queue, got %+v (err=%v)", armed, err)
	}

	// Admin sees display names & kicks student1
	c, usersRes := doJSON(adminClient, http.MethodGet, "/api/admin/users", nil)
	if c != http.StatusOK {
		t.Fatalf("admin list users failed: %d", c)
	}
	var student1ID string
	for _, raw := range usersRes["users"].([]any) {
		m := raw.(map[string]any)
		if m["username"] == "student1" {
			if m["displayName"] != "张三" {
				t.Fatalf("expected displayName=张三, got %+v", m)
			}
			student1ID = m["id"].(string)
		}
	}
	if student1ID == "" {
		t.Fatal("student1 not found in admin user list")
	}
	if c, _ := doJSON(adminClient, http.MethodPost, "/api/admin/users/"+student1ID+"/kick", nil); c != http.StatusOK {
		t.Fatalf("kick student1 failed: %d", c)
	}
	// Kicked user's active session is invalid and re-login is rejected
	if c, _ := doJSON(u1, http.MethodGet, "/api/auth/me", nil); c != http.StatusUnauthorized {
		t.Fatalf("expected kicked session 401, got %d", c)
	}
	if c, _ := doJSON(newClient(), http.MethodPost, "/api/auth/login", map[string]string{
		"username": "student1", "password": "password1",
	}); c != http.StatusUnauthorized {
		t.Fatalf("expected kicked user login 401, got %d", c)
	}

	// Normal user gets 403 on admin endpoint
	if c, _ := doJSON(u2, http.MethodGet, "/api/admin/invites", nil); c != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin, got %d", c)
	}

	// Expired code is rejected
	if err := st.CreateInviteCode(ctx, store.InviteCode{
		Code:      "EXPIRED1",
		MaxUses:   0,
		ExpiresAt: time.Now().Add(-time.Minute).UnixMilli(),
		CreatedBy: "25251004148",
	}); err != nil {
		t.Fatalf("seed expired invite: %v", err)
	}
	u3 := newClient()
	if c, _ := doJSON(u3, http.MethodPost, "/api/auth/register", map[string]string{
		"username": "student3", "password": "password3", "inviteCode": "EXPIRED1",
	}); c != http.StatusBadRequest {
		t.Fatalf("expected expired invite to fail with 400, got %d", c)
	}
}
