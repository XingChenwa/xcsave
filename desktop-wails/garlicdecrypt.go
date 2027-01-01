package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	garlicChunkThresholdBytes int64 = 10 << 20
	garlicUploadChunkBytes    int64 = 10 << 20
)

const (
	garlicFileJobResultMaxBytes int64 = 1 << 30
	garlicChunkRetryAttempts          = 3
)

var (
	garlicUploadIDPattern = regexp.MustCompile(`^[a-fA-F0-9-]{36}$`)
	garlicSafeNamePattern = regexp.MustCompile(`[^A-Za-z0-9_.-]`)
)

type garlicJobFile struct {
	Name string
	Path string
}

type garlicFileJobProgress struct {
	Message            string
	Phase              string
	FilesTotal         int
	FilesDone          int
	UploadedBytes      int64
	UploadTotalBytes   int64
	DownloadedBytes    int64
	DownloadTotalBytes int64
}

// decryptSaves uploads the downloaded PS5 container images to the personal
// GarlicSaves service and writes the decrypted batch ZIP to resultPath.
func (c *garlicClient) decryptSaves(ctx context.Context, files []garlicJobFile, resultPath string) error {
	return c.decryptSavesWithProgress(ctx, files, resultPath, nil)
}

func (c *garlicClient) decryptSavesWithProgress(ctx context.Context, files []garlicJobFile, resultPath string, progress func(garlicFileJobProgress)) error {
	if len(files) == 0 {
		return fmt.Errorf("没有可解密的存档文件")
	}
	fields := map[string]string{
		"operation":       "decrypt",
		"include_sce_sys": "true",
		"platform":        "ps5",
	}
	return c.runGarlicFileJob(ctx, fields, files, resultPath, progress)
}

type garlicInputFile struct {
	name string
	path string
	size int64
}

func garlicSafeFileName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	name = garlicSafeNamePattern.ReplaceAllString(name, "_")
	if len(name) > 120 {
		name = name[:120]
	}
	if name == "" || name == "." || name == ".." {
		return "save.bin"
	}
	return name
}

func (c *garlicClient) runGarlicFileJob(ctx context.Context, fields map[string]string, files []garlicJobFile, resultPath string, progress func(garlicFileJobProgress)) error {
	return c.runGarlicFileJobLabeled(ctx, "解密", fields, files, resultPath, progress)
}

