package jwxt

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/singleflight"
	"socl-x/internal/store"
)

type Client struct {
	BaseURL string
	http    *http.Client
	sf      singleflight.Group
}

func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		http: &http.Client{
			Timeout: 10 * time.Second,
			Transport: &http.Transport{
				Proxy:               nil, // Campus direct link; never use HTTP_PROXY/mihomo
				MaxIdleConns:        20,
				MaxIdleConnsPerHost: 20,
				IdleConnTimeout:     45 * time.Second,
				DisableCompression:  true,
			},
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) FetchCaptcha(ctx context.Context) (tempSession string, img []byte, contentType string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/verifycode.servlet", nil)
	if err != nil {
		return "", nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", nil, "", err
	}
	defer resp.Body.Close()

	for _, ck := range resp.Cookies() {
		if ck.Name == "JSESSIONID" && ck.Value != "" {
			tempSession = ck.Value
			break
		}
	}
	img, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", nil, "", err
	}
	contentType = resp.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "image/jpeg"
	}
	return tempSession, img, contentType, nil
}

const DefaultBatchID = "2D46B2F1EB5343FF8D0F9BFA7BBD64AD"

func (c *Client) EnterSelectionContext(ctx context.Context, cookie, batchID string) error {
	if cookie == "" {
		return errors.New("empty cookie")
	}
	if batchID == "" {
		batchID = DefaultBatchID
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/xsxk/xsxk_index?jx0502zbid="+url.QueryEscape(batchID), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Cookie", "JSESSIONID="+cookie)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return nil
}

