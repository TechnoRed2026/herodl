# HeroDL

[English](../README.md) · [فارسی](README.fa.md) · [Русский](README.ru.md) · 简体中文

HeroDL 是一款适用于 Linux、macOS 和 Windows 的终端下载管理器。运行 `herodl` 即可在终端中管理下载队列，也可以在脚本中直接调用各项命令。

## 安装与更新

**Linux 和 macOS**

```bash
curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herodl/main/scripts/get.sh | bash
```

**Windows（PowerShell）**

```powershell
irm https://raw.githubusercontent.com/TechnoRed2026/herodl/main/scripts/get.ps1 | iex
```

**所有平台均可使用以下命令更新**

```sh
herodl update
```

运行 `herodl font` 安装 JetBrainsMono Nerd Font，然后在终端设置中选用该字体。如果图标显示异常，可以用 `herodl --no-icons` 启动。

## 主要功能

- 通过 HTTP Range 分段下载。服务器不支持范围请求时，自动改用单连接。
- 限制同时下载的任务数，支持暂停、断点续传和重试。有可用的校验值时，可验证文件完整性。
- 为整个队列或单个任务限速。实时查看下载和上传曲线、当前速度、平均速度、峰值速度和预计剩余时间。
- 支持鼠标操作、浅色和深色主题，以及完整、紧凑、极简和分栏四种布局。

分栏布局示意：

```text
HeroDL                                      60 s
> archive.zip  [######....]  60%  |  DL  _/^^\_/^^
  guide.pdf    [##########] 100%  |  UL  __/\/____
                                  |  8.2 MiB/s
a: Add   Space: Pause/Resume   ?: Help   q: Quit
```

## 下载与队列

将 `URL` 替换为文件链接。第一条命令将任务加入队列，第二条命令启动队列：

```sh
herodl add URL
herodl run
```

如需立即通过 `office` 代理分 8 段下载，将 `DIR` 替换为目标目录。下一节介绍如何配置该代理。

```sh
herodl get --dir DIR --segments 8 --proxy office URL
```

## 代理配置

在 JSON 配置文件中添加 `proxy` 字段。此示例默认使用系统代理，访问 `localhost` 时直连。请按实际情况替换 `office` 的代理地址和用户名，并在环境变量 `PROXY_PASS` 中设置密码。

```json
{
  "proxy": {
    "default": "system",
    "named": {
      "office": "socks5://alice:${PROXY_PASS}@proxy.example:1080"
    },
    "no_proxy": ["localhost"]
  }
}
```

测试代理延迟并查看出口 IP 地址：

```sh
herodl proxy test office
```

## 内置测速

测速功能由 Go 原生实现，无需安装或调用 Speedtest CLI。HeroDL 使用传统的 Speedtest HTTP 协议连接 Ookla 公开目录中的服务器。Ookla 服务仅限个人非商业用途。

第一条命令列出附近的服务器。第二条命令中的 `123` 应替换为列表中的服务器 ID。第三条命令直接使用 Cloudflare 测速，最后一条命令以 CSV 格式输出测速历史。

```sh
herodl speed --servers
herodl speed --server-id 123
herodl speed --server-id cloudflare
herodl speed --csv
```

在自动模式下，如果 Ookla 测速失败，HeroDL 会尝试使用 Cloudflare。延迟和抖动以毫秒为单位，下载和上传速度以 Mbps 为单位。服务器的可用性可能会变化，测量结果也可能与 Ookla 官方测速结果不同。

## 支持的链接

支持 HTTP 和 HTTPS 直链，以及 MediaFire、GoFile、Pixeldrain、Catbox、Litterbox、1fichier、Google Drive 和 Dropbox 的公开分享链接。MEGA 支持已列入计划。

请仅下载你有权获取的文件。对于能够列出内容的文件夹，可以勾选要下载的文件。并非所有类型的文件夹链接都能解析。如果网站要求登录或完成验证码，请先在浏览器中完成验证，再将直链粘贴到 HeroDL。网站改版可能影响链接解析。

## 快捷键

| 按键 | 操作 |
| --- | --- |
| `a` | 添加链接 |
| `v` | 从剪贴板添加链接 |
| `Space` | 暂停或继续下载 |
| `x` | 取消下载 |
| `r` | 重试 |
| `n` | 重命名文件 |
| `f` | 更改下载目录 |
| `o` | 打开文件 |
| `d` | 显示文件所在目录 |
| `g` | 切换图表时间范围 |
| `t` | 打开测速界面 |
| `s` | 打开设置 |
| `?` | 查看帮助 |
| `q` | 退出 |

公开仓库：[TechnoRed2026/herodl](https://github.com/TechnoRed2026/herodl) · 许可证：MIT · 贡献者：TechnoRed2026 和 Claude
