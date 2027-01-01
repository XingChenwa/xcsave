package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type SaveServiceJob struct {
	ID            string `json:"id"`
	Operation     string `json:"operation"`
	Status        string `json:"status"`
	QueuePosition *int   `json:"queuePosition,omitempty"`
	QueueTotal    *int   `json:"queueTotal,omitempty"`
	Error         string `json:"error,omitempty"`
}
type SaveServiceStats struct {
	Provider                 string   `json:"provider"`
	Queued                   *int     `json:"queued,omitempty"`
	Running                  *int     `json:"running,omitempty"`
	WorkersOnline            *int     `json:"workersOnline,omitempty"`
	FreeQueued               *int     `json:"freeQueued,omitempty"`
	PriorityQueued           *int     `json:"priorityQueued,omitempty"`
	SavesPerMinute           *float64 `json:"savesPerMinute,omitempty"`
	SaveSubmissionsPerMinute *float64 `json:"saveSubmissionsPerMinute,omitempty"`
	WeeklyJobs               *int     `json:"weeklyJobs,omitempty"`
}

func serviceCount(state map[string]any, key string) *int {
	n, ok := serviceNumber(state[key])
	if !ok || n < 0 || n > 1e12 || n != float64(int64(n)) {
		return nil
	}
	v := int(n)
	return &v
}
func serviceRate(state map[string]any, key string) *float64 {
	n, ok := serviceNumber(state[key])
	if !ok || n < 0 {
		return nil
	}
	return &n
}
func parseServiceJob(state map[string]any) SaveServiceJob {
	text := func(key string) string {
		v, _ := state[key].(string)
		if len(v) > 300 {
			v = v[:300]
		}
		return v
	}
	job := SaveServiceJob{ID: text("job_id"), Operation: text("operation"), Status: strings.ToLower(text("status")), QueuePosition: serviceCount(state, "queue_position"), QueueTotal: serviceCount(state, "queue_total")}
	if job.ID == "" {
		job.ID = text("id")
	}
	if job.QueueTotal == nil {
		job.QueueTotal = serviceCount(state, "queue_size")
	}
	if job.QueueTotal == nil {
		job.QueueTotal = serviceCount(state, "queue_count")
	}
	if job.Status == "failed" || job.Status == "error" {
		job.Error = text("error")
		if job.Error == "" {
			job.Error = text("message")
		}
	}
	return job
}
func serviceJobMessage(job SaveServiceJob) string {
	switch job.Status {
	case "queued", "pending":
		if job.QueuePosition != nil {
			if job.QueueTotal != nil && *job.QueueTotal >= *job.QueuePosition {
				return fmt.Sprintf("存档任务排队中：第 %d 位，共 %d 个任务", *job.QueuePosition, *job.QueueTotal)
			}
			return fmt.Sprintf("存档任务排队中：第 %d 位", *job.QueuePosition)
		}
		return "存档任务正在排队"
	case "running", "processing":
		return "存档服务正在处理任务"
	case "done":
		return "存档服务处理完成，准备下载结果"
	}
	return ""
}
func (d *Desktop) SaveServiceStats() (SaveServiceStats, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c := d.garlic
	provider, origin, path := "garlic", c.baseURL, "/api/v1/stats"
	if c.moonEnabled.Load() {
		provider, origin, path = "moon", c.moon.base, "/slot/api/v1/stats"
	}
	out := SaveServiceStats{Provider: provider}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(origin, "/")+path, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("User-Agent", "xcsave-service-status")
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(req)
	if err != nil {
		return out, fmt.Errorf("暂时无法读取存档服务统计")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return out, fmt.Errorf("存档服务统计暂不可用（HTTP %d）", response.StatusCode)
	}
	var state map[string]any
	if err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&state); err != nil {
		return out, fmt.Errorf("存档服务统计格式无效")
	}
	out.Queued = serviceCount(state, "queued")
	out.Running = serviceCount(state, "running")
	out.WorkersOnline = serviceCount(state, "workers_online")
	out.FreeQueued = serviceCount(state, "free_queued")
	out.PriorityQueued = serviceCount(state, "priority_queued")
	if out.PriorityQueued == nil {
		out.PriorityQueued = serviceCount(state, "paid_queued")
	}
	if out.Running == nil {
		a, b := serviceCount(state, "free_running"), serviceCount(state, "priority_running")
		if b == nil {
			b = serviceCount(state, "paid_running")
		}
		if a != nil && b != nil {
			sum := *a + *b
			out.Running = &sum
		}
	}
	out.WeeklyJobs = serviceCount(state, "weekly_jobs")
	if stats, ok := state["stats"].(map[string]any); ok {
		out.SavesPerMinute = serviceRate(stats, "spm")
		out.SaveSubmissionsPerMinute = serviceRate(stats, "save_submissions_per_min")
	}
	if out.SaveSubmissionsPerMinute == nil {
		out.SaveSubmissionsPerMinute = serviceRate(state, "save_submissions_per_min")
	}
	return out, nil
}
func (d *Desktop) SaveServiceJobs() ([]SaveServiceJob, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	status, data, _, err := d.garlic.request(ctx, http.MethodGet, "/api/v1/jobs", nil, "", true)
	if err != nil {
		return nil, err
	}
	if status == 404 || status == 405 {
		if d.garlic.moonEnabled.Load() {
			return d.garlic.localServiceJobs(), nil
		}
		return nil, fmt.Errorf("当前存档服务暂不支持任务列表")
	}
	if status != 200 {
		return nil, fmt.Errorf("无法读取个人任务（HTTP %d）", status)
	}
	var raw any
	if err = json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("任务列表格式无效")
	}
	if object, ok := raw.(map[string]any); ok {
		raw = object["jobs"]
	}
	rows, ok := raw.([]any)
	if !ok {
		return nil, fmt.Errorf("任务列表格式无效")
	}
	out := make([]SaveServiceJob, 0, min(50, len(rows)))
	for _, row := range rows {
		if len(out) >= 50 {
			break
		}
		state, ok := row.(map[string]any)
		if !ok {
			continue
		}
		job := parseServiceJob(state)
		if garlicJobIDPattern.MatchString(job.ID) {
			out = append(out, job)
		}
	}
	return out, nil
}

