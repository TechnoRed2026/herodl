# HeroDL

English · [فارسی](docs/README.fa.md) · [简体中文](docs/README.zh-CN.md) · [Русский](docs/README.ru.md)

A terminal download manager for Linux, macOS and Windows. One Go binary, with a keyboard and mouse dashboard, a scriptable queue and a built-in network speed test.

**Linux / macOS**

```bash
curl -fsSL https://raw.githubusercontent.com/TechnoRed2026/herodl/main/scripts/get.sh | bash
```

**Windows PowerShell**

```powershell
irm https://raw.githubusercontent.com/TechnoRed2026/herodl/main/scripts/get.ps1 | iex
```

**Update** on any platform:

```sh
herodl update
```

Open a new terminal and run `herodl`. Use `herodl --no-icons` for ASCII controls and graphs. For icons, run `herodl font` and select JetBrainsMono Nerd Font in your terminal. `herodl font --list` checks installed families.

![HeroDL split view with a downloads table, live traffic graph and selected file details; simulated render of sample data](docs/transfers.png)

[Full-screen traffic](docs/traffic.png) · [New download](docs/start.png) · [Light theme preview](docs/themes.png)

## Transfers

- Start with eight HTTP ranges per file and three simultaneous files. A server that ignores Range uses one stream. Interrupted transfers retry with backoff; resuming from saved offsets requires range support.
- Pause, resume, cancel, retry, rename, move, open or reveal a file. Set a global cap or limits for individual downloads, in bytes per second. Zero means unlimited.
- Verify SHA-256 from `--sha256`, a `#sha256=...` fragment, supported share metadata or HTTP digest headers. A mismatch discards the partial file.
- Drop or paste links and `.txt` lists in terminals that support bracketed paste. List files can contain whitespace-separated URLs and lines starting with `#`. Use the dashboard checklist to pick individual files from a public listing.
- See current, average and peak speeds, elapsed time and ETA. Global and selected-file graphs cover 60 seconds, 5 minutes or 1 hour.
- Click the traffic graph or press `G` to expand it. Downloads and uploads use independent scales so a small upload stays visible during a fast download. When both are active, downloads appear above zero and uploads below. The full-screen view shows each direction's average and highest one-second rate in the selected window.
- Session and window averages, today's totals, the week starting Monday and the calendar month refer to HeroDL payloads, including speed tests, not all network traffic.

### CLI

Replace `URL` with an HTTP(S) link. Put flags before URLs.

```sh
herodl get --dir ./downloads --segments 8 --jobs 3 URL
herodl get --limit 2097152 --global-limit 8388608 links.txt
herodl get --clipboard
herodl get --name archive.zip --sha256 HEX_DIGEST URL
herodl add URL
herodl list --json
herodl run
herodl help
```

`add` queues without starting. `get`, `run`, `resume` and `retry` run queued work in the foreground. The CLI selects all files returned by a listing. `--name` and `--sha256` require a single file. Only one process manages a queue at a time: use the open dashboard for live controls, or interrupt the CLI with Ctrl+C before managing the saved queue.

```sh
herodl pause 1
herodl rename 1 new-name.zip
herodl folder 1 ./archives
herodl resume 1
herodl retry 2
herodl cancel 3
herodl show 1
herodl open 1
```

## Native speed test

HeroDL runs its **own Go implementation** of the legacy Speedtest HTTP protocol. It does not install or invoke Speedtest CLI. It gets nearby HTTPS servers from Ookla's directory, measures HTTP round trips and jitter, and runs parallel download and upload streams. A test uses real data. The first use of Ookla servers asks you to acknowledge the [personal, non-commercial use notice](https://www.speedtest.net/about/terms).

```sh
herodl speed --servers
herodl speed --server-id 123
herodl speed --server-id auto
herodl speed --server-id cloudflare
herodl speed --history
herodl speed --csv > speed.csv
```

Replace `123` with an ID from the nearby list. HeroDL remembers your selection. In `auto` mode, Cloudflare is the fallback if the nearby Ookla test fails. An explicit server selection never silently switches providers. Use `--accept` to acknowledge the notice in a script. Results go to stdout as JSON; progress goes to stderr.

Latency and jitter are in milliseconds; throughput is in decimal Mbps. These independent HTTP measurements can differ from official Speedtest results. They do not measure packet loss or generate an official result URL.

## Keyboard and mouse

Click rows or footer controls, or use the keyboard:

