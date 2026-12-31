package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
)

var dropPath = regexp.MustCompile(`^/f/([a-zA-Z0-9_-]{4,64})/?$`)
var dropMediaKey = regexp.MustCompile(`^drop:(/api/chat/messages/[1-9][0-9]*/preview/drop\?index=[01]&file=([a-zA-Z0-9_-]{4,64}))$`)

const dropLimit = 20 << 20

type dropMeta struct {
	Name, MIME, URL, Code string
	Size, Chunk           int64
	DEK                   []byte
}
type dropJob struct {
	id, index int
	body      string
	card      linkCard
	cancel    context.CancelFunc
}
type dropResult struct {
	job  *dropJob
	card linkCard
	pic  *picture
}

var errDrop = errors.New("寄存柜暂不可用")

// The site checks visibility against the current message. Only the fixed
// embed service receives the single-file grant, never a redirected host.
func (s *session) openDrop(ctx context.Context, c linkCard) (dropMeta, error) {
	var check struct{ File string }
	if err := s.call("GET", c.endpoint+"&check=1", nil, &check); err != nil || check.File != c.dropID {
		return dropMeta{}, errors.New("消息已变化或暂时无权查看")
	}
	for attempt := 0; attempt < 2 && ctx.Err() == nil; attempt++ {
		var grant struct{ File, Token string }
		if s.call("GET", c.endpoint, nil, &grant) != nil || grant.File != c.dropID || grant.Token == "" {
			return dropMeta{}, errDrop
		}
		payload, _ := json.Marshal(dict{"token": grant.Token})
		req, err := http.NewRequestWithContext(ctx, "POST", "https://drop.lafi.sh/api/embed/"+c.dropID+"/open", bytes.NewReader(payload))
		if err != nil {
			return dropMeta{}, errDrop
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://drop.lafi.sh")
		client := &http.Client{Transport: route(ctx).clientTransport(), Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, err := client.Do(req)
		if err != nil {
			return dropMeta{}, errDrop
		}
		var meta dropMeta
		err = json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&meta)
		resp.Body.Close()
		if err != nil {
			return dropMeta{}, errDrop
		}
		if resp.StatusCode == 200 {
			return meta, nil
		}
		switch meta.Code {
		case "expired":
			continue
		case "gone":
			return dropMeta{}, errors.New("文件已过期或删除")
		case "forbidden":
			return dropMeta{}, errors.New("无权查看文件")
		}
		break
	}
	return dropMeta{}, errDrop
}

// Read only authenticated JCG1 chunks with the key supplied by the authorized
// embed response. Signed URLs, grants and keys never enter the message cache.
func (d dropMeta) decode(b []byte) ([]byte, error) {
	if d.Size < 1 || d.Size > dropLimit || d.Chunk < 1 || d.Chunk > 1<<30 || len(d.DEK) != 32 {
		return nil, errDrop
	}
	count := (d.Size + d.Chunk - 1) / d.Chunk
	if count > 8192 || int64(len(b)) != d.Size+16*count {
		return nil, errDrop
	}
	block, err := aes.NewCipher(d.DEK)
	if err != nil {
		return nil, errDrop
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, errDrop
	}
	out := make([]byte, 0, d.Size)
	for i := int64(0); i < count; i++ {
		var nonce [12]byte
		var aad [13]byte
		binary.BigEndian.PutUint64(nonce[4:], uint64(i))
		copy(aad[:], "JCG1")
		copy(aad[4:], nonce[4:])
		if i == count-1 {
			aad[12] = 1
		}
		size := min(int64(len(b)), d.Chunk+16)
		out, err = gcm.Open(out, nonce[:], b[:size], aad[:])
		if err != nil {
			return nil, errDrop
		}
		b = b[size:]
	}
	return out, nil
}
func dropDownload(ctx context.Context, d dropMeta) ([]byte, error) {
	u, e := url.Parse(d.URL)
	if e != nil {
		return nil, errDrop
	}
	if u.Host == "" && strings.HasPrefix(d.URL, "/") {
		d.URL = "https://drop.lafi.sh" + d.URL
	}
	if d.Size < 1 || d.Size > dropLimit || d.Chunk < 1 || d.Chunk > 1<<30 || len(d.DEK) != 32 {
		return nil, errDrop
	}
	n := (d.Size + d.Chunk - 1) / d.Chunk
	if n > 8192 {
		return nil, errDrop
	}
	b, e := publicBytes(ctx, d.URL, int(d.Size+16*n), 45*time.Second, fileRange)
	if e != nil {
		return nil, errDrop
	}
	return d.decode(b)
}

// Extract only paragraph text. Do not open embedded objects or external links.
func wordText(data []byte) ([]byte, error) {
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return nil, errDrop
	}
	f, e := z.Open("word/document.xml")
	if e != nil {
		return nil, errDrop
	}
	defer f.Close()
	decoder := xml.NewDecoder(io.LimitReader(f, 4<<20))
	var out bytes.Buffer
	inText := false
	for out.Len() <= 64<<10 {
		token, e := decoder.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, errDrop
		}
		switch v := token.(type) {
		case xml.StartElement:
			inText = v.Name.Local == "t"
		case xml.CharData:
			if inText {
				out.Write(v)
			}
		case xml.EndElement:
			inText = false
			if v.Name.Local == "p" {
				out.WriteByte('\n')
			}
		}
	}
	if out.Len() == 0 {
		return nil, errDrop
	}
	return out.Bytes(), nil
}
func (j *dropJob) load(ctx context.Context, s *session, download func(context.Context, dropMeta) ([]byte, error)) dropResult {
	c := j.card
	c.opened = true
	c.failed = false
	c.pictures = nil
	c.document = ""
	fail := func(reason string) dropResult {
		c.failed = true
		c.detail = reason
		return dropResult{j, c, nil}
	}
	d, e := s.openDrop(ctx, c)
	if e != nil {
		return fail(e.Error())
	}
	if name := oneLine(d.Name); name != "" {
		c.title = name
	}
	if d.Size < 1 || d.Size > dropLimit {
		c.detail = "空文件"
		if d.Size > dropLimit {
			c.detail = fmt.Sprintf("%.1f MB · 在寄存柜打开", float64(d.Size)/(1<<20))
		}
		return dropResult{j, c, nil}
	}
	c.detail = fmt.Sprintf("%.1f MB", float64(d.Size)/(1<<20))
	if d.Size < 1<<20 {
		c.detail = fmt.Sprintf("%d KB", (d.Size+1023)/1024)
	}
	ext := strings.ToLower(path.Ext(d.Name))
	text := strings.HasPrefix(d.MIME, "text/")
	switch ext {
	case ".docx", ".md", ".txt", ".json", ".csv", ".log", ".xml", ".yaml", ".yml", ".srt", ".tsv", ".html", ".js", ".py", ".go", ".css":
		text = true
	case ".jpg", ".jpeg", ".webp", ".gif", ".png", ".mp4", ".mov", ".m4v", ".webm":
		text = false
	default:
		if !text && !strings.HasPrefix(d.MIME, "image/") && !strings.HasPrefix(d.MIME, "video/") {
			c.detail += " · 在寄存柜打开"
			return dropResult{j, c, nil}
		}
	}
	data, e := download(ctx, d)
	if e != nil || ctx.Err() != nil {
		return fail("读取失败 · 点击重试")
	}
	if text {
		if ext == ".docx" {
			data, e = wordText(data)
			if e != nil {
				return fail("无法提取文档正文")
			}
		}
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return fail("无法显示此文本编码")
		}
		if len(data) > 64<<10 {
			data = data[:64<<10]
			for !utf8.Valid(data) {
				data = data[:len(data)-1]
			}
			c.detail += " · 节选"
		}
		c.document = simple(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")))
		return dropResult{j, c, nil}
	}
	key := "drop:" + c.endpoint
	pic := picture{url: key, dropData: data}
	item := media{U: key, linked: true}
	if clipType(data) != "" {
		item.V, item.K = key, "v"
		a, err := prepareMedia(ctx, data)
		if err != nil {
			return fail("视频解码失败 · 点击重试")
		}
		data = a.poster
	}
	pic = decodePicture(pic, data)
	if pic.err != nil {
		return fail("图片解码失败 · 点击重试")
	}
	if pic.isGIF {
		item.K = "g"
	}
	c.pictures = []media{item}
	return dropResult{j, c, &pic}
}

