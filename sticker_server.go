package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Only public sticker files are eligible. Never send chat credentials,
// user uploads, private favorites or /api/me to the shared cache.
var publicSticker = regexp.MustCompile(`^/(emoji/[a-z_]{1,32}\.png|emoji-search\.json|stickers/((packs|extra-packs|dupes)\.json|[a-z]{1,32}/(thumbs/)?[a-z0-9_]{1,80}\.(webp|gif|png)))$`)

func getPublicSticker(ctx context.Context, origin, path string) ([]byte, error) {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
	if e != nil {
		return nil, e
	}
	client := http.Client{Transport: route(ctx).clientTransport(), Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return nil, e
	}
	defer resp.Body.Close()
	cc := strings.ToLower(resp.Header.Get("Cache-Control"))
	if resp.StatusCode != 200 || strings.Contains(cc, "private") || strings.Contains(cc, "no-store") {
		return nil, errors.New("resource unavailable")
	}
	data, e := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if e != nil || len(data) == 0 || len(data) > 8<<20 {
		return nil, errors.New("invalid sticker size")
	}
	if strings.HasSuffix(path, ".json") {
		if !json.Valid(data) {
			return nil, errors.New("invalid catalog")
		}
	} else if _, e = preparePaste(data); e != nil {
		return nil, e
	}
	return data, nil
}
func (s *session) stickerResource(op, path string, out any) error {
	if s.cacheOrigin != "" && publicSticker.MatchString(path) {
		ctx, cancel := context.WithTimeout(s.ctx, 3*time.Second)
		data, e := getPublicSticker(ctx, s.cacheOrigin, path)
		cancel()
		if e == nil {
			if b, ok := out.(*[]byte); ok {
				*b = data
				return nil
			}
			if json.Unmarshal(data, out) == nil {
				return nil
			}
		}
	}
	return s.call(op, path, nil, out)
}

type cachedSticker struct {
	data    []byte
	expires time.Time
}
type stickerServer struct {
	origin  string
	mu      sync.Mutex
	items   map[string]cachedSticker
	pending map[string]chan struct{}
	size    int
}

func newStickerServer(origin string) *stickerServer {
	return &stickerServer{origin: origin, items: map[string]cachedSticker{}, pending: map[string]chan struct{}{}}
}
func (c *stickerServer) get(ctx context.Context, path string) ([]byte, error) {
	for {
		c.mu.Lock()
		old := c.items[path]
		if time.Now().Before(old.expires) {
			c.mu.Unlock()
			return old.data, nil
		}
		if done := c.pending[path]; done != nil {
			c.mu.Unlock()
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if len(c.pending) >= 8 {
			c.mu.Unlock()
			return nil, errors.New("busy")
		}
		done := make(chan struct{})
		c.pending[path] = done
		c.mu.Unlock()
		data, e := getPublicSticker(ctx, c.origin, path)
		c.mu.Lock()
		delete(c.pending, path)
		close(done)
		if e == nil {
			c.size -= len(c.items[path].data)
			delete(c.items, path)
			for key, item := range c.items {
				if c.size+len(data) <= cacheLimit && len(c.items) < 8192 {
					break
				}
				c.size -= len(item.data)
				delete(c.items, key)
			}
			ttl := 24 * time.Hour
			if strings.HasSuffix(path, ".json") {
				ttl = 15 * time.Minute
			}
			c.items[path] = cachedSticker{data, time.Now().Add(ttl)}
			c.size += len(data)
		}
		c.mu.Unlock()
		return data, e
	}
}
func (c *stickerServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if r.Method != "GET" || r.URL.RawQuery != "" || !publicSticker.MatchString(path) {
		http.NotFound(w, r)
		return
	}
	data, e := c.get(r.Context(), path)
	if e != nil {
		http.Error(w, "unavailable", http.StatusBadGateway)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasSuffix(path, ".json") {
		w.Header().Set("Content-Type", "application/json")
	} else {
		w.Header().Set("Content-Type", http.DetectContentType(data))
	}
	w.Write(data)
}
func serveStickers(origin string) error {
	addr := os.Getenv("JINHUAN_CACHE_LISTEN")
	if addr == "" {
		addr = "127.0.0.1:8789"
	}
	srv := http.Server{Addr: addr, Handler: newStickerServer(origin), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384}
	fmt.Println("公开表情缓存服务", addr)
	return srv.ListenAndServe()
}
