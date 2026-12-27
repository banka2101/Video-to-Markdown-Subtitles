# 添加模型

软件内置 **DeepSeek 云端 ASR（`deepseek-asr`）**，无需下载本地权重；如需离线运行，可在 `models` 内为每个本地模型创建一个子目录，在软件「模型 → 重新扫描」后选择。界面显示该模型的完整目录。文件齐全才会出现在列表中；装载时仍会验证引擎是否兼容。

## 云端内置：DeepSeek ASR（按量计费，免本地 GPU/CPU）

在「模型」弹窗选择 **DeepSeek ASR · 云端按量计费**，填写 API Key 后即可使用，无需在 `models/` 放置任何文件。API Key 仅保存在便携目录的 `settings.json` 中（也支持 `DEEPSEEK_API_KEY` 环境变量）。

- 接口：`POST https://api.deepseek.com/v1/tools/asr`（16-bit PCM WAV，自动识别中英日韩等 21 种语言）。
- 播放本地视频时自动并发预取后续分段；极速转写与批量转写启用 6 路并发 HTTP/2 请求。
- 系统声音实时字幕提供三种模式：**均衡跟字**（默认推荐，4.2–5.5s 语义整句切分 + 450→550ms 即时并发出字，无双帧滞后，兼顾跟字手感与整句准确率）、**极速跟字**（320ms 步进，最贴近本地节奏）、**整句省费**（1× 费用，停顿整句出字）。

## 推荐：Qwen3-ASR GGUF

每个子目录放一份主权重和一份配套音频编码器：

```text
models/
  qwen3-asr-0.6b-gpu/
    Qwen3-ASR-0.6B-Q8_0.gguf
    mmproj-Qwen3-ASR-0.6B-BF16.gguf
  qwen3-asr-gpu/
    Qwen3-ASR-1.7B-Q8_0.gguf
    mmproj-Qwen3-ASR-1.7B-BF16.gguf
```

两种规格都可选择自动、GPU 或 CPU，文件夹名中的 `gpu` 只是保留已有目录的兼容名称，不限制设备。一个目录只能有一份主 GGUF 和一份以 `mmproj` 开头的 GGUF；多份量化版本请分目录放，防止选错配套文件。0.6B 主权重约 805 MB，音频编码器约 379 MB；1.7B 主权重约 2.17 GB，音频编码器约 642 MB。默认保留 1.7B。

来源：[魔搭 0.6B](https://modelscope.cn/models/ggml-org/Qwen3-ASR-0.6B-GGUF)、[魔搭 1.7B](https://modelscope.cn/models/ggml-org/Qwen3-ASR-1.7B-GGUF)。`Prepare-Model.ps1 -Model 0.6B` 或 `-Model 1.7B` 可下载并校验已知版本。

## 兼容已有 Sherpa Qwen3-ASR ONNX

单独一个子目录需要：`conv_frontend.onnx`、`encoder.int8.onnx`、`decoder.int8.onnx` 和 `tokenizer` 下的 `vocab.json`、`merges.txt`、`tokenizer_config.json`。此适配器使用 CPU。标准规格如果同时有完整 GGUF，会优先显示共用 CPU/GPU 的 GGUF，避免列表中重复规格。

现有适配器包括 Qwen3-ASR、Whisper ONNX 与 Gemma 4 E2B/E4B 音频。普通语言/视觉模型、FunASR 及不配套的音频编码器不能通过改名接入。自定义子目录名会作为列表名称。请勿仅凭文件名判断参数量或量化精度，使用权重发布页和模型信息核实。

## Whisper ONNX（CPU）

放入一个完整的 encoder.int8.onnx、decoder.int8.onnx、tokens.txt 配套组，文件名可带同一前缀，例如 tiny-encoder.int8.onnx、tiny-decoder.int8.onnx、tiny-tokens.txt。Tiny 和 Turbo 均已实测；Turbo/v3 使用 128 维音频特征，Tiny 使用 80 维。短片段补足 Whisper 所需音频窗口，中文转写固定使用 zh/transcribe。当前适配器只支持 CPU，强制 GPU 会明确报错。Tiny 适合兼容验证，不推荐中文高精度转写。

## Gemma 4 音频（CPU / Vulkan GPU）

使用 gemma-4-e2b 子目录，放入 gemma-4-E2B-it-Q4_0.gguf 和 mmproj-gemma-4-E2B-it-Q8_0.gguf。下载中心提供已验证的这组约 3.40 GB 权重。该模型通过音频对话模板执行原文转写，并关闭思考输出；Gemma 3、仅支持视觉的版本或缺少音频编码器的 GGUF 不等于可用的 ASR 模型。

## 新增模型验证

2026-12-06，以同一段 20 秒中文数学视频试跑，使用本机 Ryzen 7 7735H。单个样例仅用于验证接入与导出，未计算语料级 CER。

| 模型 | 实测后端 | 模型加载加转写 | 结果 |
| --- | --- | --- | --- |
| SenseVoice Small INT8 | Sherpa ONNX CPU | 约 2.6 秒 | 两段 MD/SRT 导出成功，存在题号写法误差 |

SenseVoice 使用 `models/sensevoice-small/model.int8.onnx` 与 `tokens.txt`，从 Hugging Face 的 hf-mirror 镜像下载并验证固定 SHA256。识别适配复用已有 Sherpa 组件。测试权重在验证后删除，当前自用 Qwen 权重保留。

[SenseVoice 上游项目](https://github.com/FunAudioLLM/SenseVoice)
