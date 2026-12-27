# Agent 命令行入口

入口是同一个 `VideoToMarkdown.exe --cli ...`，不会打开新的主界面或控制台窗口，也不在图形界面展示命令行控件。返回一个 UTF-8 JSON 对象：`version: 1`、`ok: true/false`，成功退出码 0，失败退出码 1；失败包含 `code`、`error`。agent 应通过子进程捕获 stdout，避免依赖 Windows 图形程序的终端等待行为。

```python
import json, subprocess
exe = r"C:\Apps\QwenSubtitle\VideoToMarkdown.exe"
result = subprocess.run([exe, "--cli", "models"], capture_output=True,
                        text=True, encoding="utf-8", timeout=30)
response = json.loads(result.stdout)
```

Python 仅是 agent 的调用示例，软件运行无需 Python。

## 无需打开界面的命令

```text
VideoToMarkdown.exe --cli help
VideoToMarkdown.exe --cli models
VideoToMarkdown.exe --cli devices
VideoToMarkdown.exe --cli transcribe "E:\视频\第一课.mp4" --model 0.6B --backend gpu --format both
VideoToMarkdown.exe --cli batch "E:\视频" --model 1.7B --backend auto --format md
```

- `models` 返回完整模型目录、模型 ID、当前设置。`devices` 返回实际 Vulkan 设备和 CPU 能力；DXGI 列表只是硬件清单。
- `transcribe` 处理一个音视频；`batch` 按文件名自然顺序处理文件夹当前层所有视频，复用同一模型，不播放视频。输出写入本便携目录的 `exports`。
- `--model` 可用 `0.6B`、`1.7B`、`deepseek` / `deepseek-asr`，或 `models` 返回的完整 ID。未指定时沿用便携设置，默认 1.7B。使用 `deepseek-asr` 时读取便携目录 `settings.json` 中的 `deepseekApiKey` 或 `DEEPSEEK_API_KEY` 环境变量（`--cli models` 会自动脱敏展示）。
- `--backend auto|gpu|cpu` 与模型规格独立。自动优先 Vulkan，GPU 初始化失败时明确返回 CPU 回退原因；强制 GPU 失败则报错。CPU 模式关闭文本模型、音频编码器和 KV 的 GPU 卸载。
- `--format md|srt|both`，默认 both。无语音时成功返回说明，不制造空字幕文件。
- `--max-seconds N` 可限制处理每个文件开头的秒数，适合 agent 先验证一小段。
- 返回文件路径、段落数、实际推理设备、模型装载及总耗时。相对输入路径相对于调用方工作目录解析。

## 控制已打开的软件

这些命令需要本便携目录中已有运行实例。默认选最近启动的实例，可附加 `--instance PID` 明确指定。先用 `instances` 查询。

| 命令 | 含义 |
| --- | --- |
| `instances` | 列出运行实例，不返回内部通信令牌 |
| `downloads` / `download qwen06` / `cancel-download` | 查询下载中心、提交后台下载、取消下载；需要运行实例，ID 从 downloads 读取 |
| `status` | 返回阶段、播放进度、实际设备、模型、字幕数量等 |
| `transcript --limit 200` | 返回最近 200 段，limit 范围 1～10000 |
| `open "FILE"` | 保存当前已有逐字稿并打开本地视频 |
| `play` / `pause` / `seek 60.5` | 明确播放、暂停、跳到指定秒数 |
| `unload` | 保存已有逐字稿、停止任务、卸载视频 |
| `export md` / `export srt` / `export both` | 导出当前已有内容，保留同名旧文件 |
| `model qwen3-asr-0.6b-gpu --backend gpu` | 异步切换模型和设备；使用 models 返回的 ID |
| `subtitles start` / `subtitles stop` | 开始/结束系统声音字幕 |
| `overlay show` / `overlay hide` | 显示/隐藏系统字幕窗，隐藏不结束识别 |
| `overlay font 32` | 字号，范围 16～56 |
| `overlay bounds 200 800 900 180` | 屏幕像素坐标 X Y WIDTH HEIGHT |
| `layout overlay` / `layout separate` | 画面内透明字幕 / 独立字幕区 |
| `fullscreen enter` / `fullscreen exit` | 进入/退出播放器全屏 |
| `batch-ui "FOLDER"` | 在界面内逐个播放视频并自动保存 MD |
| `close` | 保存当前已识别内容并关闭软件 |

模型切换要求暂停播放、结束系统采集和转写；忙碌时返回 `busy`。装载是异步过程，成功提交命令不等于已装载，应继续查询 `status`，观察 `phase` 与 `status`。切换模型不会自动恢复已暂停的播放。

通信优先使用仅限当前 Windows 用户和 SYSTEM 的本机命名管道，拒绝远程连接；受限 agent 无法访问管道时，自动使用本便携目录 `.runtime/agents` 中带会话令牌的文件请求/响应。该目录中的令牌应留在本机。普通请求处理后会清理请求和响应文件。超时不代表命令一定没有执行，先查询状态，再决定是否重试，尤其是导出和关闭。

命令行协议不依赖屏幕坐标、截图识别、浏览器远程调试端口或系统服务。ASR 仍需要本机原生推理组件；运行在限制子进程或本机回环网络的沙箱中时，需要该环境允许这些本机操作。