func (c *garlicClient) runGarlicFileJobLabeled(ctx context.Context, label string, fields map[string]string, files []garlicJobFile, resultPath string, progress func(garlicFileJobProgress)) error {
	if _, _, ok := c.credentials(); !ok {
		return fmt.Errorf("请先在设置 → 存档服务中连接个人账号")
	}
	inputs := make([]garlicInputFile, 0, len(files))
	var total int64
	for _, file := range files {
		if strings.TrimSpace(file.Path) == "" {
			return fmt.Errorf("存档文件路径为空")
		}
		info, err := os.Stat(file.Path)
		if err != nil || info.IsDir() {
			return fmt.Errorf("无法读取待%s的存档文件：%s", label, filepath.Base(file.Path))
		}
		name := file.Name
		if strings.TrimSpace(name) == "" {
			name = filepath.Base(file.Path)
		}
		inputs = append(inputs, garlicInputFile{name: garlicSafeFileName(name), path: file.Path, size: info.Size()})
		total += info.Size()
	}
	if c.moonEnabled.Load() {
		return c.moonFiles(ctx, fields, inputs, resultPath, progress)
	}
	submitted := make(map[string]string, len(fields)+1)
	for key, value := range fields {
		submitted[key] = value
	}
	client := c.fileHTTPClient()
	report := func(value garlicFileJobProgress) {
		if progress != nil {
			progress(value)
		}
	}
	report(garlicFileJobProgress{
		Phase:            "uploading",
		FilesTotal:       len(inputs),
		UploadTotalBytes: total,
	})
	chunked := total > garlicChunkThresholdBytes
	if chunked {
		uploadIDs := make([]string, 0, len(inputs))
		var uploaded int64
		for index, input := range inputs {
			fileIndex := index
			uploadedBefore := uploaded
			uploadID, err := c.uploadGarlicChunks(ctx, client, input, func(sent int64) {
				report(garlicFileJobProgress{
					Phase:            "uploading",
					FilesTotal:       len(inputs),
					FilesDone:        fileIndex,
					UploadedBytes:    uploadedBefore + sent,
					UploadTotalBytes: total,
				})
			})
			if err != nil {
				return fmt.Errorf("上传存档失败：%w", err)
			}
			uploaded += input.size
			report(garlicFileJobProgress{
				Phase:            "uploading",
				FilesTotal:       len(inputs),
				FilesDone:        index + 1,
				UploadedBytes:    uploaded,
				UploadTotalBytes: total,
			})
			uploadIDs = append(uploadIDs, uploadID)
		}
		encoded, err := json.Marshal(uploadIDs)
		if err != nil {
			return fmt.Errorf("无法生成存档任务请求")
		}
		submitted["upload_ids"] = string(encoded)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range submitted {
		if err := writer.WriteField(key, value); err != nil {
			return fmt.Errorf("无法生成存档任务请求")
		}
	}
	if !chunked {
		for _, input := range inputs {
			part, err := writer.CreateFormFile("files", input.name)
			if err != nil {
				return fmt.Errorf("无法生成存档任务请求")
			}
			file, err := os.Open(input.path)
			if err != nil {
				return fmt.Errorf("无法读取待%s的存档文件", label)
			}
			_, copyErr := io.Copy(part, file)
			_ = file.Close()
			if copyErr != nil {
				return fmt.Errorf("无法读取待%s的存档文件", label)
			}
		}
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("无法生成存档任务请求")
	}
	status, data, _, err := c.requestWithClient(ctx, client, http.MethodPost, "/api/v1/jobs", body.Bytes(), writer.FormDataContentType(), true)
	if err != nil {
		return fmt.Errorf("创建%s任务失败：%w", label, err)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		c.markAuthLost()
		return fmt.Errorf("存档服务授权已失效，请重新连接")
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("%s", garlicErrorText(status, data, ""))
	}
	created, err := garlicJSON(data)
	if err != nil {
		return err
	}
	jobID, _ := created["job_id"].(string)
	if !garlicJobIDPattern.MatchString(jobID) {
		return fmt.Errorf("存档服务返回了无效的任务信息")
	}
	acceptedJob := parseServiceJob(created)
	acceptedJob.ID = jobID
	acceptedJob.Operation = fields["operation"]
	if acceptedJob.Status == "" {
		acceptedJob.Status = "submitted"
	}
	c.rememberServiceJob(acceptedJob)
	report(garlicFileJobProgress{
		Phase:            "processing",
		FilesTotal:       len(inputs),
		FilesDone:        len(inputs),
		UploadedBytes:    total,
		UploadTotalBytes: total,
	})
	if err := c.waitGarlicFileJob(ctx, client, jobID, func(job SaveServiceJob) {
		if job.Operation == "" {
			job.Operation = fields["operation"]
		}
		c.rememberServiceJob(job)
		report(garlicFileJobProgress{Phase: "processing", Message: serviceJobMessage(job), FilesTotal: len(inputs), FilesDone: len(inputs), UploadedBytes: total, UploadTotalBytes: total})
	}); err != nil {
		return err
	}
	report(garlicFileJobProgress{
		Phase:            "downloading",
		FilesTotal:       len(inputs),
		FilesDone:        len(inputs),
		UploadedBytes:    total,
		UploadTotalBytes: total,
	})
	if _, err := c.downloadGarlicResult(ctx, c.resultHTTPClient(), "/api/v1/jobs/"+jobID+"/result", resultPath,
		func(downloaded, resultTotal int64) {
			report(garlicFileJobProgress{
				Phase:              "downloading",
				FilesTotal:         len(inputs),
				FilesDone:          len(inputs),
				UploadedBytes:      total,
				UploadTotalBytes:   total,
				DownloadedBytes:    downloaded,
				DownloadTotalBytes: resultTotal,
			})
		}); err != nil {
		return fmt.Errorf("下载%s结果失败：%w", label, err)
	}
	return nil
}

func (c *garlicClient) uploadGarlicChunks(ctx context.Context, client *http.Client, input garlicInputFile, onProgress func(int64)) (string, error) {
	payload, err := json.Marshal(map[string]any{
		"filename":   input.name,
		"total_size": input.size,
		"chunk_size": garlicUploadChunkBytes,
	})
	if err != nil {
		return "", fmt.Errorf("无法生成存档上传请求")
	}
	status, data, _, err := c.requestWithClient(ctx, client, http.MethodPost, "/api/upload/init", payload, "application/json", true)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		c.markAuthLost()
		return "", fmt.Errorf("存档服务授权已失效，请重新连接")
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("%s", garlicErrorText(status, data, ""))
	}
	created, err := garlicJSON(data)
	if err != nil {
		return "", err
	}
	uploadID, _ := created["upload_id"].(string)
	if !garlicUploadIDPattern.MatchString(uploadID) {
		return "", fmt.Errorf("存档服务返回了无效的上传信息")
	}
	file, err := os.Open(input.path)
	if err != nil {
		return "", fmt.Errorf("无法读取待上传的存档文件")
	}
	defer file.Close()
	chunkSize := garlicUploadChunkBytes
	if supplied, ok := created["chunk_size"]; ok {
		n, valid := serviceNumber(supplied)
		if !valid || n < 1 || n > 50<<20 || n != float64(int64(n)) {
			return "", fmt.Errorf("存档服务返回了无效的分片大小")
		}
		chunkSize = int64(n)
	}
	for index, offset := 0, int64(0); offset < input.size; index, offset = index+1, offset+chunkSize {
		remaining := input.size - offset
		size := chunkSize
		if remaining < size {
			size = remaining
		}
		chunk := make([]byte, int(size))
		if _, err := io.ReadFull(file, chunk); err != nil {
			return "", fmt.Errorf("读取待上传的存档分片失败")
		}
		var status int
		var data []byte
		var err error
		for attempt := 0; attempt < garlicChunkRetryAttempts; attempt++ {
			var sent int64
			reader := &garlicUploadProgressReader{
				reader: bytes.NewReader(chunk),
				onRead: func(count int64) {
					sent += count
					if onProgress != nil {
						onProgress(offset + sent)
					}
				},
			}
			status, data, _, err = c.requestStreamWithClient(ctx, client, http.MethodPost,
				"/api/upload/"+uploadID+"/chunk/"+strconv.Itoa(index), reader, int64(len(chunk)), "application/octet-stream", true)
			retryable := err != nil || status == http.StatusRequestTimeout ||
				status == http.StatusTooManyRequests || status >= 500
			if !retryable {
				break
			}
			if attempt+1 >= garlicChunkRetryAttempts {
				if err != nil {
					return "", err
				}
				return "", fmt.Errorf("%s", garlicErrorText(status, data, ""))
			}
			delay := time.Second << attempt
			if status == http.StatusTooManyRequests {
				delay = garlicRetryAfter(data, delay)
			}
			if waitErr := waitGarlicContext(ctx, delay); waitErr != nil {
				return "", waitErr
			}
		}
		if err != nil {
			return "", err
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			c.markAuthLost()
			return "", fmt.Errorf("存档服务授权已失效，请重新连接")
		}
		if status < 200 || status >= 300 {
			return "", fmt.Errorf("%s", garlicErrorText(status, data, ""))
		}
		if onProgress != nil {
			onProgress(offset + size)
		}
	}
	status, data, _, err = c.requestWithClient(ctx, client, http.MethodPost, "/api/upload/"+uploadID+"/complete", nil, "", true)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		c.markAuthLost()
		return "", fmt.Errorf("存档服务授权已失效，请重新连接")
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("%s", garlicErrorText(status, data, ""))
	}
	return uploadID, nil
}