| Key | Action |
| --- | --- |
| `a` / `v` | Add a URL or list / read the clipboard |
| Up, Down, `k`, `j`, mouse wheel | Select a row |
| Space / `r` / `x` | Pause or resume / retry / cancel and discard partial data |
| `n` / `f` | Rename / change destination folder |
| `o` or Enter / `d` | Open completed file / open folder |
| `b` / `l` / `p` | Segments / byte limit / proxy for a job; pause it first |
| `1`–`4` / Tab / Shift+Tab | Switch between Downloads, Traffic, Speed test and Settings, or click a tab |
| `g` | Cycle the graph window, or click `60s`, `5m` or `1h` |
| `G` / Esc | Toggle full-screen traffic / return to transfers |
| `s` | Settings, live theme preview, font availability and proxy test |
| `t` | Speed test: `s` selects server, Enter runs, `e` exports CSV, Esc stops |
| Space / `a` / Enter in a checklist | Toggle one / toggle all / queue selected files |
| `c` / `?` / `q` | Changelog / help / quit |
| `y` / `n` or Esc | Confirm / decline |

Settings include light and dark themes from [HeroSSH](https://github.com/TechnoRed2026/herossh), split, full, compact and minimal layouts, animations, font preference, destination, segments, concurrency, global limit, proxy and in-app notifications. Split view stacks on narrow terminals. The terminal emulator controls the actual typeface.

## Public shares

| Site | Supported input |
| --- | --- |
| HTTP / HTTPS | Direct files, including `.txt` URLs |
| GoFile | Direct links and public API listings, nested folders and password prompts where the API allows access |
| MediaFire | Public file links and accessible listings |
| Pixeldrain | Files, lists and supported filesystem shares |
| Catbox / Litterbox | File links and public Catbox albums |
| 1fichier | Public files and listings; short free-mode waits are respected, longer waits are reported |
| Google Drive / Dropbox | Public file shares and folders with visible file links |

Only download files you have permission to access. Listings depend on the host's public API or exposed links. If a host requires a login, CAPTCHA, browser confirmation or subscription, open the share in a browser and paste an authorized direct link. Passwords and temporary request headers are not saved; a protected share may need to be added again after a restart. Encrypted MEGA links are planned.

## Proxies

`system` reads proxy environment variables and, on Windows, manual system proxy settings. `none` connects directly. HTTP, HTTPS, SOCKS4/4a and SOCKS5/5h are supported. SOCKS4 uses a user ID, not a password. For authentication, set `PROXY_PASS` in your environment and keep the reference literal:

```sh
herodl proxy add office 'socks5://alice:${PROXY_PASS}@proxy.example:1080'
herodl proxy add local http://127.0.0.1:8080
herodl proxy use office
herodl proxy bypass 'localhost,*.lan'
herodl proxy list
herodl proxy test office
herodl get --proxy local URL
herodl proxy use system
```

The proxy test checks your exit IP and latency through ipify. Share resolution, transfers, speed tests, background version checks, release updates and font downloads use the configured HTTP client. External programs such as Git, Go and the bootstrap downloader use their own environment settings.

## Installation and data

The installer works per user. With Git and Go 1.26 or newer, it builds `main` in a dedicated checkout. Otherwise it downloads a [release archive](https://github.com/TechnoRed2026/herodl/releases) and verifies SHA-256 before running it. On Unix, prebuilt installs require `unzip` and `sha256sum` or `shasum`. Set `HERODL_RELEASE=1` before the install command to prefer a release even with Go installed.

`herodl update` follows the installed channel, skips unchanged builds and validates the staged executable before replacement. Use `herodl update --release`, `herodl update --tag v0.1.0` or `herodl update --source` to select explicitly. `herodl install` installs a manually downloaded binary. `--no-path` and `--no-font` skip the corresponding installation steps.

| Platform | Default executable | Settings and history |
| --- | --- | --- |
| Linux | `~/.local/bin/herodl` | `$XDG_CONFIG_HOME/herodl` or `~/.config/herodl` |
| macOS | `~/.local/bin/herodl` | `~/Library/Application Support/herodl` |
| Windows | `%LOCALAPPDATA%\Programs\HeroDL\herodl.exe` | `%APPDATA%\herodl` |

`HERODL_CONFIG` overrides the data directory. It contains human-readable `settings.json`, `queue.json`, `traffic.json` and `speed.json` as they are created. Keep these private: the queue contains source URLs that may grant access to files. Partial files and their `.json` checkpoints live next to the destination.

## Development

```sh
CGO_ENABLED=0 go build -trimpath -o herodl ./cmd/herodl
go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o herodl.exe ./cmd/herodl
go test -race ./...
```

Tests use local HTTP servers, resolver fixtures, mock transports and temporary Git repositories. To add a resolver, implement `Match` and `Resolve` in `internal/resolve`, register it before the direct handler, and include offline fixtures. Version tags such as `v0.1.0` trigger release builds for Linux, macOS and Windows on amd64 and arm64.

Contributors: [TechnoRed2026](https://github.com/TechnoRed2026) and Claude. [MIT license](LICENSE).
