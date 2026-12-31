package main

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// Ship the notes with the binary so manual replacements and offline starts
// show the changes for the running version, even if another release exists.
var releaseNotes = []string{
	"启动发现新版，默认后台下载",
	"校验通过后弹窗，确认才安装",
	"按 Esc 或选稍后，本次不再弹",
	"点右上角版本号继续更新",
}
var releaseHistory = [][]string{
	{"v0.20.15",
		"多张待发图片并排显示，窄屏换行",
		"右键缩略图直接移除单个附件",
		"左键打开该附件的预览和编辑",
		"移除时保留配文、引用和顺序",
	},
	{"v0.20.14",
		"升级后默认公开群消息发送来源",
		"普通群新消息附带 (Love from CLI)",
		"输入 /theme 可关闭公开来源",
		"彩虹昵称开关保持原设置",
	},
	{"v0.20.13",
		"寄存柜图片随消息自动显示",
		"视频显示封面，点击原位播放",
		"文档限高预览，点正文翻页阅读",
		"新增年度报告等站内页面预览",
	},
	{"v0.20.12",
		"预加载所有表情包和收藏缩略图",
		"优先缓存正在浏览的表情分类",
		"临时模式也预加载，退出后释放",
		"翻页缓存不再限于 256 张",
	},
	{"v0.20.11",
		"消息和大图中的 GIF 自动播放",
		"点击画面暂停，大图按 T 暂停",
		"滚出屏幕或遮罩后停止刷新",
		"修复网页登录后 GIF 变静态图",
	},
	{"v0.20.10",
		"群聊来源标记按发送端区分颜色",
		"CLI 暗红，WEB 暗蓝，APP 暗紫",
		"窄屏缩写也沿用对应颜色",
	},
	{"v0.20.9",
		"群聊时间旁显示对方公开的来源",
		"窄屏简写为 (CLI) 等",
		"/theme 公开来源，默认关闭",
		"需站点支持，旧消息不补标",
	},
	{"v0.20.8",
		"个人彩虹昵称替代全员动效",
		"/theme 开启后随新群消息分享",
		"互相可见需站点及新版 CLI 支持",
		"来源标记可独立开启，默认关",
	},
	{"v0.20.7",
		"昵称彩虹动效默认关闭",
		"输入 /theme 可单独开启昵称动效",
		"账号和时间沿用原配色",
	},
	{"v0.20.6",
		"表情回应显示小图和回应者昵称",
		"表情页优先读取本机缓存",
		"后台并发补图，显示进度和失败数",
		"输入彩虹动效可在 /theme 关闭",
	},
	{"v0.20.5",
		"私信分行显示联系人、时间和摘要",
		"标明已读、未读条数和静音状态",
		"点击任一行即可进入会话",
	},
	{"v0.20.4",
		"linux.do 及其图床不再请求预览",
		"保留原网址，右键可复制或打开",
	},
	{"v0.20.3",
		"右键群消息选私信，直接打开对话",
		"新私信按昵称或账号实时搜索",
		"网页预览只显示标题和域名",
		"菜单跳过说明文字，确认提示去重",
	},
	{"v0.20.2",
		"右上角可退出，重开补清临时文件",
		"显示账密保存状态，预填账号脱敏",
		"感谢 @mtgpublic 提交 PR #1",
		"修复 Sixel 图片滚动和遮罩残影",
	},
	{"v0.20.1",
		"消息下直接显示表情和回应者昵称",
		"短句回应优先显示昵称",
		"修复输入框聚焦时出现的颜色代码",
	},
	{"v0.20.0",
		"在线更新保留登录、位置和草稿",
		"接管失败自动返回新版登录页",
		"跨版本升级可翻阅各版更新内容",
		"登录页按 Tab 可选记住账号密码",
	},
	{"v0.19.1",
		"多行粘贴和编辑保留换行与空行",
		"Ctrl+J 换行，Enter 发送",
		"地狱修罗可从群聊列表每日加入",
		"看到回复、提及和回应自动减数",
	},
	{"v0.19.0",
		"群聊链接显示域名、标题和摘要",
		"重登群聊可接着上次的位置读",
		"图片直接看，视频点封面原位播",
		"输入 /links 开关链接预览",
	},
	{"v0.18.4",
		"修复视频底部换帧时的黑条闪烁",
		"连续播放时直接更新 Sixel 画面",
	},
	{"v0.18.3",
		"输入 /video 调整聊天视频大小",
		"默认 100%，跟随图片缩略图",
		"可自定义 25% 到 200%",
	},
	{"v0.18.2",
		"视频封面与原位播放按图片尺寸缩放",
		"点「大图」仍可放大查看",
	},
	{"v0.18.1",
		"群聊放逐投票可直接点同意或不同意",
		"显示票数、截止时间和自己的选择",
		"管理员右键群消息可发起放逐投票",
		"持狱印右键或用 /exile 选人",
	},
	{"v0.18.0",
		"点右上角私信或输入 /dm",
		"搜索联系人，右键群消息发私信",
		"支持回复、图片、编辑和撤回",
		"点未读预览直达，静音不提醒",
	},
	{"v0.17.8",
		"本机配置与缓存逐次派生加密密钥",
		"兼容旧数据，写回时升级格式",
		"加强文件类型和大小检查",
		"外部看图临时文件定时清理",
	},
	{"v0.17.7",
		"输入 /mcp 开启本机只读共享",
		"助手可按需读取当前群已加载文字",
		"无需导出，助手可能留存内容",
		"切群、隐藏或退出时关闭共享",
	},
	{"v0.17.6",
		"经典亮色只提亮昵称",
		"两种配色的 @账号都保持灰色",
		"输入 /theme 切换配色和消息位置",
	},
	{"v0.17.5",
		"输入 /theme 设置配色与消息位置",
		"自己的消息可以靠左或靠右",
		"经典亮色回归，昵称和账号加粗",
		"默认保留柔和配色和自己靠右",
	},
	{"v0.17.4",
		"启动页按 7，群聊输入 /proxy",
		"支持 HTTP、SOCKS5 和直连",
		"代理设置加密保存，可测试连接",
		"群聊中修改后，重启切换聊天连接",
	},
	{"v0.17.3", "启动时检查终端的高清图片支持", "未检测到 Sixel 时提示更换终端", "预览时仍可按 o 打开原图"},
	{"v0.17.2  回应跳转与预加载",
		"输入时按 Alt+V 粘图，保留配文",
		"点提醒看回应，点回复数看跟帖",
		"按翻阅方向预载最多 16 条消息的图",
		"/title 换标题图标，修复右键失灵"},
	{"v0.17.1  消息布局与操作",
		"自己靠右，群友靠左，都显示昵称",
		"当天显示时间，跨天补上日期",
		"右键自己的消息可编辑或撤回",
		"更新后首次启动可查看公告"},
	{"v0.17.0  收藏与多图",
		"右键收藏消息，/f 看全文或填草稿",
		"多图并排，点缩略图查看大图",
		"修复粘贴后只留下图片路径的问题",
		"登录后自动缓存表情包和收藏表情"},
	{"v0.16.2  原位播放",
		"点视频封面直接播放，再点暂停",
		"支持开声和前后跳转 5 秒",
		"GIF 也能在消息里播放",
		"图片缩略图宽高减半，点击看大图"},
	{"v0.16.1  引用预览",
		"回复时显示原作者和消息摘要",
		"点引用内容可定位到原消息",
		"取消回复保留草稿和附件",
		"提示附件过期或原消息已撤回"},
	{"v0.16.0  命令与表情",
		"输入 / 找功能，/g 切群，/h 帮助",
		"三行输入框，表情面板可切分类",
		"更新支持备用下载通道和系统代理",
		"安装完成后会提示重启"},
	{"v0.15.0  阅读与选取",
		"配色可跟随终端的明暗背景",
		"双击选词，三击选行，点昵称 @",
		"爬楼时发消息或回复保留原位置",
		"点回到底部继续跟随新消息"},
	{"v0.14.0  复制与缓存",
		"跨消息拖选，按 Ctrl+C 或右键复制",
		"菜单和表情从输入框上方弹出",
		"收藏表情优先读缓存，可自建缓存站",
		"本地阅读记录和表情缓存加密保存"},
	{"v0.13.0  自动更新",
		"启动检查更新，按 4 可开自动安装",
		"下载后校验文件，重启生效",
		"表情支持整包缓存",
		"启动页 5 清数据，6 本次不保存"},
}

