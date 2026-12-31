package main

import (
	"bytes"
	"context"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Same-site pages are excluded from the web summary API's indices.
// Only read public page paths, never actions, API endpoints or query strings.
var sitePagePath = regexp.MustCompile(`^/(?:[a-zA-Z0-9_-]+(?:/[a-zA-Z0-9_-]+)*\.html?|(?:chat|community|collection|meme|post|user|games?)(?:/[a-zA-Z0-9_-]+)*/?)?$`)
var yearbookPath = regexp.MustCompile(`^/yearbook-([0-9]{4})\.html$`)

func sitePageTitle(path string) string {
	if v := yearbookPath.FindStringSubmatch(path); v != nil {
		return v[1] + " 年度报告"
	}
	if path == "/" {
		return "站点首页"
	}
	return strings.TrimPrefix(path, "/")
}

func (c *linkCard) resolveSite(ctx context.Context) {
	data, err := publicBytes(ctx, c.sitePage, 512<<10, 5*time.Second, siteHead)
	if err != nil {
		return
	}
	c.readSiteHead(data)
}
func (c *linkCard) readSiteHead(data []byte) {
	z := html.NewTokenizer(bytes.NewReader(data))
	var title, og, desc, cover string
scan:
	for {
		switch z.Next() {
		case html.ErrorToken:
			break scan
		case html.EndTagToken:
			if n, _ := z.TagName(); string(n) == "head" {
				break scan
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "body":
				break scan
			case "title":
				if z.Next() == html.TextToken {
					title = oneLine(string(z.Text()))
				}
			case "meta":
				var name, value string
				for _, a := range t.Attr {
					switch a.Key {
					case "name", "property":
						name = strings.ToLower(a.Val)
					case "content":
						value = oneLine(a.Val)
					}
				}
				switch name {
				case "og:title":
					og = value
				case "og:description", "description":
					desc = value
				case "og:image":
					cover = value
				}
			}
		}
	}
	if og != "" {
		title = og
	}
	if title != "" && title != "尽欢" && !strings.Contains(title, "登录") {
		c.title = title
	}
	if desc != "" && desc != c.title {
		c.detail = desc
	}
	base, _ := url.Parse(c.sitePage)
	if u, e := base.Parse(cover); e == nil && u.User == nil && u.Scheme == "https" && u.Host == base.Host && u.RawQuery == "" && u.Path == u.EscapedPath() && !strings.Contains(u.Path, "..") && !strings.HasPrefix(u.Path, "/api/") {
		switch strings.ToLower(path.Ext(u.Path)) {
		case ".jpg", ".jpeg", ".png", ".gif", ".webp":
			c.pictures = []media{{U: u.String(), linked: true}}
		}
	}
}
