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
- **资料库**：最近添加（按添加时间分组）、艺人、专辑、歌曲、专属推荐、所有播放列表。专辑和歌曲可以按标题或最近添加排序、只看喜爱、在其中查找；后面的内容提前取好，滚动时不用等。你上传到资料库的歌曲也能播放。
- **专辑、艺人、播放列表页**：编辑介绍、封面取色的背景、音质标识、热门歌曲标记，以及「其他版本」「更多作品」「类似艺人」等后续内容；专辑页有唱片公司和它的页面，资料库里只收了一部分的专辑可以「显示完整的专辑」；艺人页的页头、简介和歌曲排行与 Mac 上的「音乐」一致。
- **动态封面**：专辑和播放列表页的封面、艺人页顶部大图、主页竖版推荐卡片，Apple Music 有动态版本的就静音循环播放；可在设置里关闭，系统要求减少动态效果时只显示静态图。
- **播放**：整首 256 kbps AAC；配置 wrapper 后可播放至高 24-bit/192 kHz 的 ALAC 无损、64 kbps 的高效（HE-AAC），以及杜比全景声歌曲的耳机版（双耳渲染）或扬声器版（立体声下混）。
- **音量平衡**：按 Apple 为每首歌测得的响度把音量拉齐；按顺序听一张专辑时改用整张专辑的响度，保留曲目之间的强弱。
- **歌词**：逐字跟随。当前行清晰，其余行按远近虚化，换行像一道波传下去，光在词内扫过；对唱分列左右，背景人声小一号跟在下面，间奏时有呼吸的圆点。有翻译时一并显示；没有时间轴的歌词整篇可读。
- **操作**：插播、最后播放、添加到资料库与移除、喜爱（先加入资料库，再喜爱，和 Apple Music 一样）、添加到歌单、新建播放列表，以及给自己的播放列表改名、从资料库删除、移除和上下移动歌曲、无限连播。
- **桌面端该有的**：媒体键、托盘、macOS 刘海播放器、深浅色外观、会话恢复、歌曲缓存。
- 简体中文和英文，用语与 Apple Music 一致。

还没有的：音乐视频的播放、Replay、社交资料、演出信息。

## 截图

| | |
| --- | --- |
| ![主页](docs/screenshots/home.jpg) | ![新发现](docs/screenshots/new.jpg) |
| ![艺人](docs/screenshots/artist.jpg) | ![专辑](docs/screenshots/album.jpg) |
| ![歌词](docs/screenshots/lyrics.jpg) | ![搜索](docs/screenshots/search.jpg) |

截图是 Linux 上的真实窗口，登录的是日本区的账户，界面语言为简体中文。

## 下载