func upgradeNotes(from, to string) [][]string {
	pages := [][]string{append([]string{"v" + to}, releaseNotes...)}
	if !newer("v"+to, from) {
		return pages
	}
	for _, page := range releaseHistory {
		tag := strings.Fields(page[0])[0]
		if newer(tag, from) && newer("v"+to, tag[1:]) {
			pages = append(pages, page)
		}
	}
	return pages
}
func (m *model) notes() [][]string { return upgradeNotes(m.upgradedFrom, version) }
func lastAnnounced() string {
	b, _ := readRecord(noticePath(), 128)
	return strings.TrimSpace(string(b))
}
func (m *model) announcementText() string {
	var blocks []string
	for _, section := range m.notes() {
		blocks = append(blocks, strings.Join(section, "\n"))
	}
	return strings.Join(blocks, "\n\n")
}

const seenRelease = "seen-release"

func noticePath() string {
	dir, e := os.UserConfigDir()
	if e != nil {
		return ""
	}
	return filepath.Join(dir, "jinhuan-cli", seenRelease)
}

func needsAnnouncement(mode string) bool {
	if mode == "demo" {
		return false
	}
	path := noticePath()
	if path == "" {
		return false
	}
	b, e := readRecord(path, 128)
	return os.IsNotExist(e) || e == nil && newer("v"+version, strings.TrimSpace(string(b)))
}