func serviceProgressMessage(progress garlicFileJobProgress) string {
	if progress.Message != "" {
		return progress.Message
	}
	switch progress.Phase {
	case "uploading":
		return "正在上传存档文件"
	case "downloading":
		return "正在下载存档处理结果"
	case "processing":
		return "等待存档服务处理任务"
	}
	return ""
}

func (d *Desktop) DownloadSaveServiceResult(id string) (string, error) {
	if !garlicJobIDPattern.MatchString(id) {
		return "", fmt.Errorf("任务编号无效")
	}
	c := d.garlic
	c.providerMu.Lock()
	defer c.providerMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	status, data, _, err := c.request(ctx, http.MethodGet, "/api/v1/jobs/"+id, nil, "", true)
	if err != nil {
		return "", err
	}
	if status != 200 {
		return "", fmt.Errorf("无法查询任务结果（HTTP %d）", status)
	}
	var state map[string]any
	if err = json.Unmarshal(data, &state); err != nil {
		return "", fmt.Errorf("任务状态格式无效")
	}
	job := parseServiceJob(state)
	if job.Status != "done" {
		return "", fmt.Errorf("任务尚未完成，暂不能下载结果")
	}
	if job.Operation == "" {
		for _, prior := range c.localServiceJobs() {
			if prior.ID == id {
				job.Operation = prior.Operation
				break
			}
		}
	}
	switch job.Operation {
	case "decrypt", "encrypt", "resign", "createsave":
	default:
		return "", fmt.Errorf("此任务不提供存档文件结果")
	}
	dir := filepath.Join(accountDataDir(), "service-results")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	provider := "garlic"
	if c.moonEnabled.Load() {
		provider = "moon"
	}
	destination := filepath.Join(dir, provider+"-"+id+"-"+saveKey()+".zip")
	if c.moonEnabled.Load() {
		err = c.moon.fetch(ctx, id, destination, nil)
	} else {
		_, err = c.downloadGarlicResult(ctx, c.resultHTTPClient(), "/api/v1/jobs/"+id+"/result", destination, nil)
	}
	if err != nil {
		_ = os.Remove(destination)
		return "", err
	}
	archive, err := zip.OpenReader(destination)
	if err != nil {
		_ = os.Remove(destination)
		return "", fmt.Errorf("任务结果不是有效的存档压缩包")
	}
	archive.Close()
	return destination, nil
}
func (d *Desktop) OpenSaveServiceResults() error {
	dir := filepath.Join(accountDataDir(), "service-results")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return openFolderPath(dir)
}

func serviceNumber(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}
func (c *garlicClient) serviceHistoryKey() string {
	status := c.status()
	return status.Provider + "\x00" + status.Username
}
func (c *garlicClient) rememberServiceJob(job SaveServiceJob) {
	if !garlicJobIDPattern.MatchString(job.ID) {
		return
	}
	key := c.serviceHistoryKey()
	c.serviceJobsMu.Lock()
	defer c.serviceJobsMu.Unlock()
	if c.serviceJobs == nil {
		c.serviceJobs = map[string][]SaveServiceJob{}
	}
	rows := c.serviceJobs[key]
	next := []SaveServiceJob{job}
	for _, prior := range rows {
		if prior.ID == job.ID {
			if next[0].Operation == "" {
				next[0].Operation = prior.Operation
			}
			continue
		}
		if len(next) < 50 {
			next = append(next, prior)
		}
	}
	c.serviceJobs[key] = next
}
func (c *garlicClient) localServiceJobs() []SaveServiceJob {
	key := c.serviceHistoryKey()
	c.serviceJobsMu.Lock()
	defer c.serviceJobsMu.Unlock()
	return append([]SaveServiceJob{}, c.serviceJobs[key]...)
}
