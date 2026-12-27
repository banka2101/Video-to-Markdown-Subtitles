# Keting · Video to Markdown and Live Subtitles

English · [简体中文](README.md)

Keting is a portable Windows x64 app for turning Chinese video audio into timestamped Markdown and displaying live captions over other applications. Use it with a recorded lecture, a public course, or a Bilibili exam review. A transcript lets you ask an AI tutor about a particular argument or exercise and jump back to the original explanation without replaying the whole lecture at double speed. Powered by local offline ASR models as well as built-in pay-as-you-go **DeepSeek Cloud ASR** (zero local model downloads or GPU/CPU inference needed), featuring custom hotwords and an Agent CLI mode.

![Keting home screen](docs/images/home.png)

## Quick start

1. Download the Windows portable ZIP from [GitHub Releases](https://github.com/banka2101/Video-to-Markdown-Subtitles/releases/latest) or [Gitee Releases](https://gitee.com/banka2101/Video-to-Markdown-Subtitles/releases). On Gitee, extract **both A and B** into the same folder.
2. Run **VideoToMarkdown.exe** from the extracted folder. To switch the interface to English, click **模型** at the top, then select **English** under **界面语言 / Language**. Your choice is saved in the portable folder.
3. In **Models**, either select built-in **DeepSeek ASR (Cloud)** and save your API key (no local model download or GPU/CPU inference required — ideal for laptops), or download a local offline model from ModelScope (Qwen3-ASR 1.7B on GPU, or 0.6B on CPU).
4. Choose **Open video → Fast transcription**. When it finishes, choose **Open output folder** to find your Markdown document. **Folder to Markdown** processes each supported video directly inside a folder and saves a separate document for each one.

![Transcription progress and stop control](docs/images/fast.png)

A useful prompt for an AI tutor is *“Find the timestamp where the lecturer introduces this theorem. Explain its assumptions, give me a counterexample, then ask me one question to test my understanding.”* Check equations, names and specialist terms against the recording.

![A timestamped Markdown transcript](docs/images/markdown.png)

## Watch with captions

In fullscreen, Space toggles playback and Left/Right seek backward/forward 10 seconds. The context menu includes rotation, zoom to fill, properties and a five-band audio equalizer. A click outside the menu only dismisses it. The built-in player supports fullscreen playback, captions over the video, a separate caption area, and a clickable transcript. Select a segment to seek to it. Export Markdown for reading or SRT for use in a video player.

![Built-in player and transcript](docs/images/player.png)

For a browser or an external player, select **System audio**. Keting captures the mix from the default Windows audio output. The floating window keeps two lines visible across pauses and rolls the oldest line out as new words arrive. Hover to resize the text or close the overlay. Timestamps in this mode are relative to the capture session.

![Live captions over Windows Media Player](docs/images/overlay.png)

The mathematics footage in the screenshots is from the Douyin creator **一数**. The original creator retains the rights to the footage.

## Models and devices

| Speech model | CPU | Vulkan GPU |
| --- | --- | --- |
| DeepSeek ASR (Built-in Cloud API) | Cloud (no local compute) | Cloud (no local compute) |
| Qwen3-ASR 0.6B / 1.7B | Yes | Yes |
| OpenAI Whisper Tiny / large-v3-turbo | Yes | CPU adapter only |
| Google Gemma 4 E2B with audio support | Yes | Yes |
| SenseVoice Small INT8 | Yes | CPU adapter |

Automatic device selection prefers a compatible Vulkan GPU. You can also select the model size and device independently. The English setting changes the interface language. Captions and exports retain the recognized speech.

![Model and inference device settings](docs/images/device.png)

## Portable setup

Keting uses Google Material Web components and the system WebView2 runtime. Its playback and inference libraries ship in the ZIP. You do not need to install Python, .NET, Ollama, or CUDA.

Keep the executable beside `runtime/` and `models/`. Transcripts go to `exports/`. Settings and application-managed caches stay in the portable directory. To uninstall, close the app, keep any exports you need, and delete the folder. Windows and graphics drivers manage their own system caches.

For automation, run `VideoToMarkdown.exe --cli help` for the JSON command interface. For example, `VideoToMarkdown.exe --cli transcribe "lecture.mp4" --format both` exports Markdown and SRT. More details are in the [agent CLI guide](AGENT_CLI.md) and [model guide](MODELS.md) (Chinese).

## Build and license

On Windows x64 with Go 1.23 or later, run `./build.ps1 -RuntimeDir "path/to/extracted/runtime"` from the source directory. The output is under `dist/portable/`.

The project's own code is released under the [MIT License](LICENSE). Bundled libraries, fonts and downloadable models retain their respective licenses. See the [upstream components](README.md#组件来源).

## Custom vocabulary

Open **Hotwords** to enable multiple vocabulary files, edit or delete a profile, or import a TXT file. Deleted example vocabularies stay deleted after restart. Calculus, linear algebra and computer graphics examples ship disabled. Files live in hotwords/ next to the executable. Use UTF-8 TXT with one term per line. Blank lines and # comments are ignored. Enabled terms are deduplicated, with a combined limit of 128 terms and 1,600 characters.

Qwen3-ASR GGUF uses these terms as recognition context on CPU and GPU. Changes affect the next segment. Retranscribe existing captions to apply a new vocabulary. Other adapters display an unsupported notice.
