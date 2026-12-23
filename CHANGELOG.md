# Changelog

All notable changes to Ringo are written down here. Versions follow [Semantic Versioning](https://semver.org).

## [1.4.0]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.3.4...v1.4.0)

### English

- **Music Video Playback & Library Music Videos**: Added full in-app Music Video playback backed by FairPlay Enhanced HLS (dual-track fMP4 local decryption with CEA-608 CC1 and WebVTT subtitles), automatic Classic MP4 fallback, and catalog preview fallback. Added **Library → Music Videos** with 16:9 widescreen cards and a Ringo-native cinema overlay featuring a centered top minimize handle, soft gradient HUD, quality/audio/subtitle selection, Picture-in-Picture, fullscreen, keyboard shortcuts, and OS media-key/menu/tray routing. Minimizing the overlay smoothly collapses the Music Video into the bottom player bar without interrupting playback, with live miniature preview, scrubber, re-expand, and stop controls.
- **Encrypted Credential Storage & Account Migration**: Added AES-256-GCM at-rest encryption for native Apple ID credentials backed by macOS Data Protection Keychain (with embedded Developer ID provisioning profile and keychain entitlements), Windows Credential Manager, and Linux Secret Service, gracefully degrading to private `0600` local files when an OS vault is unavailable. Added **Export Account** (portable ZIP with owner-only file permissions), **Import Account** (ZIP/JSON), **Import from Wrapper / Native Lite** (in-process migration without consuming a new Apple device slot), and locked-account recovery (**Reset & Sign In Again**).
- **Playback & Lyrics Polish**: Added **Lyric Text Size** (`Small`, `Standard`, `Large`, `Extra Large`) in Settings → Playback → Lyrics, and a subtle **Slow connection…** indicator when online playback takes unusually long to start or buffer.
- **Core Engine Upgrade**: Upgraded embedded `amcore-hiro-go` to `v1.30.0`, `amcore-hiro-go/player` to `v1.11.5`, and `MyGo` to the latest native UI & video playback build.

### 简体中文

- **音乐视频（MV）播放与资料库支持**：新增应用内完整音乐视频播放，支持 FairPlay Enhanced HLS（双轨 fMP4 本地解密与 CEA-608 CC1 / WebVTT 字幕）、Classic MP4 自动回退与目录预览兜底；侧边栏新增 **资料库 → 音乐视频**（16:9 宽屏网格），点击进入 Ringo 原生风格影院播放层（上方正中缩小把手、柔和渐变三段式底栏、画质/音轨/字幕切换、画中画、全屏、快捷键与系统媒体键/菜单栏/托盘接管）。收起全屏时平滑转入下方播放栏继续播放，支持底栏实时缩略画面、进度拖动、一键还原全屏与停止。
- **凭据静态加密与账户迁移**：新增原生 Apple ID 凭据 AES-256-GCM 静态加密，接入 macOS 钥匙串（Data Protection Keychain，已内置签名权限与 Provisioning Profile）、Windows 凭据管理器与 Linux 密钥服务（系统密钥库不可用时自动降级为 `0600` 本机私密文件）；在「设置 → 账户」新增 **导出账户**、**导入账户（ZIP/JSON）**、**从 Wrapper / Native Lite 目录迁移**（不额外占用 Apple 设备名额）与锁定账户重置恢复。
- **播放与歌词体验优化**：在「设置 → 播放 → 歌词」新增 **歌词字号**（小 / 标准 / 大 / 特大）调节，并加入克制的 **网络较慢…** 缓冲提示。
- **底层核心引擎升级**：内置 `amcore-hiro-go` 升级至 `v1.30.0`，播放引擎升级至 `v1.11.5`，并同步升级 `MyGo` 原生视频与密钥库能力。

## [1.3.4]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.3.3...v1.3.4)

### English

- Fixed a crash on macOS when starting High Efficiency playback. Ringo now uses the system AAC decoder for songs and live radio, including HE-AAC and HE-AAC v2.
- **Linux:** AAC playback requires GStreamer with an AAC decoder. Install `gstreamer1.0-plugins-base` and `gstreamer1.0-libav` on Debian/Ubuntu, or `gst-plugins-base` and `gst-libav` on Arch.

### 简体中文

- 修复 macOS 上开始播放「高效」音质时可能闪退的问题。歌曲和直播电台现在统一使用系统 AAC 解码器，支持 HE-AAC 和 HE-AAC v2。
- **Linux：** 播放 AAC 需要 GStreamer 和 AAC 解码插件。Debian/Ubuntu 请安装 `gstreamer1.0-plugins-base` 和 `gstreamer1.0-libav`，Arch 请安装 `gst-plugins-base` 和 `gst-libav`。

## [1.3.3]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.3.2...v1.3.3)

### English

- Added automatic Classic `.m4p` AAC playback fallback via `amcore-hiro-go v1.8.0`: catalog tracks that lack both Enhanced HLS and legacy WebPlayback HLS streams now play seamlessly using pure-Go streaming decryption with native `ludt` Sound Check loudness, backed by the simplified pure-Go crypto and protocol stack (SPC v3, GrandSlam ADI, mono ALAC, CBCS, and radio alignment).
- Shared `playback.HintStore` across browsing and playback (`amcore-hiro-go v1.7.0`, `player v1.3.2`) with monotonic freshness over cached disk entries, chunk-0 startup Range concurrency ramp-up, and 50% active-download prefetch watermark gating for faster cold starts.
- Improved storefront and CDN resilience under degraded networks (`amcore-hiro-go v1.7.1–v1.7.3`) with header-RTT adaptive `RequestGate` pacing, slower-route baseline re-anchoring, unpaced CDN `429` cooldown isolation, failed-chunk retry telemetry preservation, and `StoreClient.WaitSAP` draining during cold storefront discovery.

### 简体中文

- 新增 Classic `.m4p` AAC 自动兜底播放能力（升级至 `amcore-hiro-go v1.8.0`）：缺少 Enhanced HLS 且无 WebPlayback HLS 流的老曲目，现自动回退走纯 Go 流式解密播放并读取原生 `ludt` 音量平衡响度，同时合入简化后的纯 Go 密码学与协议栈对齐（SPC v3、GrandSlam ADI、单声道 ALAC、CBCS 与广播流）。
- 浏览与播放流程共享 `playback.HintStore`（`amcore-hiro-go v1.7.0`、`player v1.3.2`），引入单调新鲜度控制、首分片（chunk-0）并发梯度拉升与 50% 活跃下载预取水位门控，进一步缩短冷启动起播耗时。
- 强化弱网与限流场景下的稳定性（`amcore-hiro-go v1.7.1–v1.7.3`）：引入基于响应头 RTT 的自适应 `RequestGate` 节流与慢路由基线重锚定、独立隔离 CDN `429` 冷却、保留失败分片重试观测数据，并修复冷启动商店区发现期间的 `StoreClient.WaitSAP` 排空。

## [1.3.2]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.3.1...v1.3.2)

### English

- Eliminated multi-second buffering on uncached tracks by restoring the catalog `enhancedHls` fast path (skipping `subPlaybackDispatch` whenever the catalog manifest already satisfies the requested quality), warming Apple's global FairPlay prefetch key on session start, and streaming the opening audio segment immediately while per-song FairPlay keys finish in parallel (`amcore-hiro-go v1.5.3`).
- Fixed a cache regression introduced in `v1.3.0` where 44.1/48 kHz lossless tracks re-downloaded on every replay when Hi-Res Lossless was selected (`amcore-hiro-go/player v1.3.1`), automatically reusing and backfilling existing cached lossless files as well.
- Prevented background browse-ahead warming from delaying manual track selection: speculative requests now run at background priority, cancel promptly when superseded by a foreground play, never leak `ahead=1` into cached stream URLs, and share Ringo's warmed CDN edge transport.

### 简体中文

- 彻底解决未命中缓存歌曲起播慢、反复卡在「正在缓冲…」的问题：恢复目录 `enhancedHls` 快路径（目录清单满足所选音质时直接跳过 `subPlaybackDispatch`），在会话初始化时异步预热全局 FairPlay 预取密钥，并允许首段音频立即流式起播、单曲密钥在后台并行补齐（升级至 `amcore-hiro-go v1.5.3`）。
- 修复 `v1.3.0` 引入的缓存失效回归：偏好设为高解析度无损时，44.1/48 kHz 普通无损曲目重播将直接命中本地磁盘缓存而不再重复下载，并自动复用与回填旧版已有缓存（升级至 `amcore-hiro-go/player v1.3.1`）。
- 消除后台预热拖慢前台点播的问题：后台预热统一降为低优先级，前台点播同一首歌时立即取消并接管慢速预热，不再将 `ahead=1` 写入缓存流 URL，同时复用 Ringo 已预热的 CDN 连接池。

## [1.3.1]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.3.0...v1.3.1)

### English

- Sped up playback start for uncached tracks by removing the extra catalog metadata lookup before FairPlay stream preparation, preserving audio traits learned before the playback session opens, and upgrading to `amcore-hiro-go v1.5.2` (with background media token refresh after long uptime).
- Prevented playback and background prefetch from stalling indefinitely on degraded Apple CDN or Store edges by switching Ringo's HTTP transport to `cdnhttp.EdgeTransport` with bounded timeouts and bad-IP deprioritization, capping per-track background warming, and adding active-read stall recovery for audio streams.
- Pinned playback requests strictly to the active signed-in account without pooling or cross-region failover across inactive accounts.

### 简体中文

- 显著加快未命中缓存曲目的起播速度：移除了 FairPlay 起播准备前的同步目录元数据查询、保留播放会话懒初始化前已获取的音质信息，并升级至 `amcore-hiro-go v1.5.2`（支持长驻运行后后台无感续期媒体令牌）。
- 修复网络命中慢速或停滞的 Apple CDN / Store 节点时长期卡在「正在缓冲…」的问题：将 Ringo 的 HTTP 传输层切换为带超时上限与坏 IP 降权的 `cdnhttp.EdgeTransport`，为后台预热增加单曲超时，并为音频流分段拉取加入活跃读停滞恢复。
- 将播放请求严格绑定至当前激活账号，不再在未激活的已登录账号之间跨区轮询或负载均衡。

## [1.3.0]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.2.1...v1.3.0)

### English

- When the next song is ready, Ringo now plays it without a gap by default. For a smoother blend, choose a 3, 6 or 9 second crossfade. Ringo shortens the overlap if there isn't enough buffered audio.
- Pick an audio output for the current session, try an equalizer preset and see the source, decoded audio and output formats separately.
- Choose how Ringo handles unavailable audio quality: prefer quality, favor stable playback or require the exact quality you selected. If playback is interrupted, press Play to retry from the saved position.
- Switching accounts stops playback but keeps the queue. Songs are loaded again with the new account. Ringo also checks for incomplete or overlapping playlist pages before applying edits.

### 简体中文

- 下一首准备好后，默认无缝衔接。也可选择 3、6 或 9 秒交叉淡化，缓冲不足时会自动缩短重叠时间。
- 可以为本次播放会话选择输出设备、切换均衡器预设，并分别查看音源、解码和输出格式。
- 所选音质不可用时，可选择音质优先、稳定优先，或只播放指定音质。播放中断后，按播放键可从保留的进度重试。
- 切换账号会停止播放并保留队列，歌曲由新账号重新加载。编辑歌单前会检查分页是否有遗漏或重叠，避免误删曲目。

## [1.2.1]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.2.0...v1.2.1)

### English

- Fixed a rare ALAC decoding error that could distort or interrupt lossless playback at the same point in a song. Ringo also retains support for affected files encoded by older FFmpeg versions.
- Updated the playback engine to `amcore-hiro-go v1.3.4` and `player v1.2.0`. Search, library actions, editorial pages and animated artwork now use the shared Apple Music core.

### 简体中文

- 修复了少数无损歌曲每次播到同一位置时可能出现杂音或中断的问题，同时保留对旧版 FFmpeg 编码的相关 ALAC 文件的兼容性。
- 播放引擎升级至 `amcore-hiro-go v1.3.4` 和 `player v1.2.0`。搜索、资料库操作、编辑推荐页面和动态封面现由共享的 Apple Music 核心处理。

## [1.2.1-rc.1]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.2.0...v1.2.1-rc.1)

### English

Ringo 1.2.1-rc.1 upgrades the embedded Apple Music core to `amcore-hiro-go v1.3.0` and `amcore-hiro-go/player v1.2.0`, consolidating Apple Music protocol, library, browse, animated cover HLS, and transport logic onto the shared pure-Go engine (~1,240 lines deduplicated with zero behavior regressions).

#### Architecture & Core Engine (`amcore-hiro-go v1.3.0` / `player v1.2.0`)

- **Shared AMP API, Library & Browse stack**: Migrated Ringo's AMP JSON:API transport (`DoJSON`/`DoRaw`), storefront language resolution, user profile loading, batch motion artwork, library CRUD/ratings/pins/autoplay/removal safety guards (`ampapi/library`), and search/charts/Listen Now/editorial/rich detail pages (`ampapi/browse`) onto `amcore-hiro-go v1.3.0`.
- **Unified media, cover & playback glue**: Delegated in-process `amhelper` transport routing (`WrapTransport`), animated cover HLS master/byte-range downloading (`hls.FetchVideoMaster` / `DownloadVideoVariant`), animated WebP still-frame extraction (`amhelper.StillCover`), private blobstore cover parsing, catalog lyrics/station next-tracks, quality helpers (`playback.*`), and `player.StreamInfoFromPlayback` to `amcore-hiro-go`.

---

### 简体中文

Ringo 1.2.1-rc.1 将内置 Apple Music 纯 Go 核心引擎升级至 `amcore-hiro-go v1.3.0` 与 `amcore-hiro-go/player v1.2.0`，把 AMP API 协议底座、资料库操作、浏览与编辑页、动态封面 HLS 下载及传输胶水统一收口到共享核心（净减约 1,240 行重复代码，功能与体验保持一致）。

#### 核心引擎与架构收口（`amcore-hiro-go v1.3.0` / `player v1.2.0`）

- **共享 AMP API、资料库与浏览协议栈**：将 AMP 认证请求与 JSON:API 图谱解码、地区语言协商、账户资料、批量动态封面查询、资料库读写/评分/置顶/连续播放/删库防误删保护（`ampapi/library`）以及搜索/榜单/现在就听/Editorial 编排页与富详情页（`ampapi/browse`）统一切换至 `amcore-hiro-go v1.3.0`。
- **统一媒体、封面与播放桥接**：将进程内 `amhelper` 路由包装（`WrapTransport`）、动态封面 HLS 清单与 Byte-Range 分段下载（`hls.FetchVideoMaster` / `DownloadVideoVariant`）、动图 WebP 首帧提取（`amhelper.StillCover`）、私有 blobstore 封面名解析、目录歌词与电台下一曲、音质辅助常量及 `player.StreamInfoFromPlayback` 全部委派至共享核心。

## [1.2.0]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.1.0...v1.2.0)

### English

Ringo 1.2.0 focuses on **dramatically reducing background playback CPU, WindowServer compositing, context-switch, and GC overhead** across macOS, Windows, and Linux—cutting real-world macOS lossless background playback CPU by ~60% while keeping 100% pure-Go audio decoding.

#### Performance

- **Pause background animated artwork & track window occlusion**: Detach active animated cover `VideoPlayer`s as soon as the main window loses focus (including when macOS Stage Manager keeps the window live in its thumbnail strip or another app covers it), immediately pausing `VideoToolbox`/`CoreMedia` decoders and releasing them after `motionKeep`. Stop animated covers on minimize, tighten max concurrent animated cover players to 4, gate track-row equalizer animations on focus, and follow `WindowHidden()` occlusion for spectrum capture and the 1-second playback clock.
- **Compact Notch backing surface & throttled meters**: Shrink the collapsed macOS Notch window from `528×240` to a tight centered frame (`~334×50`, ~87% smaller Retina Metal backing store and `WindowServer` alpha-compositing area) after the close spring settles while expanding to full size before hover or greeting opens; pace collapsed compact equalizer bars at 15 fps and expanded/track-row bars at 24 fps, fix hidden `0×0` Notch activity wings animating on non-notch displays when `NotchVirtual` is off, and throttle closed-Notch pointer polling to 40 ms.
- **CoreAudio `AudioQueue` pacing & 1:1 stereo mixer fast path (`amcore-hiro-go/player v1.1.1`)**: Scale `LatencyPlayback` AudioQueue buffers to ~62.5 ms (~16 callbacks/sec across 44.1/48/96/192 kHz, eliminating `purego` callback signal-stack churn), reuse the write timeout timer, add smooth inter-write `Position()` interpolation, add a bit-exact 1:1 stereo mixer fast path, reduce spurious stream condvar wakeups, and stop starvation polling once downloads finish.
- **On-demand lazy spectrum FFT**: Replace eager per-chunk `complex128` FFT in the audio decode path with zero-allocation mono capture and lazy `At()` analysis using precomputed `float32` twiddles, gated off completely via `SetSpectrumActive(false)` when no visualizer is visible.
- **Zero-allocation pure-Go ALAC decoder (`amcore-hiro-go v1.2.3`)**: Replace the default ALAC decoder with `amcore-hiro-go/mp4`'s unrolled, zero-allocation pure-Go ALAC decoder (inlined Golomb-Rice, fast 24-bit extra-bit path, unrolled LPC orders 4/6/8) with safe escape-sample handling near packet boundaries.

---

### 简体中文

Ringo 1.2.0 聚焦**大幅降低后台播放无损音乐时的 CPU、WindowServer 合成、上下文切换与 GC 占用**：在保持 100% 纯 Go 解码的前提下，将 macOS 后台无损稳态 CPU 降低约 **60%**（实测从 16–24% 降至 ~7.8%），同时彻底消除台前调度与后台动态封面引发的 30%+ 尖峰。

#### 性能优化

- **后台/失焦/最小化停播动态封面并接入遮挡感知**：主窗失去焦点（含 macOS 台前调度将其收进左侧缩略图条或被其他应用遮挡）时立即卸载动态封面 `VideoPlayer` 暂停原生视频解码，超时自动释放 `VideoToolbox`/`CoreMedia` 管线与内存；同步在最小化时立即停播、将并发动态封面数上限收紧至 4、失焦时暂停列表行频谱条重绘，并接入 `WindowHidden()` 遮挡态以同步关闭后台频谱 FFT 与 1 秒时钟滴答。
- **刘海折叠态画布收窄与频谱降帧**：刘海收起动画结束后自动将窗口从 `528×240` 收窄为居中紧凑画布（约 `334×50`，Retina Metal 渲染面与 `WindowServer` 合成面积缩小约 87%，实测 `WindowServer` 占用同步下降约 43%），悬停展开或首次问候前瞬时恢复全尺寸且零偏移；折叠态迷你频谱降为 15 fps，展开态与曲目列表频谱限为 24 fps，修复外接非刘海显示器未开虚拟刘海时 `0×0` 不可见频谱柱空转的问题，收起态全局指针轮询节流至 40 ms。
- **macOS `AudioQueue` 回调降频与 1:1 混音快路径（`amcore-hiro-go/player v1.1.1`）**：`LatencyPlayback` 下按采样率动态放大至 ~62.5 ms 缓冲（44.1/48/96/192 kHz 统一约 16 次/秒回调，彻底消除高频 `purego` 回调信号栈开销），复用写超时 Timer、补齐写间平滑进度时钟，新增逐 bit 一致的 1:1 立体声混音快路径，减少解码唤醒空转，下载完成后自动退出饥饿轮询。
- **按需懒算频谱 FFT**：将解码路径中的全量 `complex128` FFT 改为零分配采集单声道样本、在 UI 读取时才用预计算 `float32` twiddle 表懒算并缓存；主窗与刘海均不可见时通过 `SetSpectrumActive(false)` 彻底跳过采集。
- **零分配纯 Go ALAC 解码器（`amcore-hiro-go v1.2.3`）**：以 `amcore-hiro-go/mp4` 的内联 Golomb-Rice、24-bit 字节快路径与展开 LPC（4/6/8 阶）零分配纯 Go 解码器接管默认 ALAC 解码，并完整处理包尾 escape 边界样本。

## [1.1.0]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.0.1...v1.1.0)

### English

Ringo 1.1.0 introduces **Apple Developer ID code signing and Apple notarization for macOS**, alongside upgrading the built-in pure-Go Apple Music engine to `amcore-hiro-go v1.2.0` for stronger sign-in reliability, multi-account pool resilience, and faster 2FA credential cleanup.

#### Highlights

- **Signed & notarized macOS releases**: Both Apple Silicon (`arm64`) and Intel (`amd64`) macOS `.dmg` installers and Ed25519-verified in-app update bundles are now signed with an Apple Developer ID certificate, notarized by Apple, and stapled—open directly out of the box without clearing quarantine flags or visiting Privacy & Security.
- **Engine upgrade (`amcore-hiro-go v1.2.0`)**: Incorporates first-login `AMD-Action::SP` challenge provisioning, `dt:66` Android identity with scoped Apple private Root CA trust (`gsa.apple.com` / `gsd.apple.com`), same-region multi-account pool load balancing and failover, priority-ordered `StoreGate` AIMD pacing, and QuickTime v1/v2 ALAC playback fixes.
- **Hardened 2FA login flow & account status**: Canceling or closing a pending 2FA sign-in (Back, Escape, Not Now, or closing Settings) immediately cancels the session and wipes the in-memory password; fatal 2FA failures reset cleanly to the sign-in step; added the **Account Restricted** subscription badge and localized mappings for regional availability, subscription status, account limit, and busy sign-in errors.
- **Docs & localization cleanup**: Updated README, privacy, Linux GTK 4.14+ dependency, and Simplified Chinese i18n strings.

---

### 简体中文

Ringo 1.1.0 正式启用 **macOS Apple Developer ID 代码签名与 Apple 公证**，并将内置纯 Go Apple Music 引擎升级至 `amcore-hiro-go v1.2.0`，全面提升首次登录成功率、多账号并发韧性与双重认证凭据清理安全性。

#### 重点更新

- **macOS 安装包与自动更新正式签名公证**：Apple Silicon（`arm64`）与 Intel（`amd64`）的 macOS `.dmg` 安装包及 Ed25519 应用内自动更新包均已通过 Apple Developer ID 签名、Apple 公证并装订票据，下载拖入「应用程序」即可直接打开，无需再绕过 Gatekeeper 或手动清除隔离属性。
- **内置引擎升级至 `amcore-hiro-go v1.2.0`**：接入首次登录 `AMD-Action::SP` 挑战置备、`dt:66` Android 设备身份与精准限定域名的 Apple 私有根证书信任（`gsa.apple.com` / `gsd.apple.com`）、同区多账号池负载均衡与故障转移、优先级 `StoreGate` AIMD 限流，以及 QuickTime v1/v2 ALAC 播放修复。
- **双重认证安全加固与账户状态完善**：在登录/设置页取消或关闭进行中的双重认证（返回、按 Esc、先逛逛或关闭设置窗口）时会立即中止会话并擦除内存中的密码；不可重试的 2FA 失败会自动重置验证码步骤；新增**账户受限（Account Restricted）**订阅标识，并补全地区不可用、订阅失效、账号上限与登录忙碌等错误的中英文提示。
- **文档与本地化整理**：同步更新中英文 README、隐私说明、Linux GTK 4.14+ 依赖说明及简体中文词条一致性。

## [1.0.1]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v1.0.0...v1.0.1)

### English

Patch release fixing native Apple ID sign-in TLS verification on Linux and Windows.

#### Fixes

- **Fix Linux & Windows Apple ID sign-in certificate error (`amcore-hiro-go v1.0.1`)**: Upgraded the in-process Apple Music engine to `github.com/SyngUp/amcore-hiro-go v1.0.1`, embedding Apple's official Root CAs (`Apple Root CA`, `G2`, `G3`) alongside the operating system trust store so first-time device provisioning against `gsa.apple.com` succeeds out of the box on Linux and Windows without weakening TLS verification.

---

### 简体中文

紧急补丁版本，修复 Linux 与 Windows 平台首次使用 Apple ID 登录时的 TLS 证书校验失败问题。

#### 修复

- **修复 Linux 与 Windows 首次 Apple ID 登录证书不被信任问题（`amcore-hiro-go v1.0.1`）**：升级内置纯 Go 协议引擎至 `github.com/SyngUp/amcore-hiro-go v1.0.1`，在保留系统信任库的同时内置 Apple 官方根证书（`Apple Root CA`、`G2`、`G3`），使 `gsa.apple.com` 设备注册在 Linux 与 Windows 上无需修改系统证书存储即可正常通过严格 TLS 校验。

## [1.0.0]

[English](#english) · [简体中文](#简体中文) · [Full Changelog](https://github.com/LYJW131/ringo/compare/v0.4.0...v1.0.0)

### English

Ringo 1.0.0 is a milestone release that replaces external `native-lite` runtimes, virtual machines, and remote wrapper daemons with a **100% pure-Go (`CGO_ENABLED=0`) in-process Apple Music engine** powered by [`SyngUp/amcore-hiro-go`](https://github.com/SyngUp/amcore-hiro-go) (originally derived from [Hiro](https://github.com/SyngUp/Hiro)). Every desktop build — macOS (`arm64` / `amd64`), Windows (`amd64` / `arm64`), and Linux (`amd64` / `arm64`) — now delivers native Apple ID sign-in, Hi-Res Lossless up to 24-bit/192 kHz ALAC, Dolby Atmos, and gapless direct audio output inside a single self-contained app with zero extra downloads.

> **Upgrade notes from `v0.4.x`:**
> - **Zero external wrapper or runtime downloads:** Legacy wrapper settings, runtime binaries, and VM guests are no longer required and obsolete `storage.json` keys are cleaned up automatically. Sign in directly with your Apple ID under **Settings → Account**.
> - **Full 6-platform release matrix:** Native `windows/arm64` and `linux/arm64` installers and signed updaters now ship alongside `darwin/arm64`, `darwin/amd64`, `windows/amd64`, and `linux/amd64`.

#### Highlights

- **100% pure-Go native Apple Music engine (`SyngUp/amcore-hiro-go v1.0.0` + `player/v1.0.0`)**: Native in-process device provisioning, ADI/OTP headers, SAP signing, Apple ID + 2FA login, FairPlay SPC v2 / CKC key acquisition, and hardware-accelerated AES-128-CBC decryption (`amd64` AES-NI/VAES, `arm64` ARMv8 Crypto, pure-Go fallback) with default-account-aware region selection.
- **Zero-port in-process streaming with ALAC click concealment**: Switched internal audio streaming to `amhelper.StartInProcess` (`http://amhelper.internal/...` over streaming `io.Pipe`, zero `127.0.0.1` loopback TCP port) with streaming ALAC damaged escape-frame concealment enabled by default and non-blocking single-flight playback lease keepalive.
- **Subscription status badges, authorized device manager & session recovery**: Account rows show live subscription status, the `⋯` menu opens an **Authorized Devices** subpage to inspect and unbind old device slots, Apple error `3058` navigates directly to device management, and expired sessions pre-fill your Apple ID for one-click re-login.
- **Dedicated AutoPlay section in Up Next**: Separated AutoPlay candidates into a dedicated Up Next section with immediate candidate fetch/clear, drag-to-promote into the manual queue, per-item removal/refill, and session persistence.
- **Unified AMP & Store pooling + MyGo `v1.0.0-beta.9` polish**: Ringo, `amcore.Manager`, and `playback.Resolver` share a single `ampapi.Client`, pooled Store client, and `RequestGate`; tightened prefetch windows, preserved live Home content on transient refresh errors, and removed obsolete `native-lite`/VM packaging scripts and legacy wrapper UI remnants.

---

### 简体中文

Ringo 1.0.0 是里程碑式的重磅版本：彻底告别外部 `native-lite` 运行时、虚拟机与远端 wrapper 服务，全面切换为基于 [`SyngUp/amcore-hiro-go`](https://github.com/SyngUp/amcore-hiro-go)（源实现来自 [Hiro](https://github.com/SyngUp/Hiro)）的 **100% 纯 Go（`CGO_ENABLED=0`）进程内原生 Apple Music 引擎**。全部 6 个桌面平台——macOS（`arm64` / `amd64`）、Windows（`amd64` / `arm64`）与 Linux（`amd64` / `arm64`）——现在仅凭单一安装包即可开箱即享原生 Apple ID 登录、至高 24-bit/192 kHz ALAC 高解析度无损、杜比全景声与原采样率直出播放，零外部依赖、零运行时下载。

> **从 `v0.4.x` 升级说明：**
> - **零外部 Wrapper 与运行时依赖**：不再需要下载 `native-lite` 运行时或配置外部 wrapper 服务，旧版遗留配置自动忽略清理；直接在 **设置 → 账号** 中用 Apple ID 登录即可畅享原生无损。
> - **全 6 平台完整覆盖**：在原有四平台基础上正式解锁原生 **`windows/arm64`** 与 **`linux/arm64`** 安装包及签名自动更新。

#### 重点更新

- **100% 纯 Go 进程内原生 Apple Music 引擎（`SyngUp/amcore-hiro-go v1.0.0` + `player/v1.0.0`）**：进程内原生实现设备注册、ADI/OTP、SAP 签名、Apple ID + 双重认证直登、FairPlay SPC v2 / CKC 密钥获取与硬件加速 AES-128-CBC 解密（`amd64` AES-NI/VAES、`arm64` ARMv8 Crypto、纯 Go 回退），地区路由优先匹配默认账号。
- **零端口进程内直通流播放与 ALAC 爆音掩蔽**：音频流内部切换为 `amhelper.StartInProcess`（基于流式 `io.Pipe`，不再占用本地 `127.0.0.1` 回环 TCP 端口），默认开启流式 ALAC 受损逃逸帧掩蔽，并接入无阻塞单飞播放租约保活。
- **订阅状态徽章、已授权设备槽位管理与会话自愈**：账号行实时展示订阅状态，点击 `⋯` 菜单可进入 **已授权设备** 子页查看并解绑旧设备槽位，遇 Apple `3058` 设备上限错误直达设备管理页，会话过期自动预填 Apple ID 一键重登。
- **待播清单独立自动播放分区**：将自动播放候选曲目从手动队列中独立分区展示，支持即时拉取/清空、拖拽提升至手动队列、单曲移除自动补位与会话持久化。
- **统一连接池与 MyGo `v1.0.0-beta.9` 体验打磨**：Ringo、`amcore.Manager` 与 `playback.Resolver` 共享单一 `ampapi.Client`、Store 连接池与 `RequestGate`；优化预取窗口、保留主页瞬时刷新失败时的既有内容，并彻底清理旧版 `native-lite`/VM 打包脚本与残留 wrapper 界面文案。

## [0.4.0]

### Changed

- Migrated Ringo from `github.com/egoist/mygo v0.11.1` to `v1.0.0-beta.2` (`go 1.27.3`; Linux requires GTK ≥ 4.14), moving the desktop UI, animations, virtualized lists, Now Playing, lyrics, stage styles, and settings onto MyGo 1.0's reactive signal and element model.
- Synced `amcore-go` modules to `v0.2.1` (`playback v0.1.1`, `player v0.1.2`, `wrapperhost v0.3.2`).
- Added `go tool mygo vet .` to the CI verification suite.

### Fixed

- Kept animated covers alive across periodic sweeps and capacity checks while visible in reactive views, and prevented passive Account settings refreshes from looping while a refresh is already in flight.
- Synced the playback scrubber's slider value with the live playhead position so keyboard arrow seeking always steps from the current playback time.
- Preserved Now Playing cover slide transitions across track changes, kept browse lists mounted in place across pagination, and prevented programmatic lyric scrolling from triggering manual browsing or scrollbar flashes.

## [0.3.11]

### Changed

- Upgraded `amcore-go/wrapperhost` to `v0.3.1`.
- Updated the on-demand `AMDL-Web/native-lite` runtime pin to `runtime-328e072ab371` across macOS (arm64), Windows (x64), and Linux (x64).

### Fixed

- Fixed Windows DRM `adamId` 64-bit handling and SysV LP64 guest ABI in the built-in `native-lite` runtime (`runtime-328e072ab371`).
- Fixed TLS fallback when host libcurl on macOS/Linux returns `CURLE_NOT_BUILT_IN` and added periodic Linux RSS/thread stats reporting for supervisor recycle in the built-in `native-lite` runtime.

## [0.3.10]

### Fixed

- Kept Apple Music library views, detail headers, and sidebar playlists synchronized immediately after edits (adding or removing albums, songs, and playlists, creating/editing/deleting playlists, adding/removing/reordering playlist tracks, and toggling favorites or library membership), eliminating stale UI state during Apple Music's eventual-consistency window.
- Fixed removing a freshly added catalog album or playlist before Apple Music finishes propagating its library record, and avoided re-showing recently deleted library items across subsequent refreshes.
- Kept newly created playlists selectable from the sidebar and track action menus right away, updated open library/detail pages reactively without losing scroll or playback context, and cleared stale prefetched pages on library mutations.

## [0.3.9]

### Changed

- Migrated animated cover playback from `amcore-go/motionvideo` (embedded H.264 WebAssembly) to MyGo's native `ui/video` system media engine (AVFoundation on macOS, Media Foundation on Windows, GStreamer on Linux) backed by `amcore-go/hls` and an on-disk cache with immediate post-write LRU trimming.
- Kept Ringo's plain one-way fade-in transition without scaling or blur (extended slightly to 480ms), `InView()` two-frame debounce, and `prime` slot preemption while stopping active animated-cover players when the main window hides and closing cleanly on quit.

## [0.3.8]

### Changed

- Upgraded `amcore-go` to `v0.2.0` and `amcore-go/wrapperhost` to `v0.3.0`, enabling the verified AES-128-CBC fast path, zero-allocation MP4 streaming, compact `/key` negotiation, and per-instance key-epoch tracking.
- Updated the on-demand `AMDL-Web/native-lite` runtime pin to `runtime-02fec7928808` across macOS (arm64), Windows (x64), and Linux (x64).
- Upgraded `github.com/egoist/mygo` to `v0.11.1`.

### Fixed

- Enforced TLS certificate verification with TLS 1.3 fallback and fixed m3u8/FairPlay resource leaks in the updated built-in `native-lite` runtime.

## [0.3.7]

### Fixed

- Automatically tuck the macOS notch live activity wings back into the camera housing after 15 seconds of pause (and on restored paused sessions), while preserving hover-to-expand and immediately re-expanding when playback resumes.

## [0.3.6]

### Fixed

- Unified private and uploaded Apple Music blobstore covers under stable `ringo-cover://<uuid>` references (fixing leaked raw presigned links on library songs and music videos), with in-process decoding/downscaling (JPEG, PNG, GIF, and static/animated WebP) isolated from `amhelper` and `wrapperhost`.
- Upgraded the artwork cache with priority scheduling for Now Playing, the player bar, and the notch, off-screen stale queue dropping, exponential backoff retries (instead of permanent failure lockouts), same-cover backdrop reuse and cross-size fallback, neighbor track cover prefetching, and a persistent on-disk CDN cover cache.
- Kept a stable 44×44 cover placeholder in Now Playing's Stage bar while artwork loads.

## [0.3.5]

### Changed

- Upgraded `amcore-go/wrapperhost` to `v0.2.0` and updated the on-demand `AMDL-Web/native-lite` runtime pin to `runtime-3320bd6aa8a7` using the unified CLI protocol v2 across macOS (arm64), Windows (x64), and Linux (x64).

### Fixed

- Added background periodic token refresh and memory/crash fixes across macOS, Linux, and Windows, including avoiding `SIGABRT` on invalid CKC inputs and reducing `/status` P95 latency under concurrency on macOS.
- Hardened seamless upgrades from legacy v1 installs (`v0.3.3` bundled runtimes and `v0.3.4` cached `runtime-ea6afb51cae5`) so stale v1 binaries are never mirrored, pre-warmed, or accepted as ready, automatically downloading the pinned v2 runtime and pruning obsolete runtime directories and legacy mirror caches.

## [0.3.4]

### Changed

- Slimmed down installers across macOS, Windows and Linux by removing the bundled ~30 MB `native-runtime` from release archives and downloading the pinned `AMDL-Web/native-lite` runtime (`runtime-ea6afb51cae5`) on demand with HTTP Range resume and SHA-256 verification when using built-in Apple ID sign-in or playback.
- Users on Web sign-in, Manual Token, or Remote Wrapper modes now require zero extra runtime downloads, and cached runtimes in the user data directory persist across app updates.

## [0.3.3]

### Fixed

- Fixed a Windows startup crash (`0xc000001d` in `libdispatch` TLS cleanup) introduced in yanked `v0.3.2` by updating the bundled `native-runtime` to `runtime-ea6afb51cae5` (retaining the zero-handle-leak and flat-RSS fix).

### Changed

- Release builds now pin an explicit, real-machine-verified `AMDL-Web/native-lite` release tag instead of dynamically pulling `latest`.

## [0.3.2]

### Fixed

- Updated the bundled Windows `native-runtime` to eliminate the per-request OS thread handle and RSS leak during long lossless playback sessions.

### Changed

- Release builds now pull verified prebuilt `native-runtime` archives from `AMDL-Web/native-lite` Releases instead of compiling from source on every release.

## [0.3.1]

### Added

- Signed in-app auto-updates across Windows, Linux (`install.sh` / user-writable `.tar.gz`), and macOS via Ed25519-verified GitHub Releases manifests and bsdiff delta patches, plus one-line `install.ps1` and `install.sh` installers.
- Read-only update check fallback for package-manager installations (such as Linux `.deb` / `.rpm` in `/opt`): checks for new releases and offers a direct link to GitHub Releases in Settings and update dialogs.

### Fixed

- On Windows, mirrors the bundled `native-runtime/` into the user data directory before starting `native-lite-server.exe` so active lossless playback never blocks in-place self-updates.

## [0.3.0]

### Added

- Built-in native lossless wrapper on macOS (arm64), Windows (x64) and Linux (x64): sign in directly with Apple ID, password and 2FA inside Ringo without running an external wrapper server or VM.
- Multi-account switching with the built-in wrapper, isolating each account's local session and cleaning it up on sign-out.
- Playback, stream resolution, listening activity reporting and wrapper management now run on the shared `amcore-go` core.

### Changed

- Full-width centered sign-in mode selector and a cleaner onboarding header.
- Faster lossless startup and playback on Windows by pre-warming the local wrapper and reusing a shared HTTP/2 WinHTTP session.

### Fixed

- Private playlist covers now appear live in the sidebar, Pinned and open pages as soon as they finish downloading after sign-in.
- Library albums now inherit artwork colors, moving covers, editorial notes, record label links, copyright and catalog metadata from their matching catalog album.
- Removed the extra `wrapper-manager` sidecar so local sign-in and account removal no longer hit `already login` errors.

## [0.2.3]

### Fixed

- A playlist of your own shows its cover in Home's Recently Played, where it showed an empty one.

## [0.2.2]

### Added

- Pinned, at the top of the sidebar's library: what you pinned in Apple Music, each opening its page, or a song its album. Pin and unpin songs, albums, playlists and artists of your library from their menus, and drag the pins to another order.
- Vinyl, a fourth style of the stage's lyrics: a record turns at its edge, the lines are spokes of a wheel around it, and each word lights up as it is sung.
- Covers that move play wherever they show large: at the head of a page, on a large card, and in Now Playing.
- The audio output opens at each song's own sample rate, so Hi-Res Lossless reaches the system as it is rather than at 48 kHz. On macOS it sets the output device to that rate too, and puts it back; Match Sample Rate, in the Playback settings, leaves the device as it is.

### Changed

- On macOS, a pause is silent at once, and playing again is heard at once, where both waited for what the device held ahead.
- Add to Library on an album's page narrows into its star, and widens back when the album is deleted from the library.

### Fixed

- Lyrics keep time on Bluetooth headphones, counting what the device itself holds before it plays.
- The output follows the Mac's output device as it changes, setting the new one to the music's rate.
- A device that won't run at a song's rate plays it at 48 kHz instead of not at all, on Windows and Linux.
- An album's page says it's in the library once all its songs are, and no longer once none is.

## [0.2.1]

### Added

- Increase Volume and Decrease Volume in the Controls menu, on Command and the up and down arrows as in Music.
- The buttons that are an icon alone say what they do in a tip once the pointer rests on them: shuffle, repeat, lyrics, the queue and the volume in the player bar, back and forward, a list's sort options, a new playlist, a song's star and its menu.

### Changed

- What the editors say of an album or a playlist ends its third line in More, which the line fades out under, rather than keeping a line of its own.
- A page with nothing to show says so in one way, in the middle of it: an empty list, a search without results, a page that didn't load, with Try Again beside what may put it right.
- Home greets a listener who isn't signed in with Ringo's mark, and says what signing in brings.

### Fixed

- An account without a picture shows where it is, or a figure, at the foot of the sidebar, rather than an empty circle.
- In the light appearance, a cover that is light already, such as a yellow one, tints its page a pastel rather than its own color at full strength.

## [0.2.0]

### Added

- How a line of lyrics is said, under it as Music sets it, or its translation: chosen from Now Playing or in the settings.
- Up Next: drag a song to where it should play, take one out from its menu, and clear what's up next with a button under the queue. AutoPlay is a slip of glass under it.
- A cover's music loads while the pointer rests on it, and its play button spins until the song starts.
- What plays can be sent to an OpenTelemetry collector of your own: set an OTLP endpoint and headers under Advanced, and each start, pause, end and jump goes there as a log event over OTLP/HTTP, as Apple hears of it.

### Changed

- AutoPlay starts off, and is turned on from the queue or the settings; settings already saved keep what they say.
- Now Playing's controls sit on one grid, some of them on glass, and its badge of how a song sounds is lettered faintly in gold.
- The lyrics fade out toward the top and the foot of their pane, and a song's first lines are sung where the rest are.

### Fixed

- A song in Traditional Chinese shows once, in Simplified for a listener who reads it, rather than every line twice.
- The line sung comes back into place as the lyrics' pane changes height.

## [0.1.0]

The first version: Apple Music in a desktop app of its own, drawn by MyGo's native UI, for macOS, Windows and Linux.

### Added

- Home, New and Radio as Apple Music lays them out: heroes, shelves of covers, songs in columns, bricks, what's on the air, each with its See All.
- Search that opens on Apple Music's categories, and finds top results, artists, albums, songs, playlists, stations and videos on one page.
- The library by Recently Added, headed by when things were added, Artists, Albums, Songs, Made for You and All Playlists; Albums and Songs sort by title or by when they were added, keep to favorites and can be searched, and what comes next is fetched ahead of the scrolling. Songs you uploaded to your library play.
- Pages for albums, artists and playlists with what Apple Music shows on them: editors' notes, the cover's colors, how an album sounds at its best, the songs most played, and what else to hear; an album's record label and its page, Show Complete Album under one the library has only some of, and an artist's page headed as Music on the Mac heads it.
- Animated Art: the covers Apple Music has moving play without sound at the head of album, playlist and artist pages and on Home's tall cards, decoded by the Mac's own video decoder there, and elsewhere by FFmpeg's H.264 decoder compiled to WebAssembly.
- Whole songs as 256 kbps AAC, and through a wrapper as ALAC: Lossless up to 24-bit/48 kHz, or Hi-Res Lossless up to 24-bit/192 kHz; as High Efficiency's 64 kbps HE-AAC, decoded by FFmpeg's AAC decoder compiled to WebAssembly; and, with Dolby Atmos set to Headphones or Speakers, a song's Dolby Atmos version as Apple's binaural rendering of it or Dolby's stereo downmix, with the Dolby Atmos badge as it plays.
- Sound Check, by the loudness Apple measures of each song, and of its album when the album plays in order.
- Lyrics that follow the song word by word: the line sung sharp and the others softened with distance, a wave down the lines as one gives way to the next, light sweeping through each word, a duet's singers on two sides, backing vocals smaller, dots breathing through an interlude; translations where Apple Music has them, and lyrics without timing to read.
- Play Next and Play Last, adding to the library and taking out of it, Favorite once a thing is in the library, as in Apple Music, adding to playlists, renaming and deleting your own playlists and taking songs out of them or moving them up and down, and AutoPlay once the queue runs out.
- Signing in on Apple's own page, with a media-user-token, or as an account a wrapper holds; several accounts, switched between with a click.
- Listening history reported as Apple's web player reports it, which Recently Played follows; it can be turned off.
- English and Simplified Chinese, in Apple Music's own words.

[0.2.1]: https://github.com/LYJW131/ringo/releases/tag/v0.2.1
[0.2.0]: https://github.com/LYJW131/ringo/releases/tag/v0.2.0
[0.1.0]: https://github.com/LYJW131/ringo/releases/tag/v0.1.0