func markAnnounced() error {
	path := noticePath()
	if path == "" {
		return os.ErrInvalid
	}
	dir := filepath.Dir(path)
	if e := privateDir(dir); e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".reading-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.WriteString(version)
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}

func (m *model) closeAnnouncement() tea.Cmd {
	m.announcement = false
	m.down = target{}
	if e := markAnnounced(); e != nil {
		m.status = "无法保存公告已读状态"
	}
	if m.resumed {
		return m.resumeChat()
	}
	if m.mode == "login" {
		return m.connect()
	}
	return nil
}

func (m *model) turnAnnouncement(delta int) {
	m.noticeIndex = max(0, min(len(m.notes())-1, m.noticeIndex+delta))
}

func (m *model) announcementView() string {
	w := min(50, m.w-2)
	x := (m.w - w) / 2
	pad := strings.Repeat(" ", x)
	edge := line("│")
	sections := m.notes()
	count := len(sections)
	page := sections[m.noticeIndex]
	lines := make([]string, max(0, (m.h-10)/2))
	row := func(s string) { lines = append(lines, pad+edge+fit(" "+s, w-2)+edge) }
	lines = append(lines, pad+line("╭"+strings.Repeat("─", w-2)+"╮"))
	title := "尽欢 CLI  ·  更新公告"
	if count > 1 {
		title = fmt.Sprintf("升级公告 · %d/%d", m.noticeIndex+1, count)
	}
	row(mint(title))
	row(sky(page[0]))
	for _, note := range page[1:] {
		row(light(note))
	}
	for len(lines) < max(0, (m.h-10)/2)+7 {
		row("")
	}
	y := len(lines)
	button := func(offset, width int, action string) {
		m.targets = append(m.targets, region{image.Rect(x+2+offset, y, x+2+offset+width, y+1), target{action: action}})
	}
	button(0, 10, "acknowledge")
	controls := muted(" Enter / Esc 关闭")
	if count > 1 {
		prev, next := muted("[上页]"), muted("[下页]")
		if m.noticeIndex > 0 {
			button(11, 6, "prevNotice")
			prev = sky("[上页]")
		}
		if m.noticeIndex+1 < count {
			button(18, 6, "nextNotice")
			next = sky("[下页]")
		}
		controls = " " + prev + " " + next + muted(" ↑↓")
	}
	row(sky("[我知道了]") + controls)
	lines = append(lines, pad+line("╰"+strings.Repeat("─", w-2)+"╯"))
	return screen(lines, m.w, m.h)
}

func (m *model) announcementMouse(v tea.MouseMsg) tea.Cmd {
	if v.Button == tea.MouseButtonWheelUp || v.Button == tea.MouseButtonWheelDown {
		if v.Button == tea.MouseButtonWheelUp {
			m.turnAnnouncement(-1)
		} else {
			m.turnAnnouncement(1)
		}
		return nil
	}
	if v.Button != tea.MouseButtonLeft {
		return nil
	}
	hit := m.hit(v.X, v.Y)
	if v.Action == tea.MouseActionPress {
		m.down = hit
	}
	if v.Action == tea.MouseActionRelease {
		down := m.down
		m.down = target{}
		if hit == down {
			switch down.action {
			case "acknowledge":
				return m.closeAnnouncement()
			case "prevNotice":
				m.turnAnnouncement(-1)
			case "nextNotice":
				m.turnAnnouncement(1)
			}
		}
	}
	return nil
}
