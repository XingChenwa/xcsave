package modulehub

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Only public release assets are sent to accelerators. Release metadata and
// trusted digests always come from GitHub; no account headers are forwarded.
func DownloadClientUpdate(ctx context.Context, release Release, destination string, progress func(int64, int64)) (string, int64, error) {
	if release.Size <= 0 || !HashPattern.MatchString(release.SHA256) {
		return "", 0, fmt.Errorf("客户端更新校验信息无效")
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		return "", 0, fmt.Errorf("更新目标已存在或不可访问")
	}
	source := release.DownloadURL
	if PublicGitHubAsset(source) == "" || !strings.HasPrefix(source, "https://github.com/"+ClientReleaseRepository+"/releases/download/v"+release.Version+"/") {
		return "", 0, fmt.Errorf("客户端更新地址无效")
	}
	candidates := []string{source}
	for _, route := range []string{"gh-proxy.org", "edgeone.gh-proxy.org", "hk.gh-proxy.org", "ghfast.top", "gh-proxy.com"} {
		candidate, err := GitHubDownloadRoute(source, route)
		if err == nil {
			candidates = append(candidates, candidate)
		}
	}
	transport := newClientUpdateTransport(defaultClientUpdateNetwork())
	defer transport.CloseIdleConnections()
	candidates = rankClientUpdateRoutes(ctx, candidates, release.Size, transport)
	client := &http.Client{Transport: transport, Timeout: 10 * time.Minute, CheckRedirect: checkClientUpdateRedirect}
	fetch := func(ctx context.Context, source, target string, options FetchOptions) (string, int64, error) {
		if !trustedClientUpdateURL(source) {
			return "", 0, fmt.Errorf("客户端更新地址无效")
		}
		return downloadWithClient(ctx, source, target, options, client)
	}
	return fetchVerifiedClientUpdate(ctx, release, destination, progress, candidates, fetch)
}

func fetchVerifiedClientUpdate(ctx context.Context, release Release, destination string, progress func(int64, int64), candidates []string, fetch func(context.Context, string, string, FetchOptions) (string, int64, error)) (string, int64, error) {
	var last error
	for _, candidate := range candidates {
		if ctx.Err() != nil {
			return "", 0, ctx.Err()
		}
		hash, size, err := fetch(ctx, candidate, destination, FetchOptions{PublicOnly: true, Limit: release.Size, Progress: progress})
		if err == nil && hash == release.SHA256 && size == release.Size {
			return hash, size, nil
		}
		if err == nil {
			err = fmt.Errorf("更新包校验失败")
			_ = os.Remove(destination)
		}
		last = err
		if progress != nil {
			progress(0, release.Size)
		}
	}
	return "", 0, &clientUpdateDownloadError{cause: last}
}

func rankClientUpdateRoutes(ctx context.Context, candidates []string, total int64, transport http.RoundTripper) []string {
	type result struct {
		url      string
		duration time.Duration
		index    int
		valid    bool
	}
	results := make([]result, len(candidates))
	var group sync.WaitGroup
	for i, candidate := range candidates {
		group.Add(1)
		go func(i int, candidate string) {
			defer group.Done()
			result := result{url: candidate, index: i}
			defer func() { results[i] = result }()
			probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
			defer cancel()
			request, err := http.NewRequestWithContext(probeCtx, http.MethodGet, candidate, nil)
			if err != nil {
				return
			}
			sample := min(total, int64(128<<10))
			if sample <= 0 {
				return
			}
			request.Header.Set("Range", fmt.Sprintf("bytes=0-%d", sample-1))
			request.Header.Set("User-Agent", "xcsave-client-update")
			client := http.Client{Transport: transport, CheckRedirect: checkClientUpdateRedirect}
			started := time.Now()
			response, err := client.Do(request)
			if err != nil {
				return
			}
			defer response.Body.Close()
			if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
				return
			}
			if response.StatusCode == http.StatusPartialContent {
				size, ok := contentRangeSize(response.Header.Get("Content-Range"))
				if !ok || size != total {
					return
				}
			}
			n, err := io.Copy(io.Discard, io.LimitReader(response.Body, sample))
			if err != nil || n != sample {
				return
			}
			result.valid = true
			result.duration = time.Since(started)
		}(i, candidate)
	}
	group.Wait()
	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if a.valid != b.valid {
			return a.valid
		}
		if a.valid {
			return a.duration < b.duration
		}
		return a.index < b.index
	})
	ordered := make([]string, len(results))
	for i, result := range results {
		ordered[i] = result.url
	}
	return ordered
}
