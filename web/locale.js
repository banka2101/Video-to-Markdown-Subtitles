const englishLabels = {
"词表已删除":"Vocabulary deleted","热词用于帮助识别专业术语，例如洛必达法则、特征值。勾选相关词表，从下一段识别生效。":"Help recognize specialist terms such as eigenvalues. Enable a relevant vocabulary for subsequent segments.","热词是提前告诉语音模型的参考词汇，帮助它辨认容易听错的术语、人名和缩写。例如看微积分视频时启用「洛必达法则」，看线性代数时启用「特征值」。热词不能保证识别正确，请只勾选当前视频相关的词表。":"Hotwords give the recognizer vocabulary context for technical terms, names and abbreviations. For example, use calculus terms for a calculus lecture and eigenvalues for linear algebra. Choose relevant lists. Recognition can still make mistakes.",
"热词":"Hotwords","自定义热词":"Custom vocabulary","新建词表":"New vocabulary","导入 TXT":"Import TXT","打开词表目录":"Open vocabulary folder","词表名称":"Vocabulary name","每行一个词":"One term per line","保存词表":"Save vocabulary","请输入词表名称":"Enter a vocabulary name","当前 Qwen GGUF 支持上下文热词提示":"The current Qwen GGUF model supports vocabulary context.","当前模型适配器未启用热词，可先编辑词表，切换 Qwen GGUF 后使用":"This adapter does not support hotwords. Edit vocabularies here and use them with Qwen GGUF.","勾选词表以合并启用。UTF-8 TXT，每行一个词。修改后从下一段识别生效，已生成字幕需重新转写。":"Check vocabularies to combine them. Use UTF-8 TXT, one term per line. Changes apply to the next segment. Existing captions require retranscription.","空行和 # 开头的注释会忽略，重复词会合并。启用词汇合计最多 128 个、1600 字符。":"Blank lines and # comments are ignored. Duplicate terms are merged. Enable up to 128 unique terms and 1,600 characters.","热词设置已保存，下一段识别生效；已生成的字幕保持原文":"Vocabulary saved. Applies to the next segment. Existing captions retain their text.",
 "INT8 CPU · 约 240 MB · 中文短片实测通过":"INT8 CPU · 240 MB · Tested with Chinese audio",
 "模型页面":"Model page",

 "减小字幕字号":"Smaller captions","增大字幕字号":"Larger captions",
 "字幕上置":"Top","字幕下置":"Bottom",
  "课听": "Keting",
  "本地语音字幕": "Local speech captions",
  "选择字幕来源": "Choose a caption source",
  "模型与设置": "Models and settings",
  "模型": "Models",
  "将文件夹当前层所有视频逐个极速转写为独立 MD，无需播放": "Transcribe each video in this folder to its own Markdown file",
  "文件夹所有视频 → MD": "Folder to Markdown",
  "系统声音": "System audio",
  "打开视频": "Open video",
  "播放器": "Player",
  "选择一个视频，打开文件": "Choose a video file",
  "选择一个视频": "Choose a video",
  "打开本地音视频，或为浏览器和其他播放器开启系统字幕。": "Open a local file or caption audio from a browser or another player.",
  "字幕显示在可拖动的置顶窗口。": "Captions appear in a floating window you can drag.",
  "播放进度": "Playback position",
  "全屏": "Fullscreen",
  "画面内字幕": "Overlay captions",
  "播放": "Play",
  "调整进度或倍速": "Seek and playback speed",
  "后退": "Back",
  "快进": "Forward",
  "切换播放速度": "Change playback speed",
  "以模型最高速度完整转写并自动导出 MD，无需播放视频": "Transcribe the entire video and save Markdown automatically",
  "极速转写": "Fast transcription",
  "卸载视频，保存已有逐字稿": "Close video and save the transcript",
  "逐字稿": "Transcript",
  "转写内容会显示在这里": "Your transcript will appear here",
  "字幕段落": "Caption segments",
  "导出 MD": "Export MD",
  "导出 SRT": "Export SRT",
  "打开输出文件夹": "Open output folder",
  "极速转写中": "Transcribing",
  "当前视频转写进度": "Current video progress",
  "完成后自动保存 MD，停止后可导出已识别的内容。": "Markdown is saved automatically. Stop at any time to export the completed segments.",
  "停止转写": "Stop transcription",
  "选择本地视频": "Choose a local video",
  "模型与字幕": "Models and settings",
  "暂停播放并结束转写后可切换模型。已装载的模型会保留在内存中，换视频无需再次装载。": "Pause playback and stop transcription to switch models. The model stays in memory between videos.",
  "识别模型": "Speech model",
  "推理设备": "Inference device",
  "自动检测（优先 GPU）": "Automatic (prefer GPU)",
  "打开模型目录": "Open model folder",
  "重新扫描": "Rescan",
  "卸载模型": "Uninstall model",
  "取消": "Cancel",
  "确认卸载": "Confirm uninstall",
  "每个模型放在 models 的独立子目录。已适配 Qwen3-ASR、Whisper ONNX、Gemma 4 音频模型。Qwen/Gemma 可用 CPU 或 Vulkan GPU；当前 Whisper 适配器使用 CPU。具体文件见模型目录说明。": "Place each model in its own folder under models. Qwen3-ASR and audio-capable Gemma 4 run on CPU or Vulkan GPU. Whisper ONNX runs on CPU.",
  "模型下载": "Model downloads",
  "后台从魔搭下载并校验，完成后即可选择。下面列出的模型均有对应适配器；模型大小和准确率不同，默认仍为 Qwen 1.7B。": "Download and verify models from ModelScope. Qwen 1.7B is the default.",
  "取消下载": "Cancel download",
  "完成": "Done",
  "独立字幕区": "Separate captions",
  "会话已结束，可在右侧导出逐字稿。": "Session ended. Use the export buttons to save your transcript.",
  "停止系统字幕": "Stop live captions",
  "暂停": "Pause",
  "退出全屏": "Exit fullscreen",
  "已安装": "Installed",
  "下载并安装": "Download and install",
  "卸载": "Uninstall",
  "魔搭页面": "ModelScope",
  "查看官方说明": "Official documentation",
  "下载完成": "Download complete",
  "正在读取模型清单…": "Reading model manifest…",
  "已取消，可再次点击续传": "Cancelled. Click Download to resume.",
  "正在下载": "Downloading",
  "正在读取视频…": "Reading video…",
  "未找到完整模型，请打开 models 目录检查文件": "No complete model found. Check the models folder.",
  "正在检测推理设备…": "Detecting inference device…",
  "正在装载模型…": "Loading model…",
  "当前任务进行中；暂停播放并停止转写后可切换。": "Pause playback and stop transcription before switching models.",
  "模型可切换，现有逐字稿会自动保存。": "Switching models saves the current transcript.",
  "正在打开视频…": "Opening video…",
  "系统字幕已停止，可以导出": "Live captions stopped. The transcript is ready to export.",
  "请选择或下载识别模型": "Select or download a speech model.",
  "视频已卸载，已有逐字稿已保存到 exports": "Video closed. The transcript was saved to exports.",
  "正在装载所选模型，完成后会保留在内存中…": "Loading the selected model…",
  "未检测到硬件显卡": "No hardware GPU detected",
  "极速转写已停止，已完成的内容可导出": "Transcription stopped. Completed segments can be exported.",
  "完整视频转写完成": "Transcription complete",
  "界面语言 / Language": "Interface language",
  "正在连接默认声音输出…": "Connecting to the default audio output…",
  "正在准备系统字幕…": "Preparing live captions…",
  "正在结束系统字幕…": "Stopping live captions…",
  "模型已就绪 · ": "Model ready · ",
  "系统声音 · ": "System audio · ",
  "极速转写完成 · 已保存 ": "Transcription complete · Saved ",
  "已保存到 exports / ": "Saved to exports / ",
  "极速转写 · ": "Transcribing · ",
  "已处理": "Processed",
  "已适配 · Q8 + BF16 · 约 2.81 GB": "Q8 + BF16 · 2.81 GB",
  "已适配 · Q8 + BF16 · 约 1.18 GB": "Q8 + BF16 · 1.18 GB",
  "已适配 · INT8 CPU · 约 104 MB · 中文准确率较低，建议优先 Qwen": "INT8 CPU · 104 MB · Lower accuracy for Chinese",
  "已实测中文转写 · INT8 CPU · 约 1.04 GB；GPU 请优先选择 Qwen/Gemma": "INT8 CPU · 1.04 GB · For GPU, choose Qwen or Gemma",
  "已实测中文转写 · Q4 + Q8 编码器 · 约 3.40 GB · 首次推理较慢": "Q4 + Q8 encoder · 3.40 GB · First inference may take longer"
};
let uiEnglish = false;
function uiLabel(value) {
  if (!uiEnglish || typeof value !== 'string') return value;
  if (Object.hasOwn(englishLabels,value)) return englishLabels[value];
  for (const prefix of ['模型已就绪 · ','系统声音 · ','极速转写完成 · 已保存 ','已保存到 exports / ','极速转写 · ']) {
    if (value.startsWith(prefix)) return englishLabels[prefix]+value.slice(prefix.length).replace(/ 段$/,' segments');
  }
  return value;
}
// Capture only interface labels in the shipped template, before user content is rendered.
const staticLabels = [];
const walker = document.createTreeWalker(document.documentElement,NodeFilter.SHOW_TEXT);
while(walker.nextNode()){
  const node=walker.currentNode, key=node.data.trim();
  if(Object.hasOwn(englishLabels,key))staticLabels.push(()=>{node.data=uiLabel(key);});
}
for(const el of document.querySelectorAll('[title],[aria-label],[label]')){
  for(const attr of ['title','aria-label','label']){
    const key=el.getAttribute(attr);
    if(Object.hasOwn(englishLabels,key)) staticLabels.push(()=>el.setAttribute(attr,uiLabel(key)));
  }
}
