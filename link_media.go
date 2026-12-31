package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	cd "github.com/chromedp/chromedp"
)

var previewMediaPath = regexp.MustCompile(`^/api/chat/messages/[1-9][0-9]*/preview/(link/cover|media/([0-9]|1[01]))\?index=[01](&poster=1)?$`)
var errLinkMedia = errors.New("站外媒体不可用或超过 20 MB")

func publicMediaIP(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() {
		return false
	}
	for _, prefix := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16"} {
		if netip.MustParsePrefix(prefix).Contains(a) {
			return false
		}
	}
	return a.Is4() || netip.MustParsePrefix("2000::/3").Contains(a)
}

type publicRead int

const (
	externalImage publicRead = iota
	siteHead
	fileRange
)

// Pin every hop to the validated public address, including proxy CONNECT.
// Use a separate transport without the login session, cookies or referrer.
func externalMedia(parent context.Context, raw string) ([]byte, error) {
	return publicBytes(parent, raw, 20<<20, 18*time.Second, externalImage)
}
func publicBytes(parent context.Context, raw string, limit int, timeout time.Duration, mode publicRead) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	u, e := url.Parse(raw)
	for hop := 0; hop < 4; hop++ {
		if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !publicName.MatchString(strings.ToLower(u.Hostname())) {
			break
		}
		host := u.Hostname()
		if skipPreview(host) || (strings.EqualFold(strings.TrimSuffix(host, "."), "drop.lafi.sh") && strings.HasPrefix(u.Path, "/f/")) {
			return nil, errLinkMedia
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil || len(ips) == 0 {
			break
		}
		addr := ips[0]
		for _, ip := range ips {
			if !publicMediaIP(ip) {
				return nil, errLinkMedia
			}
			if ip.Is4() {
				addr = ip
			}
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
		if err != nil {
			break
		}
		tr := &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 65536, TLSClientConfig: &tls.Config{ServerName: host}}
		proxy := http.ProxyFromEnvironment
		if r := route(ctx); r.transport != nil {
			proxy = r.transport.Proxy
		}
		if proxy != nil {
			p, err := proxy(req)
			if err != nil {
				return nil, errLinkMedia
			}
			tr.Proxy = http.ProxyURL(p)
		}
		req.Host = u.Host
		if mode == fileRange {
			req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", limit-1))
		}
		req.URL.Host = net.JoinHostPort(addr.String(), "443")
		resp, err := tr.RoundTrip(req)
		if err != nil {
			break
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			resp.Body.Close()
			if mode != externalImage {
				break
			}
			u, e = u.Parse(resp.Header.Get("Location"))
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 && !(mode == fileRange && resp.StatusCode == 206) {
			break
		}
		if mode == siteHead {
			return io.ReadAll(io.LimitReader(resp.Body, int64(limit)))
		}
		if resp.ContentLength > int64(limit) {
			break
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
		if err == nil && len(b) > 0 && len(b) <= limit {
			return b, nil
		}
		break
	}
	return nil, errLinkMedia
}
func (s *session) mediaBytes(source string) ([]byte, error) {
	// Reauthorize playback or copying after the original was evicted.
	if match := dropMediaKey.FindStringSubmatch(source); match != nil {
		meta, err := s.openDrop(s.ctx, linkCard{endpoint: match[1], dropID: match[2]})
		if err != nil {
			return nil, err
		}
		return dropDownload(s.ctx, meta)
	}
	if strings.HasPrefix(source, "https://") {
		return externalMedia(s.ctx, source)
	}
	if !safeImage(source) && !previewMediaPath.MatchString(source) {
		return nil, errLinkMedia
	}
	var data []byte
	e := s.call("raw", source, nil, &data)
	return data, e
}

func (s *session) openExternal(address string) error {
	u, e := url.Parse(address)
	if e != nil || u.User != nil || u.Scheme != "https" && u.Scheme != "http" || !publicName.MatchString(strings.ToLower(u.Hostname())) {
		return errLinkMedia
	}
	alloc, stop := browserAllocator(s.ctx, cd.NoFirstRun, cd.NoDefaultBrowserCheck, cd.VisibleWindow, cd.Flag("disable-sync", true))
	tab, cancel := cd.NewContext(alloc)
	if cd.Do(tab, cd.Navigate(address)) != nil {
		cancel()
		stop()
		return errors.New("无法在独立浏览器中打开链接")
	}
	go func() { <-tab.Done(); cancel(); stop() }()
	return nil
}
