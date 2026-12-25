package engineclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	sockPath string
	http     *http.Client
}

func New(sockPath string) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", sockPath)
		},
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     60 * time.Second,
	}
	return &Client{
		sockPath: sockPath,
		http:     &http.Client{Transport: tr},
	}
}

type HealthResponse struct {
	OK      bool   `json:"ok"`
	Engine  string `json:"engine"`
	Version string `json:"version"`
}

type CalibrationResult struct {
	ServerOffsetMs float64 `json:"server_offset_ms"`
	RTTP50Us       uint64  `json:"rtt_p50_us"`
	RTTP99Us       uint64  `json:"rtt_p99_us"`
	JitterUs       uint64  `json:"jitter_us"`
	Samples        int     `json:"samples"`
}

type TargetCandidate struct {
	TargetID string `json:"target_id"`
	ClassID  string `json:"class_id"`
	Endpoint string `json:"endpoint"`
	Name     string `json:"name"`
}

type TargetGroup struct {
	GroupKey   string            `json:"group_key"`
	Candidates []TargetCandidate `json:"candidates"`
}

type ExecuteJobRequest struct {
	JobID               string        `json:"job_id"`
	BaseURL             string        `json:"base_url"`
	JSESSIONID          string        `json:"jsessionid"`
	FireAtUnixMs        int64         `json:"fire_at_unix_ms"`
	LeadMs              int64         `json:"lead_ms"`
	WaveIntervalMs      uint64        `json:"wave_interval_ms"`
	MaxWaves            int           `json:"max_waves"`
	MaxConcurrentGroups int           `json:"max_concurrent_groups"`
	ServerOffsetMs      float64       `json:"server_offset_ms"`
	RTTP50Us            uint64        `json:"rtt_p50_us"`
	Groups              []TargetGroup `json:"groups"`
}

type ExecutionEvent struct {
	Type           string  `json:"type"`
	JobID          string  `json:"job_id"`
	GroupKey       string  `json:"group_key,omitempty"`
	TargetID       string  `json:"target_id,omitempty"`
	ClassID        string  `json:"class_id,omitempty"`
	Wave           int     `json:"wave,omitempty"`
	StatusCode     int     `json:"status_code,omitempty"`
	Success        bool    `json:"success,omitempty"`
	Outcome        string  `json:"outcome,omitempty"`
	Message        string  `json:"message,omitempty"`
	LatencyUs      uint64  `json:"latency_us,omitempty"`
	Reason         string  `json:"reason,omitempty"`
	Status         string  `json:"status,omitempty"`
	ServerOffsetMs float64 `json:"server_offset_ms,omitempty"`
	RTTP50Us       uint64  `json:"rtt_p50_us,omitempty"`
	RTTP99Us       uint64  `json:"rtt_p99_us,omitempty"`
	JitterUs       uint64  `json:"jitter_us,omitempty"`
	Groups         int     `json:"groups,omitempty"`
	Candidates     int     `json:"candidates,omitempty"`
	AtUnixMs       int64   `json:"at_unix_ms"`
}

func (c *Client) Health(ctx context.Context) (*HealthResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine/health", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("engine health status %d", resp.StatusCode)
	}
	var out HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Calibrate(ctx context.Context, targetURL string, samples int) (*CalibrationResult, error) {
	payload, _ := json.Marshal(map[string]any{
		"target_url": targetURL,
		"samples":    samples,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://engine/calibrate", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("calibrate failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var out CalibrationResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ExecuteJob(ctx context.Context, job ExecuteJobRequest) error {
	payload, err := json.Marshal(job)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://engine/jobs/execute", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("execute failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (c *Client) CancelJob(ctx context.Context, jobID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://engine/jobs/"+jobID+"/cancel", nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return nil
}

func (c *Client) StreamEvents(ctx context.Context, jobID string, onEvent func(ExecutionEvent)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://engine/events/"+jobID, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("events stream status %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		raw := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if raw == "" {
			continue
		}
		var evt ExecutionEvent
		if err := json.Unmarshal([]byte(raw), &evt); err != nil {
			continue
		}
		onEvent(evt)
		if evt.Type == "job_finished" {
			return nil
		}
	}
	return scanner.Err()
}
