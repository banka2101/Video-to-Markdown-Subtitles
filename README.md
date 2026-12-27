# 课听 · 视频转 Markdown 与中文字幕

[English](README.en.md) · 简体中文

一款面向中文视频的 Windows 便携字幕工具。拥有实时字幕和将视频语音导出为 Markdown 的两项功能。例如看 B 站期末冲刺课或公开课时，可以把整节课转成带时间戳的 Markdown，再交给你的 AI Agent 进行讲解。支持本地离线 ASR 模型与按量计费的 **DeepSeek 云端 ASR**（免下载大模型、不占本地 GPU/CPU，适合轻薄笔记本），附带自定义热词功能和 CLI 命令行模式，可供 Agent 调用软件。

![课听主界面](docs/images/home.png)

## 从视频到学习文档

1. 从本项目的发行版下载 Windows x64 便携 ZIP，解压整个目录，双击首层的 `VideoToMarkdown.exe`。点击「模型」可在「界面语言 / Language」中切换 English。
2. 打开「模型」，可直接选择内置的 **DeepSeek ASR（云端按量计费）** 并填入 API Key（无需下载本地权重，不占本机算力），或从魔搭下载本地离线模型（默认推荐 Qwen3-ASR 1.7B；仅用 CPU 时建议从 0.6B 开始）。
3. 打开一个视频，点「极速转写」。完成后，点「打开输出文件夹」取出 MD。要整理一套课，点「文件夹所有视频 → MD」，每个视频会生成独立文档。

![极速转写进度](docs/images/fast.png)

把 MD 交给 AI Agent 时，可以这样问：“按时间戳找出老师第一次讲这个定理的位置。先解释它的适用条件，再给我一个反例，最后用一道题检查我是否理解。”数学符号和专有名词可能有识别误差，时间戳方便回看原视频核对。

![导出的 Markdown 逐字稿](docs/images/markdown.png)

## 边看边读

内置播放器支持全屏、固定两行字幕、字号和上下位置调节，以及逐字稿定位。全屏下空格播放或暂停，左右方向键后退或前进 10 秒。右键菜单提供旋转、缩放填充、属性和五段音频均衡器，点击菜单外部只收起菜单。点击段落可以回到对应位置，也可以单独导出 SRT。

![播放器与右侧逐字稿](docs/images/player.png)

播放网页或其他播放器中的视频时，点「系统声音」。透明悬浮窗显示两行字幕，停顿时保留原文，新文字换到第三行时才移出最旧的一行。鼠标悬停可调字号、移动和关闭。识别针对默认输出设备的混合声音。

![其他播放器上的悬浮字幕](docs/images/overlay.png)

截图中的数学讲解视频来自抖音「一数」，用于展示字幕效果；视频版权归原作者所有。

## 模型与设备

| 模型 | CPU | Vulkan GPU | 说明 |
| --- | --- | --- | --- |
| DeepSeek ASR（内置云端） | 免本地算力 | 免本地算力 | 按音频秒数计费，自动识别 21 种语言，支持并发极速转写与低延迟系统实时字幕 |
| Qwen3-ASR 0.6B / 1.7B | 支持 | 支持 | 本地离线，支持自定义热词 |
| OpenAI Whisper Tiny / large-v3-turbo | 支持 | 当前适配器使用 CPU | 本地离线 |
| Google Gemma 4 E2B 音频模型 | 支持 | 支持 | 本地离线 |
| SenseVoice Small INT8 | 支持 | 当前使用 CPU | 本地离线 |


「自动检测」优先使用可用的 Vulkan GPU，也可以手动指定 CPU 或 GPU。模型文件与推理设备独立选择。

![模型与推理设备选择](docs/images/device.png)

## 便携设计

界面采用 **Google Material Design 3** 设计语言，按钮、选择器、对话框和进度滑块使用 Google Material Web 组件。界面资源嵌入 EXE，通过系统 WebView2 加载。无需另装 .NET、Python、Ollama 或 CUDA。

