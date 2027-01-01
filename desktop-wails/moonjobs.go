package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const moonJobs = "/slot/api/v1/jobs"

var moonUploadID = regexp.MustCompile("^[a-f0-9]{32}$")

func (m *moonService) request(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		res, err := m.requestOnce(ctx, method, path, body, contentType)
		if body != nil || method != http.MethodGet && method != http.MethodHead || attempt >= moonTransferAttempts-1 || ctx.Err() != nil {
			return res, err
		}
		var headers http.Header
		if err != nil {
			if !moonRetryable(err) {
				return res, err
			}
		} else {
			if res.StatusCode != http.StatusRequestTimeout && res.StatusCode != http.StatusTooManyRequests && res.StatusCode < 500 {
				return res, nil
			}
			headers = res.Header
		}
		delay, e := moonRetryDelay(headers, attempt)
		if e != nil {
			if res != nil {
				res.Body.Close()
			}
			return nil, e
		}
		if res != nil {
			if res.StatusCode == http.StatusTooManyRequests && headers.Get("Retry-After") == "" {
				delay = max(delay, time.Second*time.Duration(1<<(attempt+1)))
			}
			res.Body.Close()
		}
		m.http.CloseIdleConnections()
		if e = waitGarlicContext(ctx, delay); e != nil {
			return nil, e
		}
	}
}

