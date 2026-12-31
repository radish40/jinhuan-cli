"""Smoke-test the packaged Linux CLI with the disposable local site."""

import fcntl
import http.cookiejar
import json
import secrets
import urllib.request
import os
import platform
import pty
import re
import select
import struct
import subprocess
import tempfile
import termios
import time

site = os.environ["JH_TEST_PEER_SITE"]
if not re.fullmatch(r"http://127\.0\.0\.1:[0-9]+", site):
    raise SystemExit("Requires the local test site")
arch = {"x86_64": "amd64", "aarch64": "arm64"}[platform.machine()]
rows = {}
rainbow_colors = set()


def read_screen(seconds=0.6):
    data = bytearray()
    until = time.monotonic() + seconds
    while select.select([master], [], [], max(0, until - time.monotonic()))[0]:
        data += os.read(master, 65536)
        if time.monotonic() >= until:
            break
    if "终端第一行".encode() in re.sub(rb"\x1b\[[0-9;?]*[a-zA-Z]", b"", data):
        rainbow_colors.update(re.findall(rb"\x1b\[38;2;(\d+;\d+;\d+)m" + "终".encode(), data))
    for number, row in re.findall(
        rb"\x1b\[(\d+);1H\x1b\[2K(.*?)(?=\x1b\[\d+;1H\x1b\[2K|$)", data, re.S
    ):
        rows[int(number)] = re.sub(rb"\x1b\[[0-9;?]*[a-zA-Z]", b"", row).decode(
            "utf-8", "replace"
        ).strip()


def send(keys):
    os.write(master, keys.encode())
    read_screen()


def click(x, y):
    send(f"\x1b[<0;{x};{y}M\x1b[<0;{x};{y}m")


def find(label):
    for _ in range(12):
        for i, row in sorted(rows.items()):
            if label in row:
                return i
        read_screen(0.2)
    raise AssertionError("Missing " + label)


def confirm():
    cancel = find("> 取消")
    if rows.get(cancel + 1) != "确认":
        raise AssertionError("Expected a confirmation action below cancel")
    click(4, cancel + 1)


def choose(label, x=4):
    # Scroll the menu itself when the option is outside the visible rows.
    for _ in range(36):
        top = next((n for n, row in rows.items() if "[关闭] [返回]" in row), None)
        if top is None or any(label in row for n, row in rows.items() if n > top):
            break
        os.write(master, f"\x1b[<65;4;{top+2}M".encode())
        read_screen(0.1)
    if label == "测试群":
        top = find("选择群聊")
    if top is not None:
        y = next(i for i, row in rows.items() if i > top and label in row)
    else:
        y = find(label)
    print("click", label, x, y, flush=True)
    click(x, y)


def local_user(login):
    client = urllib.request.build_opener(
        urllib.request.ProxyHandler({}),
        urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()),
    )

    def post(path, payload):
        req = urllib.request.Request(site + path, json.dumps(payload).encode(),
                                     {"Content-Type": "application/json", "Origin": site})
        with client.open(req, timeout=10) as response:
            return json.load(response)

    post("/api/auth/password-login", {"login": login, "password": "demo-local-pass"})
    return post


peer = local_user("testpeer")
peer("/api/dm/users/702/messages", {"body": "右上角私信预览", "nonce": secrets.token_hex(16)})
target = local_user("voter705")
msg = target("/api/chat/groups/8/messages", {"body": "终端投票目标", "command_id": secrets.token_hex(16)})
target("/api/chat/groups/8/messages", {"body": "https://x.com/demo/status/123456789", "command_id": secrets.token_hex(16)})
peer("/api/chat/groups/8/exile", {"message_id": msg["message"]["id"]})
with tempfile.TemporaryDirectory() as config:
    master, slave = pty.openpty()
    fcntl.ioctl(slave, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 114, 0, 0))
    proc = subprocess.Popen(
        ["./dist/jinhuan-linux-" + arch, "login"],
        stdin=slave, stdout=slave, stderr=slave,
        env=dict(os.environ, NO_COLOR="", TERM="xterm-256color", XDG_CONFIG_HOME=config,
                 JINHUAN_URL=site, JINHUAN_GRAPHICS="blocks"),
    )
    try:
        read_screen()
        if any("更新公告" in row for row in rows.values()):
            send("\r")
        send("testuser\r")
        send("demo-local-pass\r")
        find("写点什么")
        click(100, find("右上角私信预览"))
        find("返回群聊")
        find("右上角私信预览")
        click(4, 1)
        find("写点什么")
        send("/dm")
        send("\r")
        find("1 个会话")
        choose("右上角私信预览", 75)
        find("返回群聊")
        click(4, 1)
        find("写点什么")
        send("/dm")
        send("\r")
        choose("新私信")
        send("fixture-70x")
        find("未找到")
        send("\x7f")
        send("3")
        choose("@fixture-703")
        find("返回群聊")
        send("i终端私信测试")
        choose("[发送]", 110)
        find("终端私信测试")
        click(4, 1)
        find("写点什么")
        send("g")
        choose("测试群", 48)
        find("回到底部")
        send("x")
        click(9, find("山间的日落与小船"))
        find("链接 · x.com")
        choose("浏览器打开原链接")
        choose("取消")
        send("\x1b")
        choose("[不同意]", 16)
        find("已投不同意")
        send("\x1b[200~终端第一行\r\n\r\n多行末尾\x1b[201~")
        assert len(rainbow_colors) >= 2, rainbow_colors
        print("rainbow draft frames", len(rainbow_colors), flush=True)
        assert find("多行末尾") - find("终端第一行") == 2
        find("[发送]")
        send("\r")
        find("写点什么")
        assert find("多行末尾") - find("终端第一行") == 2
        click(3, 36)
        choose("BOT 空间")
        find("返回群聊")
        send("i终端机器人测试")
        choose("[发送]", 110)
        find("终端机器人测试")
        click(4, 1)
        find("写点什么")
        click(3, 36)
        choose("猜词专区")
        choose("出题 · 无奖励")
        choose("相关度")
        send("苹果")
        choose("[确认]")
        send("水果")
        choose("[确认]")
        choose("立即发起")
        choose("确认发送")
        find("追加线索")
        send("q")
        find("写点什么")
        click(3, 36)
        choose("群活动")
        choose("发起投票")
        send("下午活动|逛公园|看电影")
        choose("[确认]")
        choose("投票方式")
        find("实名投票")
        choose("确认发布")
        choose("逛公园")
        confirm()
        find("1 票")
        choose("结束活动")
        confirm()
        find("已提前结束")
        for _ in range(3):
            send("q")
        find("写点什么")
        click(3, 36)
        choose("抽卡 · 奖池")
        choose("常驻星匣")
        click(4, find("[关闭] [返回]") + 2)
        choose("抽 1 张")
        confirm()
        find("已支付 100")
        choose("我的记录")
        find("100 D币")
        send("\x03")
        if proc.wait(timeout=3) != 0:
            raise AssertionError("CLI did not exit normally")
        print("PTY BOT, guess, poll and draw checks OK")
    finally:
        if proc.poll() is None:
            proc.kill()
            proc.wait()
        os.close(master)
        os.close(slave)