权重放在 EXE 同级的 `models/`，原生组件在 `runtime/`，文档在 `exports/`，应用缓存和设置也在便携目录内。保留需要的导出稿后，退出程序、删除整个文件夹即可卸载。Windows 和显卡驱动自行管理的系统记录及缓存由系统控制。

参见 [模型说明](MODELS.md) 和 [Agent 命令行入口](AGENT_CLI.md)。

## 许可

课听自有代码以 [MIT 许可证](LICENSE) 发布。随包组件、字体和模型各自遵循上游许可。示例视频未随软件分发。

## 组件来源

- [Qwen3-ASR](https://github.com/QwenLM/Qwen3-ASR)和[魔搭 ONNX 转换版](https://modelscope.cn/models/zengshuishui/Qwen3-ASR-onnx)
- [魔搭 GGUF 1.7B](https://modelscope.cn/models/ggml-org/Qwen3-ASR-1.7B-GGUF)和[llama.cpp b13002 Vulkan Windows 原生包](https://github.com/ggml-org/llama.cpp/releases/tag/b13002)
- [sherpa-onnx v2.0.3](https://github.com/k2-fsa/sherpa-onnx/tree/v2.0.3)及[Windows 原生包](https://www.nuget.org/packages/org.k2fsa.sherpa.onnx.runtime.win-x64/2.0.3)
- [mpv 源码](https://github.com/mpv-player/mpv/tree/6a98198312)及[LGPL Windows 构建](https://github.com/zhongfly/mpv-winbuild/releases/tag/2026-11-30-6a98198312)
- [FFmpeg 源码](https://github.com/FFmpeg/FFmpeg/tree/2c28a8c9a)及[Windows 构建](https://github.com/shinchiro/mpv-winbuild-cmake/releases/tag/20261204)
- [Material 3 Expressive](https://m3.material.io/)
- [Google Material Web 2.4.1](https://github.com/material-components/material-web/releases/tag/v2.4.1)

## 前端构建

源码包仅包含 Go 源码、离线界面资产、图标资源及构建脚本。Windows x64、Go 1.23+ 下运行 `build.ps1 -RuntimeDir "已解压的便携包\runtime"`；EXE 输出到 `dist/portable` 第一层。构建无需模型，首次使用时由下载中心安装。`package_release.py` 生成源码 ZIP、无模型便携 ZIP 和 SHA256 清单；`.build`、`smoke`、`exports`、设置、日志和模型均不进入源码包。上传时源码进入 Git 仓库，便携 ZIP 作为发行附件。

`web/components.js` 导入 Google Material Web 按钮和选择器，`web/material.bundle.js` 是 esbuild 生成的离线包。修改 HTML、CSS 或应用脚本时直接重新构建 Go 程序。升级组件时，用 esbuild 把组件入口与 Material Web 及其依赖重新打包为浏览器 ESM。`make_icon.py` 从应用标志生成 ICO 与 AMD64 COFF 图标资源，构建产物不依赖 Python。


## 自定义热词

点击首页「热词」，勾选微积分、线性代数、图形学词表，可同时启用多份。每份词表旁提供编辑和删除，删除后不会在重启时恢复。点击「新建词表」编辑，或「导入 TXT」复制外部词表到便携目录。所有词表位于 EXE 同级的 hotwords 文件夹。

格式为 UTF-8 TXT，每行一个词，空行及 # 注释忽略。MD 或 JSON 需先整理成 TXT。勾选状态存于 settings.json，无需修改模型文件。启用词表合并去重，上限 128 个词、1600 字符，建议只勾选当前视频相关的领域。

当前仅 Qwen3-ASR GGUF 适配器将词汇作为识别上下文，CPU 和 GPU 均支持。下一段识别起生效，已生成的字幕须重新转写。热词帮助模型辨认术语，仍可能识别错误。其他适配器在界面中明确提示当前不支持。