在 [Releases](https://github.com/LYJW131/ringo/releases) 页面下载对应平台的包：macOS 是 `.dmg`，Windows 是安装程序，Linux 是 `.deb` 或 `.tar.gz`（解开后运行其中的 `ringo`）。

macOS 的包没有经过 Apple 公证，第一次打开要在「系统设置 › 隐私与安全性」里放行。

## 登录

可以登录多个账户，在侧栏底部的账户菜单或「设置 › 账户」里点一下就切换。「设置 › 账户 › 添加账户…」提供五种登录方式，每个账户各自保存自己的方式：

1. **网页登录**：在 Apple 自己的页面登录。这个页面不支持通行密钥和安全密钥，账户播放 AAC。
2. **手动令牌**：在已登录的 [music.apple.com](https://music.apple.com) 复制 Cookie 中 `media-user-token` 的值并粘贴。账户播放 AAC；Apple 拒绝令牌时会要求粘贴新的。
3. **远程 Wrapper**：填写 Wrapper 地址、需要时的密钥，以及确切账户（Apple ID 或实例 ID；留空则用唯一或第一个可用账户）。Wrapper 提供并刷新令牌，账户可播放无损。
4. **远程 Wrapper + 令牌**：粘贴令牌，并填写 Wrapper 地址和密钥。令牌就是账户，Wrapper 只负责解密，账户可播放无损。
5. **内置 Wrapper**：在 App 内用 Apple ID、密码和验证码登录。内置 Wrapper 持有这个账户，可播放无损。

五种账户可以并排出现在列表里，各自显示最近见到的 Apple Music 头像和名字、地区、登录方式，以及能否播放无损。账户菜单可编辑该方式的字段或移除账户；由 Wrapper 持有的账户没有退出登录，要离开就切换或移除。

未登录也能浏览目录、搜索和查看页面；播放、资料库和个人推荐需要登录。

## 无损、高效与杜比全景声

无损、高解析度无损、高效和杜比全景声通过当前账户自己的 wrapper 播放：它可以是远程 [wrapper-manager](https://github.com/AMDL-Web/wrapper/tree/amdl/manager)，也可以是内置 wrapper。切换账户会同时切换 amhelper 用来解密的 wrapper；没有 wrapper 的账户播放 AAC。

1. 在「设置 › 账户」里用「远程 Wrapper」「远程 Wrapper + 令牌」或「内置 Wrapper」添加账户。
2. 在「设置 › 播放」里把「流播放」设为「高效」（HE-AAC，64 kbps）、「无损」（最高 24 位/48 kHz）或「高解析度无损」（最高 24 位/192 kHz）。
3. 「杜比全景声」可选「耳机」或「扬声器」：有杜比全景声版本的歌曲，分别播放 Apple 为耳机渲染好的双耳版本（戴耳机才有空间感，没有头部追踪）和杜比混成立体声的版本。这两种都是 256 kbps 的 AAC，开启后这些歌曲不再以无损播放。Ringo 只输出立体声，不解码 5.1 声床。

没有 wrapper 或取不到对应音轨时，自动以 256 kbps AAC 播放。能访问 wrapper 端口的人都能使用其中的账户，不要把没有密钥保护的 wrapper 暴露到公网。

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

产物在 `build/` 下：macOS 是 `.app` 和 `.dmg`，Windows 是 `.exe` 和安装程序，Linux 是可执行文件、`.deb` 和 `.tar.gz`。

推送到 `main` 和每个拉取请求都会跑 [Test](.github/workflows/test.yml)：格式、`go vet`、六个平台的编译，以及 Linux 和 macOS 上的全部测试。推送 `v` 开头的标签会由 [Release](.github/workflows/release.yml) 打出三个平台的包，放进一个草稿发布，由人工确认后发布。给代码助手看的约定在 [AGENTS.md](AGENTS.md)。

## 和插件的关系

Ringo 的 Apple Music 部分最初是 MyGo Music 的插件 [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music)。插件只能通过宿主的插件接口交出数据，Ringo 把同一套代码移植成 Go、编进应用，于是可以改应用本身：版式、动态封面、多账户、播放事件的上报、音质分档这些都是这样做出来的。两者逐项的对照和插件方案的限制，见[插件的 README](https://github.com/LYJW131/mygo-music-apple-music#ringo)。

## 隐私

- 没有统计和跟踪。Ringo 只连接 Apple 的服务器，以及你自己填的 wrapper。
- media-user-token 以明文保存在本机的应用数据目录里，只发给 Apple；退出登录只删除本机的这一份。
- 「使用收听历史记录」开启时（默认开启），会像 Apple 网页版播放器一样把播放记录发给 Apple：每首歌的开始、暂停、继续、拖动、结束，以及它是从哪张专辑、哪个播放列表或哪个电台播的，用于「最近播放」、Replay 和推荐；退出应用时会等最多 2 秒，把正在播那首的结束发出去。可在「设置 › 通用」里关闭，关闭时什么都不发。
- 解密在本机进行；Ringo 只播放，不提供把歌曲另存为文件的功能。

## 致谢与许可证

[AGPL-3.0](LICENSE)。Ringo 用到和附带的第三方作品、各自的许可证，见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

- 播放器和界面基础来自 [MyGo Music](https://github.com/egoist/mygo-music)（AGPL-3.0），界面框架是 [MyGo](https://github.com/egoist/mygo)。
- Apple Music 部分移植自 [mygo-music-apple-music](https://github.com/LYJW131/mygo-music-apple-music)；无损部分的实现基于 [apple-music-downloader](https://github.com/AMDL-Web/apple-music-downloader)、[wrapper](https://github.com/WorldObservationLog/wrapper) 和 [Temari](https://github.com/WorldObservationLog/Temari)。
- 动态封面用 [FFmpeg](https://ffmpeg.org) 的 H.264 解码器解码（LGPL-2.1 或更高版本），编译成 WebAssembly 后由 [wazero](https://wazero.io)（Apache-2.0）运行；`internal/video/wasm/build.sh` 用固定版本的源码重建它。
- 高效档的 HE-AAC 用 FFmpeg 的 AAC 解码器解码（LGPL-2.1 或更高版本），同样编译成 WebAssembly 由 wazero 运行；`github.com/AMDL-Web/amcore-go` 的 `player/heaac/wasm/build.sh` 用固定版本的源码重建它。
- 品牌资产的说明见 [brand/README.md](brand/README.md)。Ringo 的名称与图形不使用 Apple 的商标；Apple Music 是 Apple Inc. 的商标。