func (c *garlicClient) waitGarlicFileJob(ctx context.Context, client *http.Client, jobID string, observers ...func(SaveServiceJob)) error {
	started := time.Now()
	lastState := ""
	delay := garlicJobInitialPoll
	for {
		if err := waitGarlicContext(ctx, delay); err != nil {
			return err
		}
		status, data, _, err := c.requestWithClient(ctx, client, http.MethodGet, "/api/v1/jobs/"+jobID, nil, "", true)
		if err != nil {
			return fmt.Errorf("查询解密任务失败：%w", err)
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			c.markAuthLost()
			return fmt.Errorf("存档服务授权已失效，请重新连接")
		}
		if status == http.StatusTooManyRequests {
			delay = garlicRetryAfter(data, delay)
			continue
		}
		if status >= 500 {
			if delay < garlicJobMaxPoll {
				delay += 500 * time.Millisecond
			}
			continue
		}
		if status < 200 || status >= 300 {
			return fmt.Errorf("%s", garlicErrorText(status, data, ""))
		}
		state, err := garlicJSON(data)
		if err != nil {
			return err
		}
		job := parseServiceJob(state)
		if job.ID == "" {
			job.ID = jobID
		}
		c.rememberServiceJob(job)
		pos, total := -1, -1
		if job.QueuePosition != nil {
			pos = *job.QueuePosition
		}
		if job.QueueTotal != nil {
			total = *job.QueueTotal
		}
		signature := fmt.Sprintf("%s/%d/%d", job.Status, pos, total)
		if signature != lastState {
			c.logJobState(job, time.Since(started).Milliseconds())
			lastState = signature
		}
		for _, observe := range observers {
			observe(job)
		}
		jobStatus, _ := state["status"].(string)
		switch strings.ToLower(jobStatus) {
		case "done":
			return nil
		case "failed", "error", "cancelled":
			return fmt.Errorf("%s", garlicErrorText(status, data, "存档服务解密任务失败"))
		default:
			if c.moonEnabled.Load() {
				delay = garlicRetryAfter(data, min(delay, 3*time.Second))
				continue
			}
			if delay < garlicJobMaxPoll {
				delay += 500 * time.Millisecond
			}
		}
	}
}