func (m *model) dropCard(id, index int) *linkCard {
	msg, ok := m.room().replySource(id)
	if ok && !msg.Deleted && !msg.Expired && index >= 0 && index < len(msg.links) && msg.links[index].dropID != "" {
		return &msg.links[index]
	}
	return nil
}
func (m *model) closeDrop() {
	for _, job := range m.dropJobs {
		job.cancel()
	}
	clear(m.dropJobs)
	for k := range m.cache {
		if strings.HasPrefix(k, "drop:") {
			delete(m.cache, k)
		}
	}
	for _, r := range m.rooms {
		for i := range r.messages {
			msg := &r.messages[i]
			for j := range msg.links {
				c := &msg.links[j]
				if c.dropID != "" {
					c.pictures = nil
					c.document = ""
					c.opened = false
					c.failed = false
					c.title = "寄存柜文件 · " + c.dropID
					c.detail = ""
				}
			}
		}
	}
}

// Start downloads only after clipping the feed. Paging history and the
// speculative image queue must not spend file grants for off-screen links.
func (m *model) syncDrops() {
	if m.sendUI == nil || m.s == nil || m.hidden || m.masked || m.zoom || m.page != nil || m.book.NoLinks || m.dm != nil || m.bot || m.abyssGroup() != nil {
		return
	}
	for _, t := range m.targets {
		if len(m.dropJobs) >= 2 {
			return
		}
		if t.action != "dropPreview" && t.action != "photo" && t.action != "inlineFrame" {
			continue
		}
		msg, ok := m.room().replySource(t.id)
		if !ok || len(msg.links) == 0 {
			continue
		}
		index := t.index
		if t.action != "dropPreview" {
			pics := msg.pics()
			if index < 0 || index >= len(pics) || !strings.HasPrefix(pics[index].U, "drop:") {
				continue
			}
			key := pics[index].U
			index = -1
			for i, link := range msg.links {
				if "drop:"+link.endpoint == key {
					index = i
					break
				}
			}
		}
		c := m.dropCard(t.id, index)
		if c == nil || m.dropJobs[c.endpoint] != nil || c.opened && (len(c.pictures) == 0 || m.cache[c.pictures[0].U] != nil) {
			continue
		}
		if m.dropJobs == nil {
			m.dropJobs = map[string]*dropJob{}
		}
		s, send := m.s, m.sendUI
		ctx, cancel := context.WithTimeout(s.ctx, 65*time.Second)
		job := &dropJob{t.id, index, msg.Body, *c, cancel}
		m.dropJobs[c.endpoint] = job
		go func() { defer cancel(); send(job.load(ctx, s, dropDownload)) }()
	}
}
func (m *model) applyDrop(v dropResult) tea.Cmd {
	j := v.job
	if m.dropJobs[j.card.endpoint] != j {
		return nil
	}
	delete(m.dropJobs, j.card.endpoint)
	c := m.dropCard(j.id, j.index)
	msg, ok := m.room().replySource(j.id)
	if !ok || msg.Body != j.body || c == nil || c.endpoint != j.card.endpoint || m.masked || m.book.NoLinks {
		return nil
	}
	if v.pic != nil {
		total := len(v.pic.dropData)
		for _, p := range m.cache {
			if p != nil {
				total += len(p.dropData)
			}
		}
		for k, p := range m.cache {
			if total <= 64<<20 {
				break
			}
			if p != nil && len(p.dropData) > 0 && (m.player == nil || m.player.url != k) {
				total -= len(p.dropData)
				p.dropData = nil
			}
		}
		m.cache[v.pic.url] = v.pic
	}
	*c = v.card
	return nil
}
func (m *model) toggleDrop(id, index int) tea.Cmd {
	c := m.dropCard(id, index)
	if c == nil {
		return nil
	}
	if c.failed {
		c.opened = false
		c.failed = false
		c.detail = ""
		return nil
	}
	if c.document != "" && !m.masked {
		m.showText(c.title, c.document)
		return nil
	}
	return m.linkInfo(id, index)
}
