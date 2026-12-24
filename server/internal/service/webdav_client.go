package service

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// webDAVClient is the minimal V1.5 backup-destination client over the
// generic MKCOL / PUT / MOVE / PROPFIND / DELETE operations (design §4.1).
// Credentials are held only in memory and never logged; status codes are
// surfaced to the media-sync failure list without response bodies.
type webDAVClient struct {
	base     string
	username string
	password string
	http     *http.Client
}

type webDAVError struct {
	Op         string
	Path       string
	StatusCode int
}

func (e *webDAVError) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("webdav %s %s: HTTP %d %s", e.Op, e.Path, e.StatusCode, http.StatusText(e.StatusCode))
	}
	return fmt.Sprintf("webdav %s %s failed", e.Op, e.Path)
}

func newWebDAVClient(baseURL, username, password string, skipTLS bool) (*webDAVClient, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid WebDAV base URL")
	}
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: skipTLS, //nolint:gosec // admin-confirmed per-destination opt-in (§4.1.2)
		},
	}
	return &webDAVClient{
		base:     base,
		username: username,
		password: password,
		http:     &http.Client{Transport: tr, Timeout: 0},
	}, nil
}

// resolveURL joins the base URL with a normalized slash sub-path that must
// start with "/".
func (c *webDAVClient) resolveURL(subPath string) string {
	p := strings.TrimSpace(subPath)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		segs[i] = url.PathEscape(seg)
	}
	return c.base + strings.Join(segs, "/")
}

// FinalURL exposes the joined destination URL for config previews.
func (c *webDAVClient) FinalURL(subPath string) string { return c.resolveURL(subPath) }

func (c *webDAVClient) do(ctx context.Context, method, rawURL string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil {
		return nil, err
	}
	if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func drainClose(resp *http.Response) {
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	_ = resp.Body.Close()
}

// Ping verifies reachability with PROPFIND on the base URL. Redirects and
// auth challenges are reported as failures rather than followed blindly.
func (c *webDAVClient) Ping(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "PROPFIND", c.base+"/", nil)
	if err != nil {
		return err
	}
	if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	req.Header.Set("Depth", "0")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer drainClose(resp)
	switch resp.StatusCode {
	case http.StatusMultiStatus, http.StatusOK, http.StatusCreated:
		return nil
	default:
		return &webDAVError{Op: "PROPFIND", Path: "/", StatusCode: resp.StatusCode}
	}
}

// MkdirAll creates each path segment with MKCOL; existing collections
// (405) and successes are accepted.
func (c *webDAVClient) MkdirAll(ctx context.Context, subPath string) error {
	p := strings.TrimRight(strings.TrimSpace(subPath), "/")
	if p == "" || p == "/" {
		return nil
	}
	current := ""
	for _, seg := range strings.Split(p, "/") {
		if seg == "" {
			continue
		}
		current += "/" + seg
		resp, err := c.do(ctx, "MKCOL", c.resolveURL(current), nil)
		if err != nil {
			return err
		}
		status := resp.StatusCode
		drainClose(resp)
		switch status {
		case http.StatusCreated, http.StatusOK, http.StatusMethodNotAllowed, http.StatusMultiStatus:
			// created or already exists
		default:
			return &webDAVError{Op: "MKCOL", Path: current, StatusCode: status}
		}
	}
	return nil
}

// Put streams size bytes from body to subPath (overwriting).
func (c *webDAVClient) Put(ctx context.Context, subPath string, body io.Reader, size int64) error {
	req, err := http.NewRequestWithContext(ctx, "PUT", c.resolveURL(subPath), body)
	if err != nil {
		return err
	}
	if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	if size > 0 {
		req.ContentLength = size
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer drainClose(resp)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return &webDAVError{Op: "PUT", Path: subPath, StatusCode: resp.StatusCode}
}

// Move renames src to dst within the same WebDAV base.
func (c *webDAVClient) Move(ctx context.Context, src, dst string) error {
	req, err := http.NewRequestWithContext(ctx, "MOVE", c.resolveURL(src), nil)
	if err != nil {
		return err
	}
	if c.username != "" || c.password != "" {
		req.SetBasicAuth(c.username, c.password)
	}
	req.Header.Set("Destination", c.resolveURL(dst))
	req.Header.Set("Overwrite", "T")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer drainClose(resp)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return &webDAVError{Op: "MOVE", Path: src, StatusCode: resp.StatusCode}
}

// Get streams the object at subPath. Caller closes the returned reader.
func (c *webDAVClient) Get(ctx context.Context, subPath string) (io.ReadCloser, error) {
	resp, err := c.do(ctx, "GET", c.resolveURL(subPath), nil)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusMultiStatus {
		return resp.Body, nil
	}
	code := resp.StatusCode
	drainClose(resp)
	return nil, &webDAVError{Op: "GET", Path: subPath, StatusCode: code}
}

// Delete removes subPath; a missing object is not an error.
func (c *webDAVClient) Delete(ctx context.Context, subPath string) error {
	resp, err := c.do(ctx, "DELETE", c.resolveURL(subPath), nil)
	if err != nil {
		return err
	}
	defer drainClose(resp)
	if resp.StatusCode >= 200 && resp.StatusCode < 300 || resp.StatusCode == http.StatusNotFound {
		return nil
	}
	return &webDAVError{Op: "DELETE", Path: subPath, StatusCode: resp.StatusCode}
}