func (c *garlicClient) downloadGarlicResult(ctx context.Context, client *http.Client, path, resultPath string,
	onProgress func(downloaded, total int64)) (int64, error) {
	endpoint, err := c.endpoint(path)
	if err != nil {
		return 0, err
	}
	requestCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/zip, application/octet-stream, */*")
	req.Header.Set("User-Agent", "xcsaveps5/"+c.version)
	c.mu.Lock()
	workerKey, installationID := c.workerKey, c.installationID
	c.mu.Unlock()
	if workerKey == "" || installationID == "" {
		return 0, errGarlicSignedOut
	}
	req.Header.Set("X-Worker-Key", workerKey)
	req.Header.Set("X-Installation-Id", installationID)
	response, err := c.logs.request("GarlicSaves", client, req)
	if err != nil {
		return 0, garlicNetworkError(err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		c.markAuthLost()
		return 0, fmt.Errorf("存档服务授权已失效，请重新连接")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(response.Body, garlicMaxResponse))
		return 0, fmt.Errorf("%s", garlicErrorText(response.StatusCode, data, ""))
	}
	if response.ContentLength > garlicFileJobResultMaxBytes {
		return 0, fmt.Errorf("存档服务返回的解密结果过大")
	}
	if strings.TrimSpace(resultPath) == "" {
		return 0, fmt.Errorf("缺少解密结果保存路径")
	}
	if err := os.MkdirAll(filepath.Dir(resultPath), 0o700); err != nil {
		return 0, err
	}
	temporary, err := os.CreateTemp(filepath.Dir(resultPath), ".garlic-result-*")
	if err != nil {
		return 0, err
	}
	temporaryName := temporary.Name()
	success := false
	defer func() {
		_ = temporary.Close()
		if !success {
			_ = os.Remove(temporaryName)
		}
	}()
	total := response.ContentLength
	if total < 0 {
		total = 0
	}
	if onProgress != nil {
		onProgress(0, total)
	}
	idle := time.AfterFunc(garlicResultIdleTimeout, cancel)
	defer idle.Stop()
	buffer := make([]byte, 256*1024)
	written := int64(0)
	for {
		count, readErr := response.Body.Read(buffer)
		if count > 0 {
			idle.Reset(garlicResultIdleTimeout)
			if written+int64(count) > garlicFileJobResultMaxBytes {
				return 0, fmt.Errorf("存档服务返回的解密结果过大")
			}
			if _, writeErr := temporary.Write(buffer[:count]); writeErr != nil {
				return 0, fmt.Errorf("无法保存 GarlicSaves 解密结果")
			}
			written += int64(count)
			if onProgress != nil {
				onProgress(written, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			if requestCtx.Err() != nil {
				if ctx.Err() != nil {
					return 0, fmt.Errorf("GarlicSaves 结果下载已取消")
				}
				return 0, fmt.Errorf("GarlicSaves 结果下载超时：%s 未收到新数据", garlicResultIdleTimeout)
			}
			return 0, fmt.Errorf("GarlicSaves 结果下载失败，请稍后重试")
		}
	}
	if written == 0 || response.ContentLength >= 0 && written != response.ContentLength {
		return 0, fmt.Errorf("GarlicSaves 结果下载不完整，请重试下载")
	}
	if err := temporary.Close(); err != nil {
		return 0, fmt.Errorf("无法保存 GarlicSaves 解密结果")
	}
	if err := os.Rename(temporaryName, resultPath); err != nil {
		return 0, fmt.Errorf("无法保存 GarlicSaves 解密结果")
	}
	success = true
	return written, nil
}
