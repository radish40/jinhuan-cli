package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/disintegration/imaging"
	"github.com/zalando/go-keyring"
)

const cacheLimit = 128 << 20
const diskCacheLimit = 512 << 20
const stickerFolder = "stickers-v1"

type stickerDisk struct {
	aead       *storageKey
	mu         sync.Mutex
	dir, scope string
	stopped    bool
	written    int64
}

func (d *stickerDisk) path(key, ext string) string {
	return filepath.Join(d.dir, fmt.Sprintf("%x.%s.enc", sha256.Sum256([]byte(d.scope+"\x00"+key)), ext))
}
func (d *stickerDisk) read(key, ext string, age time.Duration) []byte {
	if d == nil || d.aead == nil {
		return nil
	}
	path := d.path(key, ext)
	if realDir(filepath.Dir(d.dir)) != nil {
		return nil
	}
	info, e := os.Lstat(path)
	if e != nil || time.Since(info.ModTime()) > age {
		return nil
	}
	b, e := readRecord(path, (20<<20)+64)
	if e != nil {
		return nil
	}
	plain, _ := openFileData(d.aead, path, b)
	return plain
}
func (d *stickerDisk) write(key, ext string, b []byte) {
	if d == nil || d.aead == nil || len(b) == 0 || len(b) > 20<<20 {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped || privateDir(filepath.Dir(d.dir)) != nil || privateDir(d.dir) != nil {
		return
	}
	f, e := os.CreateTemp(d.dir, ".sticker-*")
	if e != nil {
		return
	}
	defer os.Remove(f.Name())
	b, e = sealFile(d.aead, d.path(key, ext), b)
	if e != nil {
		f.Close()
		return
	}
	_, e = f.Write(b)
	if f.Close() != nil || e != nil || os.Rename(f.Name(), d.path(key, ext)) != nil {
		return
	}
	// Scan only periodically. Leave space for another batch of thumbnails.
	if d.written == 0 || d.written+int64(len(b)) >= 4<<20 {
		d.trim()
		d.written = 0
	}
	d.written += int64(len(b))
}

var cacheName = regexp.MustCompile(`^[a-f0-9]{64}\.(png|json|media)(\.enc)?$`)
var settingsName = regexp.MustCompile(`^([a-f0-9]{32}\.json(\.enc)?|\.reading-[0-9]+)$`)

func (d *stickerDisk) trim() {
	entries, _ := os.ReadDir(d.dir)
	var files []os.FileInfo
	var size int64
	for _, entry := range entries {
		if !cacheName.MatchString(entry.Name()) {
			continue
		}
		if st, e := entry.Info(); e == nil && st.Mode().IsRegular() {
			files = append(files, st)
			size += st.Size()
		}
	}
	slices.SortFunc(files, func(a, b os.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, f := range files {
		if size <= diskCacheLimit-(4<<20) && time.Since(f.ModTime()) < 30*24*time.Hour {
			break
		}
		if os.Remove(filepath.Join(d.dir, f.Name())) == nil {
			size -= f.Size()
		}
	}
}
func (d *stickerDisk) image(key string) image.Image {
	b := d.read(key, "png", 30*24*time.Hour)
	if len(b) == 0 {
		return nil
	}
	cfg, e := png.DecodeConfig(bytes.NewReader(b))
	if e != nil || cfg.Width > 640 || cfg.Height > 640 {
		return nil
	}
	im, _ := png.Decode(bytes.NewReader(b))
	return im
}
func (d *stickerDisk) storeImage(key string, im image.Image) {
	if d == nil || im == nil {
		return
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if enc.Encode(&buf, im) == nil {
		d.write(key, "png", buf.Bytes())
	}
}
func (s *session) catalog(force bool) *emojiCatalog {
	if s == nil {
		return s.loadEmoji()
	}
	var c emojiCatalog
	if !force && json.Unmarshal(s.disk.read("catalog", "json", 12*time.Hour), &c) == nil && len(c.Groups) > 0 {
		return &c
	}
	result, _, _ := s.stickerLoads.Do("catalog", func() (any, error) { return s.loadEmoji(), nil })
	fresh := result.(*emojiCatalog)
	if fresh.Partial {
		if json.Unmarshal(s.disk.read("catalog", "json", 30*24*time.Hour), &c) == nil && len(c.Groups) > 0 {
			c.Partial = true
			return &c
		}
	} else if b, e := json.Marshal(fresh); e == nil {
		s.disk.write("catalog", "json", b)
	}
	return fresh
}
func (s *session) savedThumb(url string) image.Image {
	v, _, _ := s.stickerLoads.Do("saved:"+url, func() (any, error) { return s.loadSavedThumb(url), nil })
	im, _ := v.(image.Image)
	return im
}
func (s *session) loadSavedThumb(url string) image.Image {
	key := "saved:" + url
	if im := s.disk.image(key); im != nil {
		return im
	}
	f, e := s.stickerFile(url)
	if e != nil {
		return nil
	}
	im := imaging.Fit(f.thumb.img, 256, 192, imaging.Linear)
	s.disk.storeImage(key, im)
	return im
}

func (m *model) confirmClear() tea.Cmd {
	p := m.show("清除本机数据并退出？")
	p.add("取消", m.backPanel)
	p.add("确认清除所有账号的本机数据并退出", func() tea.Cmd { m.clearOnExit = true; return tea.Quit })
	m.detailRows(p, "删除已记住的账号密码、代理配置、本机阅读位置、偏好、置顶、使用记录、本地表情收藏和缓存。\n保留下载、导出文件和站点上的数据。")
	return nil
}

// Remove only files owned by this client. Leave unknown files and links alone.
func clearLocal(dir string) error {
	if err := clearFiles(dir); err != nil {
		return err
	}
	if e := keyring.Delete(keyService, keyAccount); e != nil && !errors.Is(e, keyring.ErrNotFound) {
		return errors.New("本机文件已清除，系统密钥服务不可用")
	}
	return nil
}
func clearFiles(dir string) error {
	root, e := os.Lstat(dir)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !root.IsDir() {
		return errors.New("配置目录不是普通目录")
	}
	for _, path := range []string{filepath.Join(dir, stickerFolder), dir} {
		st, e := os.Lstat(path)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		if !st.IsDir() {
			return errors.New("缓存目录不是普通目录")
		}
		entries, e := os.ReadDir(path)
		if e != nil {
			return e
		}
		for _, f := range entries {
			if path == dir && loginMarker.MatchString(f.Name()) && f.Type().IsRegular() {
				if err := forgetLogin(filepath.Join(path, f.Name())); err != nil {
					return err
				}
				continue
			}
			ok := settingsName.MatchString(f.Name()) || f.Name() == "automatic-updates" || f.Name() == seenRelease || f.Name() == proxyFile
			if path != dir {
				ok = cacheName.MatchString(f.Name()) || tempCacheName.MatchString(f.Name())
			}
			if ok && f.Type().IsRegular() {
				if e = os.Remove(filepath.Join(path, f.Name())); e != nil && !errors.Is(e, os.ErrNotExist) {
					return e
				}
			}
		}
		if left, e := os.ReadDir(path); e == nil && len(left) == 0 {
			_ = os.Remove(path)
		}
	}
	return nil
}

var tempCacheName = regexp.MustCompile(`^\.sticker-[0-9]+$`)

// Bound background transfers independently from visible page loads.
const stickerWorkers = 4

type packDownload struct {
	automatic          bool
	keys               []string
	done, failed, hits int
}
type packProgress struct {
	job                *packDownload
	done, failed, hits int
}

func (m *model) cachePack() tea.Cmd {
	if m.preload != nil {
		m.preload = nil
		m.cacheReport = "缓存已停止"
		m.page.info = "已停止缓存，已下载的表情会保留"
		return nil
	}
	if m.s == nil || m.s.disk == nil {
		return nil
	}
	job := &packDownload{}
	for _, k := range m.page.pack.keys {
		if platformKey.MatchString(k) {
			job.keys = append(job.keys, k)
		}
	}
	if len(job.keys) == 0 {
		return nil
	}
	m.preload = job
	return m.nextSticker()
}
func (m *model) nextSticker() tea.Cmd {
	job, s := m.preload, m.s
	if s.ctx.Err() != nil {
		m.preload = nil
		return nil
	}
	if job.done == len(job.keys) {
		m.preload = nil
		result := fmt.Sprintf("已缓存 %d 张，本地 %d 张，失败 %d 张", job.done-job.failed, job.hits, job.failed)
		m.cacheReport = fmt.Sprintf("缓存 %d/%d · 失败 %d", job.done-job.failed, job.done, job.failed)
		if m.page != nil && m.page.pack != nil {
			m.page.info = result
		} else if !job.automatic {
			m.status = result
		}
		return nil
	}
	// Batch disk hits to avoid redrawing the conversation for every item.
	keys := job.keys[job.done:min(job.done+64, len(job.keys))]
	exts := make([]string, len(keys))
	for i, k := range keys {
		exts[i] = m.stickerExt(k)
		if url, saved := strings.CutPrefix(k, "saved:"); saved && !slices.ContainsFunc(m.stickers, func(st sticker) bool { return st.URL == url && !st.Unavailable }) {
			exts[i] = "skip"
		}
	}
	return func() tea.Msg {
		progress := packProgress{job: job}
		var wg sync.WaitGroup
		var failed [stickerWorkers]bool
		pending := 0
		for i, k := range keys {
			if s.ctx.Err() != nil {
				break
			}
			progress.done++
			if exts[i] == "skip" {
				progress.failed++
				continue
			}
			path := s.disk.path(k, "png")
			if st, e := os.Lstat(path); e == nil && st.Mode().IsRegular() && st.Size() > 0 && time.Since(st.ModTime()) < 30*24*time.Hour {
				progress.hits++
				continue
			}
			slot := pending
			pending++
			wg.Go(func() {
				var img image.Image
				if url, saved := strings.CutPrefix(k, "saved:"); saved {
					img = s.savedThumb(url)
				} else {
					img = s.platformPicture(k, exts[i]).img
				}
				if _, err := os.Stat(path); err != nil || img == nil {
					failed[slot] = true
				}
			})
			if pending == stickerWorkers {
				break
			}
		}
		wg.Wait()
		for _, bad := range failed {
			if bad {
				progress.failed++
			}
		}
		return progress
	}
}

type stickerInventory struct {
	session    *session
	catalog    *emojiCatalog
	saved      []sticker
	generation int
	synced     bool
}

func (m *model) preloadStickers() tea.Cmd {
	s, generation := m.s, m.stickerGeneration
	if s == nil || s.disk == nil || m.memoryOnly {
		return nil
	}
	return func() tea.Msg {
		catalog := s.catalog(false)
		var list struct{ Items []sticker }
		err := s.call("GET", "/api/chat/stickers", nil, &list)
		return stickerInventory{s, catalog, list.Items, generation, err == nil}
	}
}

func (m *model) startPreload(v stickerInventory) tea.Cmd {
	if m.s != v.session || m.memoryOnly || m.s.disk == nil || m.preload != nil {
		return nil
	}
	if m.emojis == nil {
		m.emojis = v.catalog
	}
	if v.synced && v.generation == m.stickerGeneration {
		m.stickers = v.saved
		m.s.disk.saveList(v.saved)
	}
	job := &packDownload{automatic: true}
	seen := map[string]bool{}
	add := func(k string) {
		if !seen[k] {
			seen[k] = true
			job.keys = append(job.keys, k)
		}
	}
	addPack := func(items []string) {
		for _, k := range items {
			if platformKey.MatchString(k) {
				add(k)
			}
		}
	}
	addPack(m.book.Pinned)
	addPack(m.book.Recent)
	addPack(m.book.SavedEmoji)
	if v.synced {
		for _, st := range m.cachedStickers() {
			if !st.Unavailable && safeImage(st.URL) {
				add("saved:" + st.URL)
			}
		}
	}
	for _, group := range m.emojis.Groups {
		addPack(group.Items)
	}
	if len(job.keys) == 0 {
		return nil
	}
	m.preload = job
	return m.nextSticker()
}