func (c *Client) Login(ctx context.Context, tempSession, studentNo, password, captcha string) (string, error) {
	form := url.Values{
		"USERNAME":   {studentNo},
		"PASSWORD":   {password},
		"RANDOMCODE": {captcha},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/xk/LoginToXkLdap", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if tempSession != "" {
		req.Header.Set("Cookie", "JSESSIONID="+tempSession)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	text := string(body)

	liveCookie := tempSession
	for _, ck := range resp.Cookies() {
		if ck.Name == "JSESSIONID" && ck.Value != "" {
			liveCookie = ck.Value
		}
	}
	loc := resp.Header.Get("Location")
	if resp.StatusCode == http.StatusFound && strings.Contains(loc, "xsMain") {
		_ = c.EnterSelectionContext(ctx, liveCookie, DefaultBatchID)
		return liveCookie, nil
	}
	if strings.Contains(text, "验证码错误") {
		return "", errors.New("验证码错误")
	}
	if strings.Contains(text, "用户名或密码错误") || strings.Contains(text, "密码错误") {
		return "", errors.New("学号或密码错误")
	}
	if ok, _ := c.CheckSession(ctx, liveCookie); ok {
		return liveCookie, nil
	}
	return "", fmt.Errorf("登录失败 (HTTP %d)", resp.StatusCode)
}

var (
	nameAndIDRe = regexp.MustCompile(`([\p{Han}·]{2,10})\s*[（(](\d{6,16})[)）]`)
	nameLabelRe = regexp.MustCompile(`姓名[：:]\s*([\p{Han}·]{2,10})`)
)

func (c *Client) FetchStudentProfile(ctx context.Context, cookie string) (studentNo, realName string) {
	if cookie == "" {
		return "", ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/framework/xsMain.jsp", nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("Cookie", "JSESSIONID="+cookie)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	text := string(body)
	if m := nameAndIDRe.FindStringSubmatch(text); len(m) >= 3 {
		return m[2], m[1]
	}
	if m := nameLabelRe.FindStringSubmatch(text); len(m) >= 2 {
		return "", m[1]
	}
	return "", ""
}

func (c *Client) CheckSession(ctx context.Context, cookie string) (bool, string) {
	if cookie == "" {
		return false, "未配置 JSESSIONID"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/xsxkkc/checkXscj?jx0404id=202620272003075", nil)
	if err != nil {
		return false, err.Error()
	}
	req.Header.Set("Cookie", "JSESSIONID="+cookie)
	req.Header.Set("User-Agent", "Mozilla/5.0")
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "登录") {
		return false, "登录会话无效或已过期"
	}
	return true, "会话有效"
}

type listEndpoint struct {
	Category string
	Path     string
	Oper     string
}

var endpoints = []listEndpoint{
	{Category: "学科基础/专业必修", Path: "/xsxkkc/xsxkBxxk", Oper: "bxxkOper"},
	{Category: "专业选修课", Path: "/xsxkkc/xsxkXxxk", Oper: "xxxkOper"},
	{Category: "通识课", Path: "/xsxkkc/xsxkGgxxkxk?kcxx=&skls=&skxq=&skjc=&sfym=false&sfct=false&szjylb=undefined&xq=&szkclb=", Oper: "ggxxkxkOper"},
	{Category: "专业内计划课", Path: "/xsxkkc/xsxkBxqjhxk?kcxx=&skls=&skxq=&skjc=&sfym=false&sfct=false", Oper: "bxqjhxkOper"},
	{Category: "专业内跨年级课", Path: "/xsxkkc/xsxkKnjxk?kcxx=&skls=&skxq=&skjc=&sfym=false&sfct=false", Oper: "knjxkOper"},
}

type dataTablesResp struct {
	ITotalRecords int `json:"iTotalRecords"`
	AAData        []struct {
		Kch      string      `json:"kch"`
		Kcmc     string      `json:"kcmc"`
		Skls     string      `json:"skls"`
		Sksj     string      `json:"sksj"`
		Skdd     string      `json:"skdd"`
		Xxrs     any         `json:"xxrs"`
		Syrs     any         `json:"syrs"`
		Ctsm     string      `json:"ctsm"`
		Jx0404id string      `json:"jx0404id"`
		Xf       any    `json:"xf"`
	} `json:"aaData"`
}

func anyToInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func (c *Client) SyncCourses(ctx context.Context, userID, cookie string) ([]store.Course, error) {
	v, err, _ := c.sf.Do(userID, func() (any, error) {
		var all []store.Course
		now := time.Now().UnixMilli()
		for _, ep := range endpoints {
			start := 0
			const pageSize = 100
			for {
				form := url.Values{
					"sEcho":          {"1"},
					"iDisplayStart":  {strconv.Itoa(start)},
					"iDisplayLength": {strconv.Itoa(pageSize)},
				}
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+ep.Path, strings.NewReader(form.Encode()))
				if err != nil {
					return nil, err
				}
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
				req.Header.Set("Cookie", "JSESSIONID="+cookie)
				req.Header.Set("User-Agent", "Mozilla/5.0")
				resp, err := c.http.Do(req)
				if err != nil {
					return nil, err
				}
				body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
				resp.Body.Close()
				if resp.StatusCode != http.StatusOK || strings.Contains(string(body), "登录") {
					return nil, errors.New("会话已失效，请重新登录教务系统")
				}
				var dt dataTablesResp
				if err := json.Unmarshal(body, &dt); err != nil {
					break
				}
				for _, row := range dt.AAData {
					if row.Jx0404id == "" {
						continue
					}
					all = append(all, store.Course{
						UserID:       userID,
						Category:     ep.Category,
						Endpoint:     ep.Oper,
						CourseCode:   row.Kch,
						CourseName:   row.Kcmc,
						Teacher:      strings.TrimSuffix(row.Skls, ","),
						ScheduleRaw:  row.Sksj,
						Room:         row.Skdd,
						Capacity:     anyToInt(row.Xxrs),
						Seats:        anyToInt(row.Syrs),
						ConflictText: row.Ctsm,
						ClassID:      row.Jx0404id,
						ObservedAt:   now,
					})
				}
				start += len(dt.AAData)
				if len(dt.AAData) == 0 || start >= dt.ITotalRecords {
					break
				}
			}
		}
		return all, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]store.Course), nil
}

func categoryToEndpoint(category string) string {
	switch {
	case strings.Contains(category, "通识"):
		return "ggxxkxkOper"
	case strings.Contains(category, "专业选修"):
		return "xxxkOper"
	case strings.Contains(category, "计划"):
		return "bxqjhxkOper"
	case strings.Contains(category, "跨年级"):
		return "knjxkOper"
	default:
		return "bxxkOper"
	}
}

func ImportReconCSV(userID, path string) ([]store.Course, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := csv.NewReader(f)
	rows, err := r.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) <= 1 {
		return nil, nil
	}
	now := time.Now().UnixMilli()
	out := make([]store.Course, 0, len(rows)-1)
	for _, row := range rows[1:] {
		if len(row) < 10 {
			continue
		}
		capN, _ := strconv.Atoi(row[6])
		seatN, _ := strconv.Atoi(row[7])
		out = append(out, store.Course{
			UserID:       userID,
			Category:     row[0],
			Endpoint:     categoryToEndpoint(row[0]),
			CourseCode:   row[1],
			CourseName:   row[2],
			Teacher:      strings.TrimSuffix(row[3], ","),
			ScheduleRaw:  row[4],
			Room:         row[5],
			Capacity:     capN,
			Seats:        seatN,
			ConflictText: row[8],
			ClassID:      row[9],
			ObservedAt:   now,
		})
	}
	return out, nil
}