func (m *moonService) requestOnce(ctx context.Context, method, path string, body io.Reader, contentType string) (*http.Response, error) {
	token, e := m.token(ctx)
	if e != nil {
		return nil, e
	}
	requestPath := path
	if method == http.MethodGet || method == http.MethodHead {
		u, e := url.Parse(path)
		if e != nil {
			return nil, e
		}
		q := u.Query()
		q.Set("_tr", strconv.FormatUint(moonReadSequence.Add(1), 36)+"-"+strconv.FormatInt(time.Now().UnixNano(), 36))
		u.RawQuery = q.Encode()
		requestPath = u.String()
	}
	requestCtx := ctx
	if method == http.MethodPost && strings.HasPrefix(path, moonJobs+"/uploads/chunk/") {
		requestCtx = moonChunkRequestContext(ctx)
	}
	r, e := http.NewRequestWithContext(requestCtx, method, m.base+requestPath, body)
	if e != nil {
		return nil, e
	}
	if method == http.MethodPost && strings.HasPrefix(path, moonJobs+"/uploads/chunk/") {
		moonWatchChunkBody(r)
	}
	r.Header.Set("X-Worker-Key", token)
	r.Header.Set("Cache-Control", "no-cache, no-store")
	r.Header.Set("Pragma", "no-cache")
	if v, ok := ctx.Value(moonSessionKey{}).(*moonReservation); ok && strings.HasPrefix(path, moonJobs) {
		r.Header.Set("X-Moon-Session", v.SID)
	}
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	client := *m.http
	if isolated, ok := ctx.Value(moonChunkHTTPKey{false}).(*http.Client); ok && method == http.MethodPost && strings.HasPrefix(path, moonJobs+"/uploads/chunk/") {
		client = *isolated
	}
	if strings.Contains(path, "/uploads/complete") {
		client.Timeout = moonIdleBudget + 2*moonConnectBudget
		if base, ok := client.Transport.(*http.Transport); ok {
			transport := base.Clone()
			transport.ResponseHeaderTimeout = moonIdleBudget
			client.Transport = transport
			defer transport.CloseIdleConnections()
		}
	}
	if strings.HasPrefix(path, moonJobs) {
		if !strings.Contains(path, "/uploads/complete") {
			client.Timeout = moonChunkBudget
		}
	}
	if method == http.MethodGet && !strings.HasSuffix(path, "/result") {
		client.Timeout = 20 * time.Second
	}
	if strings.HasSuffix(path, "/result") {
		client.Timeout = 10 * time.Minute
	}
	res, e := m.logs.request("SaveNexus(CN)", &client, r)
	if e != nil {
		return nil, fmt.Errorf("SaveNexus(CN) 网络异常：%w", e)
	}
	if res.StatusCode >= 400 {
		data, readErr := io.ReadAll(io.LimitReader(res.Body, 4096))
		res.Body.Close()
		res.Body = io.NopCloser(bytes.NewReader(data))
		if readErr != nil {
			return nil, readErr
		}
		if !moonAuthorizationFailed(path, res.StatusCode, data) {
			return res, nil
		}
		m.mu.Lock()
		if m.account.Token == token {
			m.expireLocked()
		}
		m.mu.Unlock()
		return nil, errors.New(moonExpiredMessage)
	}
	return res, nil
}
func (m *moonService) call(ctx context.Context, method, path string, body io.Reader, contentType string) (int, []byte, http.Header, error) {
	res, e := m.request(ctx, method, path, body, contentType)
	if e != nil {
		return 0, nil, nil, e
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res.StatusCode, b, res.Header, e
}
func (m *moonService) post(ctx context.Context, path string, in, out any) error {
	var body io.Reader
	ct := "application/json"
	switch v := in.(type) {
	case []byte:
		body = bytes.NewReader(v)
		ct = "application/octet-stream"
	case nil:
		ct = ""
	default:
		b, e := json.Marshal(in)
		if e != nil {
			return e
		}
		body = bytes.NewReader(b)
	}
	status, b, _, e := m.call(ctx, "POST", path, body, ct)
	if e != nil {
		return e
	}
	if status == 401 {
		return errors.New("SaveNexus(CN) 授权已失效，请重新连接")
	}
	if status == 409 {
		return errors.New("SaveNexus(CN) 任务或预占状态已变化，请重新检查本次传输")
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("SaveNexus(CN) 提交失败（HTTP %d）", status)
	}
	if out != nil && json.Unmarshal(b, out) != nil {
		return errors.New("SaveNexus(CN) 响应格式无效")
	}
	return nil
}

func (m *moonService) submitFile(ctx context.Context, fields map[string]string, in garlicInputFile, progress func(int64, int64)) (string, error) {
	if in.size <= 0 || in.size > 1<<30 {
		return "", errors.New("SaveNexus(CN) 单次上传必须大于 0 且不超过 1 GiB")
	}
	tmp, e := os.CreateTemp("", "moon-*.part")
	if e != nil {
		return "", e
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	hash := sha256.New()
	w := multipart.NewWriter(io.MultiWriter(tmp, hash))
	for k, v := range fields {
		if e = w.WriteField(k, v); e != nil {
			return "", e
		}
	}
	part, e := w.CreateFormFile("files", in.name)
	if e != nil {
		return "", e
	}
	f, e := os.Open(in.path)
	if e != nil {
		return "", e
	}
	n, e := io.Copy(part, io.LimitReader(f, in.size+1))
	f.Close()
	if e != nil || n != in.size {
		return "", errors.New("上传期间存档大小变化或读取失败")
	}
	if e = w.Close(); e != nil {
		return "", e
	}
	total, e := tmp.Seek(0, io.SeekCurrent)
	if e != nil || total > 1<<30 {
		return "", errors.New("SaveNexus(CN) 上传请求超过 1 GiB")
	}
	if _, e = tmp.Seek(0, io.SeekStart); e != nil {
		return "", e
	}
	var init struct {
		ID   string `json:"upload_id"`
		Size int    `json:"chunk_size"`
	}
	e = m.post(ctx, moonJobs+"/uploads/init", map[string]any{"total_size": total, "sha256": fmt.Sprintf("%x", hash.Sum(nil)), "content_type": w.FormDataContentType()}, &init)
	if e != nil {
		return "", e
	}
	if !moonUploadID.MatchString(init.ID) || init.Size < 1 || init.Size > 8<<20 {
		return "", errors.New("SaveNexus(CN) 分片参数无效")
	}
	if e = m.uploadChunks(ctx, tmp, total, init.Size, init.ID, progress); e != nil {
		return "", e
	}
	var job struct {
		ID string `json:"job_id"`
	}
	if v, ok := ctx.Value(moonSessionKey{}).(*moonReservation); ok {
		v.submitted = true
	}
	if e = m.post(ctx, moonJobs+"/uploads/complete?upload_id="+init.ID, nil, &job); e != nil {
		return "", e
	}
	if !garlicJobIDPattern.MatchString(job.ID) {
		return "", errors.New("SaveNexus(CN) 任务编号无效")
	}
	c.rememberServiceJob(SaveServiceJob{ID: job.ID, Operation: fields["operation"], Status: "submitted"})
	if progress != nil {
		progress(total, total)
	}
	return job.ID, nil
}

func (m *moonService) fetch(ctx context.Context, id, path string, progress func(int64, int64)) error {
	result := moonJobs + "/" + id + "/result"
	tryCDN := true
	originRetries := 0
	for {
		var res *http.Response
		var e error
		if tryCDN {
			res, e = m.cdnResult(ctx, result)
		}
		if e != nil {
			return e
		}
		fromCDN := res != nil
		tryCDN = false
		if res == nil {
			res, e = m.request(ctx, http.MethodGet, result, nil, "")
			if e != nil {
				return e
			}
		}
		if res.StatusCode == 202 || res.StatusCode == 429 || res.StatusCode == 503 {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
			res.Body.Close()
			delay, delayErr := moonRetryDelay(res.Header, 0)
			if delayErr != nil {
				return delayErr
			}
			if e = waitGarlicContext(ctx, max(delay, garlicRetryAfter(b, time.Second))); e != nil {
				return e
			}
			continue
		}
		if res.StatusCode != 200 {
			res.Body.Close()
			return fmt.Errorf("SaveNexus(CN) 结果下载失败（HTTP %d）", res.StatusCode)
		}
		e = writeMoonDownload(res, path, progress)
		res.Body.Close()
		if e != nil && fromCDN && ctx.Err() == nil {
			var fileError *os.PathError
			if errors.As(e, &fileError) {
				return e
			}
			// A partial edge response is discarded by writeMoonDownload. Retry
			// only this same result GET, with a fresh authenticated origin request.
			m.cdn.failed(false)
			m.cdnLog(false, res.StatusCode, time.Now(), true)
			continue
		}
		if e != nil && ctx.Err() == nil && originRetries < moonTransferAttempts-1 &&
			(moonRetryable(e) || errors.Is(e, io.ErrUnexpectedEOF)) {
			originRetries++
			if progress != nil {
				progress(0, res.ContentLength)
			}
			if waitErr := waitGarlicContext(ctx, time.Duration(originRetries)*350*time.Millisecond); waitErr != nil {
				return waitErr
			}
			continue
		}
		return e
	}
}

func writeMoonDownload(res *http.Response, path string, progress func(int64, int64)) (err error) {
	if res.ContentLength > garlicFileJobResultMaxBytes {
		return errors.New("SaveNexus(CN) 返回的压缩包过大")
	}
	out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	complete := false
	defer func() {
		_ = out.Close()
		if !complete {
			_ = os.Remove(path)
		}
	}()
	var count int64
	buf := make([]byte, 128<<10)
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			count += int64(n)
			if count > garlicFileJobResultMaxBytes {
				return errors.New("结果超过大小限制")
			}
			if _, e = out.Write(buf[:n]); e != nil {
				return e
			}
			if progress != nil {
				progress(count, res.ContentLength)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if count == 0 || res.ContentLength >= 0 && count != res.ContentLength {
		return fmt.Errorf("SaveNexus(CN) 下载不完整：%w", io.ErrUnexpectedEOF)
	}
	if e = out.Close(); e != nil {
		return e
	}
	complete = true
	return nil
}

// Each result is downloaded in full for the current operation. Validate CRC
// before exposing any archive, and only merge files under the expected root.
func checkMoonResult(path, source string, merged *zip.Writer, left *int64) error {
	z, e := zip.OpenReader(path)
	if e != nil {
		return errors.New("SaveNexus(CN) 结果不是有效的 ZIP")
	}
	defer z.Close()
	seen := make(map[string]bool)
	if len(z.File) > 8192 {
		return errors.New("结果文件数量超限")
	}
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") {
			return errors.New("结果包含无效路径")
		}
		if f.Mode().IsDir() {
			continue
		}
		lower := strings.ToLower(name)
		if !f.Mode().IsRegular() || seen[lower] || f.UncompressedSize64 > uint64(*left) {
			return errors.New("结果包含重复、过大或无效的文件")
		}
		seen[lower] = true
		r, err := f.Open()
		if err != nil {
			return err
		}
		n, err := io.Copy(io.Discard, io.LimitReader(r, *left+1))
		r.Close()
		if err != nil || n != int64(f.UncompressedSize64) {
			return errors.New("SaveNexus(CN) 结果校验失败")
		}
		*left -= n
		if merged != nil {
			root, _, ok := strings.Cut(name, "/")
			if !ok || (root != source && root != strings.TrimPrefix(source, "sdimg_")) {
				return errors.New("返回的存档与上传的镜像不匹配")
			}
			if err = merged.Copy(f); err != nil {
				return err
			}
		}
	}
	if len(seen) == 0 {
		return errors.New("SaveNexus(CN) 返回了空文件包")
	}
	return nil
}

func (c *garlicClient) moonFiles(ctx context.Context, fields map[string]string, inputs []garlicInputFile, resultPath string, progress func(garlicFileJobProgress)) error {
	if len(inputs) == 0 {
		return errors.New("缺少待处理的镜像")
	}
	if _, e := os.Lstat(resultPath); !os.IsNotExist(e) {
		return errors.New("存档结果路径已存在或不可访问")
	}
	if e := os.MkdirAll(filepath.Dir(resultPath), 0700); e != nil {
		return e
	}
	dir, e := os.MkdirTemp(filepath.Dir(resultPath), ".moon-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "output.zip")
	var merged *zip.Writer
	var output *os.File
	if len(inputs) > 1 {
		output, e = os.Create(path)
		if e != nil {
			return e
		}
		defer output.Close()
		merged = zip.NewWriter(output)
	}
	left := garlicFileJobResultMaxBytes
	state := garlicFileJobProgress{FilesTotal: len(inputs)}
	emit := func(p string) {
		state.Phase = p
		if p != "processing" {
			state.Message = ""
		}
		if progress != nil {
			progress(state)
		}
	}
	for i, in := range inputs {
		state = garlicFileJobProgress{FilesTotal: len(inputs), FilesDone: i, UploadTotalBytes: in.size}
		emit("uploading")
		id, e := c.moon.submitFile(ctx, fields, in, func(n, total int64) { state.UploadedBytes = n; state.UploadTotalBytes = total; emit("uploading") })
		if e != nil {
			return e
		}
		emit("processing")
		if e = c.waitGarlicFileJob(ctx, c.fileHTTPClient(), id, func(job SaveServiceJob) {
			if job.Operation == "" {
				job.Operation = fields["operation"]
			}
			c.rememberServiceJob(job)
			state.Message = serviceJobMessage(job)
			emit("processing")
		}); e != nil {
			return e
		}
		file := path
		if merged != nil {
			file = filepath.Join(dir, "part.zip")
		}
		emit("downloading")
		if e = c.moon.fetch(ctx, id, file, func(n, total int64) {
			state.DownloadedBytes = n
			state.DownloadTotalBytes = max(total, 0)
			emit("downloading")
		}); e != nil {
			return e
		}
		if e = checkMoonResult(file, in.name, merged, &left); e != nil {
			return e
		}
		if merged != nil {
			if e = os.Remove(file); e != nil {
				return e
			}
		}
		state.FilesDone++
		emit("downloading")
	}
	if merged != nil {
		if e = merged.Close(); e != nil {
			return e
		}
		if e = output.Close(); e != nil {
			return e
		}
	}
	return os.Link(path, resultPath)
}
