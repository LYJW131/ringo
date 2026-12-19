<div align="center">

<img src="resources/icon.png" width="112" alt="Ringo">

# Ringo

**Apple Music 的原生桌面客户端**

用 Go 写成，界面由 [MyGo](https://github.com/egoist/mygo) 的原生 UI 绘制，不套网页。macOS、Windows、Linux 三个平台。

**简体中文** · [English](README.en.md)

[![Test](https://github.com/LYJW131/ringo/actions/workflows/test.yml/badge.svg)](https://github.com/LYJW131/ringo/actions/workflows/test.yml)

</div>

> [!IMPORTANT]
> Ringo 是个人项目，与 Apple 没有任何关系，也没有得到它的认可。它使用 music.apple.com 网页播放器自己的接口，不是公开 API，Apple 随时可能更改；这样使用很可能不符合 Apple 的服务条款，账户有被限制的风险。只用你自己的、有有效订阅的账户，后果自负。

## 功能

- **主页、新发现、广播**：按 Apple Music 自己的版式呈现，顶部大图、横向货架、歌曲列、直播电台，每个区块都能「查看全部」。
- **搜索**：未输入时是类别浏览；搜索结果一页列出最佳结果、艺人、专辑、歌曲、播放列表、电台和视频。
- **资料库与置顶**：最近添加（按添加时间分组）、艺人、专辑、歌曲、专属推荐、所有播放列表，以及侧边栏**置顶内容**（支持置顶、取消置顶与拖动排序）。专辑和歌曲可以按标题或最近添加排序、只看喜爱、在其中查找；后面的内容提前取好，滚动时不用等。你上传到资料库的歌曲也能播放。
- **专辑、艺人、播放列表页**：编辑介绍、封面取色的背景、音质标识、热门歌曲标记，以及「其他版本」「更多作品」「类似艺人」等后续内容；专辑页有唱片公司和它的页面，资料库里只收了一部分的专辑可以「显示完整的专辑」；艺人页的页头、简介和歌曲排行与 Mac 上的「音乐」一致。
- **动态封面**：专辑和播放列表页的封面、艺人页顶部大图、主页竖版推荐卡片，Apple Music 有动态版本的就静音循环播放；可在设置里关闭，系统要求减少动态效果时只显示静态图。
- **播放与音质**：底层基于纯 Go（`CGO_ENABLED=0`）原生引擎 [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go)，无需任何外部 wrapper 进程或虚拟机，覆盖 macOS（arm64 / amd64）、Windows（amd64 / arm64）与 Linux（amd64 / arm64）全平台。在应用内用 **Apple ID** 登录后即可开箱直连播放 256 kbps AAC、64 kbps 高效（HE-AAC）、至高 24-bit/192 kHz 的 ALAC 无损，以及杜比全景声歌曲的耳机版（双耳渲染）或扬声器版（立体声下混），并支持应用内查看订阅状态与管理已授权设备槽位。播放栏实时显示当前音质，macOS 上默认支持匹配硬件采样率。
- **音量平衡**：按 Apple 为每首歌测得的响度把音量拉齐；按顺序听一张专辑时改用整张专辑的响度，保留曲目之间的强弱。
- **歌词**：逐字跟随。当前行清晰，其余行按远近虚化，换行像一道波传下去，光在词内扫过；对唱分列左右，背景人声小一号跟在下面，间奏时有呼吸的圆点。有翻译时一并显示；没有时间轴的歌词整篇可读。
- **操作**：插播、最后播放、添加到资料库与移除、喜爱（先加入资料库，再喜爱，和 Apple Music 一样）、添加到歌单、新建播放列表，以及给自己的播放列表改名、从资料库删除、移除和上下移动歌曲、无限连播。
- **桌面端该有的**：媒体键、托盘、macOS 刘海播放器、深浅色外观、会话恢复、歌曲缓存。
- 简体中文和英文，用语与 Apple Music 一致。

还没有的：音乐视频的播放、Replay、社交资料、演出信息。

## 截图

| | |
| --- | --- |
| ![主页（3:4 竖版推荐、置顶内容与最近播放）](docs/screenshots/home.jpg) | ![歌单页（封面取色背景与曲目列表）](docs/screenshots/playlist.jpg) |
| ![艺人页（全宽页头、最新发行与歌曲排行）](docs/screenshots/artist.jpg) | ![专辑页（取色背景、音质标识与更多作品）](docs/screenshots/album.jpg) |
| ![资料库（排序、只看喜爱与页内查找）](docs/screenshots/library.jpg) | ![黑胶逐字歌词视图](docs/screenshots/lyrics.jpg) |
| ![多账户与内置 Apple ID 无损登录](docs/screenshots/accounts.jpg) | ![聚合搜索](docs/screenshots/search.jpg) |

截图为 macOS 真实窗口（简体中文界面，已隐去个人账户信息），重点展示 Ringo 区别于通用播放器插件的原生 Apple Music 页面。

## 下载与自动更新

在 [Releases](https://github.com/LYJW131/ringo/releases) 页面下载对应平台的包，或直接使用一键安装脚本（支持应用内 Ed25519 验签自动增量更新）：

- **Windows**：下载 `ringo-setup-*.exe` 安装程序（默认安装到当前用户目录，支持应用内自动更新；暂未代码签名，若遇 SmartScreen 提示点「更多信息 › 仍要运行」即可），或在 PowerShell 中运行：
  ```powershell
  irm https://github.com/LYJW131/ringo/releases/latest/download/install.ps1 | iex
  ```
- **Linux**（需要 GTK 4.14 及以上；动态封面和 AAC 播放使用 GStreamer）：
  - 播放 AAC（含高效档）需要 AAC 解码插件。Debian/Ubuntu 安装 `gstreamer1.0-plugins-base` 和 `gstreamer1.0-libav`，Arch 安装 `gst-plugins-base` 和 `gst-libav`。
  - **推荐（支持应用内自动更新）**：一键安装到 `~/.local/ringo.app`（或手动解压 `.tar.gz` 到用户可写目录运行）：
    ```sh
    curl -fsSL https://github.com/LYJW131/ringo/releases/latest/download/install.sh | sh
    ```
  - **系统包管理器（`.deb` / `.rpm`）**：安装到 `/opt/ringo`，由系统包管理器升级；点击「检查更新」仍会检查新版本并提供直达 Releases 页面的入口。
- **macOS**：下载 `.dmg` 拖入「应用程序」，或使用上面的 `install.sh` 一键安装（支持应用内自动更新）。安装包已使用 Apple Developer ID 签名并公证，可直接打开。

> [!NOTE]
> `v0.3.0` 及更早版本尚未启用内置更新源，需要手动安装一次包含自动更新功能的新版本，之后即可在应用内自动检查并增量更新。

## 登录

在首次启动的登录引导页或「设置 › 账户 › 添加账户…」中，直接输入 Apple ID、密码和双重认证验证码即可在应用内完成登录。内置纯 Go 原生引擎 [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go) 在进程内完成设备注册、认证、令牌刷新与 FairPlay 解密，开箱即播无损，无需虚拟机、外部 wrapper 或任何原生二进制依赖（覆盖 macOS arm64/amd64、Windows amd64/arm64 与 Linux amd64/arm64 全平台）。

支持登录多个 Apple ID 账户，每个账户各自保存独立状态，在侧栏底部的账户菜单或「设置 › 账户」里点一下即可切换。顶部卡片展示当前使用的账户；下方列表并排列出所有已添加账户，显示头像和名字、地区、`Apple ID` 与 `无损` 标识以及订阅状态，右侧提供统一的**当前使用 / 切换**按钮；行末 `...` 菜单可管理已授权设备（查看与解绑旧设备槽位）或移除账户。

未登录也能点「先逛逛」浏览目录、搜索和查看页面；播放、资料库和个人推荐需要登录。

## 无损、高效与杜比全景声

无损、高解析度无损、高效和杜比全景声均由内置纯 Go 原生引擎 [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go) 直接在进程内完成解密与播放，不占用本地端口、无额外后台进程。

1. 在首次启动引导页或「设置 › 账户」里用 **Apple ID** 登录账户。
2. 在「设置 › 播放」里把「流播放」设为「高效」（HE-AAC，64 kbps）、「无损」（最高 24 位/48 kHz）或「高解析度无损」（最高 24 位/192 kHz）。
3. 「杜比全景声」可选「耳机」或「扬声器」：有杜比全景声版本的歌曲，分别播放 Apple 为耳机渲染好的双耳版本（戴耳机才有空间感，没有头部追踪）和杜比混成立体声的版本。这两种都是 256 kbps 的 AAC，开启后这些歌曲不再以无损播放。Ringo 只输出立体声，不解码 5.1 声床。

「音质偏好」默认先尝试所选音质，必要时降级。默认设置允许用缓存中更高档的版本播放。选「稳定优先」后，即使选择无损或全景声，也会依次优先尝试 AAC 和 HE-AAC。这个顺序固定，不会随网速自动调整。「仅使用所选音质」会跳过不符合条件的歌曲。切换音质会更新下一首的预载，正在播放的歌曲继续使用原音轨。

在「设置 › 播放 › 音频输出」中可以选择本次运行的输出设备、刷新设备列表、切换均衡器预设，并查看音源、解码和输出格式。设备采样率未知时，音频链路会标出混音采样率。默认无缝衔接已预载的歌曲，也可选 3、6 或 9 秒交叉淡化。缓冲不足会缩短重叠时间。

AAC 的首尾填充只在有可靠的时长或剪辑信息时裁掉。歌曲本身的静音会保留。Ringo 使用共享输出，设备采样率匹配不代表独占直通。

播放中断后，播放器会自动尝试恢复。重试失败会停在当前歌曲，再按播放键可从中断处重新获取音频。直播电台从当前直播位置重新连接。切换账户时会停止播放并保留队列，手动继续时使用新账户重新获取音频。

## 构建

需要 [Go](https://go.dev/dl/) 1.27 或更高版本，以及运行 `mygo.config.ts` 用的 [Bun](https://bun.sh)。不需要 cgo，任何一台机器都能编译三个平台的包。

```bash
go tool mygo dev
```

```bash
go tool mygo build -platform darwin/arm64,windows/amd64,linux/amd64
```

```bash
go test ./...
```

产物在 `build/` 下：macOS 是 `.app` 和 `.dmg`，Windows 是 `.exe` 和安装程序，Linux 是可执行文件、`.deb`、`.rpm` 和 `.tar.gz`。

推送到 `main` 和每个拉取请求都会跑 [Test](.github/workflows/test.yml)：格式、`go vet`、六个平台的编译，以及 Linux 和 macOS 上的全部测试。推送 `v` 开头的标签会由 [Release](.github/workflows/release.yml) 打出三个平台的包，放进一个草稿发布，由人工确认后发布。给代码助手看的约定在 [AGENTS.md](AGENTS.md)。

### 原生播放实测

[冷缓存起播回归报告](docs/performance/2026-12-14-cold-start/README.md) 对比了 v0.3.11 至 v1.3.2 的九个正式版，附五个关键版本的 600 次交错实测记录和离线复算方法。

将环境变量 `APPLE_MUSIC_NATIVE_DIR` 指向一个已有的单账户会话目录，里面应包含 `device.json` 和 `session.json`。以下用例只读取这两份文件的临时副本，关闭收听历史，不登录或置备设备。测试会访问 Apple Music 并读取音频。

```bash
go test -count=1 ./internal/applemusic -run '^TestLive(SignedIn|Lossless|QualityFallback|Qualities|SoundCheck|AlbumLoudness|Radio)$'
```

曲库因地区而异，可以用 `APPLE_MUSIC_HIRES_SONG`、`APPLE_MUSIC_48K_SONG`、`APPLE_MUSIC_ATMOS_SONG` 和 `APPLE_MUSIC_SONG` 分别指定高解析度、48 kHz、杜比全景声和常规测试曲。目录和凭据请留在仓库外。

## 和插件的关系

Ringo 的 Apple Music 部分最初是 MyGo Music 的插件 [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music)。如今 Ringo 已全面切换至纯 Go 进程内原生引擎 [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go)，在全平台直接完成无损播放、音频解密、音量平衡与收听历史，同时通过直接控制应用本身实现 Apple Music 版式、动态封面、侧边栏置顶、资料库排序筛选、多账户一键切换、播放栏音质标识与自动连播。两者的逐项对照与界面对比图，见[插件的 README](https://github.com/LYJW131/mygo-music-apple-music#ringo)。

## 隐私

- 没有统计和跟踪。除检查与下载更新时连接 GitHub Releases（可在设置中关闭），以及你自行配置的 OpenTelemetry 端点外，Ringo 只直接连接 Apple 的服务器。
- Apple ID 密码仅在登录与双重认证期间保存在内存中，不落盘；登录后的会话凭证、设备注册状态与缓存的 media-user-token 保存在本机的应用数据目录里，只发给 Apple；移除账户只删除本机的这一份。
- 「使用收听历史记录」开启时（默认开启），会像 Apple 网页版播放器一样把播放记录发给 Apple：每首歌的开始、暂停、继续、拖动、结束，以及它是从哪张专辑、哪个播放列表或哪个电台播的，用于「最近播放」、Replay 和推荐；退出应用时会等最多 2 秒，把正在播那首的结束发出去。可在「设置 › 通用」里关闭，关闭时什么都不发。
- 解密在本机进行；Ringo 只播放，不提供把歌曲另存为文件的功能。

## 致谢与许可证

[AGPL-3.0](LICENSE)。Ringo 用到和附带的第三方作品、各自的许可证，见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

- 播放器和界面基础来自 [MyGo Music](https://github.com/egoist/mygo-music)（AGPL-3.0），界面框架是 [MyGo](https://github.com/egoist/mygo)。
- Apple Music 部分移植自 [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music)；播放、原生协议与无损解密由纯 Go 库 [amcore-hiro-go](https://github.com/SyngUp/amcore-hiro-go) 提供，其原始实现来自 [Hiro](https://github.com/SyngUp/Hiro)（项目名来自 [Hiro Shinosawa (篠澤広)](https://bangumi.tv/character/153582)）。
- 高效档的 HE-AAC 由 [MyGo 分支](https://github.com/LYJW131/mygo) 调用系统解码器播放：macOS 使用 AudioToolbox，Windows 使用 Media Foundation，Linux 使用 GStreamer。
- 品牌资产的说明见 [brand/README.md](brand/README.md)。Ringo 的名称与图形不使用 Apple 的商标；Apple Music 是 Apple Inc. 的商标。
