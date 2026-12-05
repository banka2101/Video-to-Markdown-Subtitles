(() => {
  'use strict';
  const bridge = window.chrome?.webview;
  const $ = (id) => document.getElementById(id);
  const send = (action, data = {}) => bridge?.postMessage({action, ...data});
  const setText = (node, text) => { if (!['caption','fast-video','media-title','model-folder'].includes(node.id)) text=uiLabel(text); if (node.textContent !== text) node.textContent = text; };
  const disabled = (id, value) => $(id).toggleAttribute('disabled', Boolean(value));
  const video = $('video-mount');
  const playback = $('position');
  let state;
  let lastBounds = '';
  let lastCaptions = '';
	let lastModels = '';
	let offersReady=false;
 let removeId='';
 function confirmRemoval(id){
   const model=(state.models||[]).find(m=>m.id===id);
   removeId=model?id:'';
   $('remove-confirm').hidden=!removeId;
   if(model){
     setText($('remove-prompt'),uiEnglish?'Uninstall '+model.name+'? Its local weights will be removed. You can download it again.':'卸载 '+model.name+'？将删除本地权重，之后可重新下载。');
     $('keep-model').focus();
   }
 }
  let dialogTargetOpen=false;

  function publishVideoBounds() {
    const r = video.getBoundingClientRect();
    const scale = window.devicePixelRatio;
    const bounds = {
      x: Math.round(r.x * scale), y: Math.round(r.y * scale),
      width: Math.round(r.width * scale), height: Math.round(r.height * scale),
	  controlHeight: Math.round(document.querySelector('.transport').getBoundingClientRect().height*scale)
    };
    const key = JSON.stringify(bounds);
    if (key !== lastBounds) {
      lastBounds = key;
      send('videoBounds', bounds);
    }
  }

  function render(next) {
    const wasFast=Boolean(state?.fast);
    state = next;
    const language=next.language==='en'?'en':'zh-CN';
    if(document.documentElement.lang!==language){
      uiEnglish=language==='en';document.documentElement.lang=language;
      for(const update of staticLabels)update();
      offersReady=false;$('download-offers').replaceChildren();lastCaptions='';
    }
    $('ui-language').value=language;
    const fast=Boolean(next.fast);
    $('fast-panel').hidden=!fast;
    for(const area of document.querySelectorAll('.bar,.watch,.transcript')) area.inert=fast;
    document.body.classList.toggle('fast-active',fast);
    if(fast){
      const count=next.segmentsTotal||0;
      const progress=$('fast-progress');
      progress.max=count||1;
      if(count)progress.value=next.segmentsDone;else progress.removeAttribute('value');
      setText($('fast-video'),next.title);
      const file=uiEnglish?(next.fileCount?'Video '+next.fileNumber+' / '+next.fileCount+' · ':''):next.fileCount?'第 '+next.fileNumber+' / '+next.fileCount+' 个视频 · ':'';
      setText($('fast-count'),file+(count?uiLabel('已处理')+' '+next.segmentsDone+' / '+count+(uiEnglish?' segments':' 段'):uiLabel('正在读取视频…')));
      if(!wasFast)$('stop-fast').focus();
    }else if(wasFast){$('batch').focus();}
	if(!offersReady&&next.downloadOffers){offersReady=true;for(const offer of next.downloadOffers){const row=document.createElement('article');const title=document.createElement('strong');title.textContent=offer.Name;const note=document.createElement('p');note.textContent=uiLabel(offer.Note);row.append(title,note);if(offer.Repo){const button=document.createElement('md-filled-tonal-button');button.textContent=offer.Supported?'下载并安装':'仅下载权重（未适配）';button.dataset.download=offer.ID;button.dataset.folder=offer.Folder;button.addEventListener('click',()=>send('downloadModel',{modelId:offer.ID}));row.append(button);const remove=document.createElement('md-outlined-button');remove.textContent=uiLabel('卸载');remove.dataset.remove=offer.Folder;remove.addEventListener('click',()=>confirmRemoval(offer.Folder));row.append(remove);}const source=document.createElement('md-outlined-button');source.textContent=uiLabel(offer.Repo?'魔搭页面':'查看官方说明');source.addEventListener('click',()=>send('downloadSource',{modelId:offer.ID}));row.append(source);$('download-offers').append(row);}}
	const download=next.download||{};const downloading=['checking','downloading'].includes(download.status);for(const button of document.querySelectorAll('[data-download]')){
   const installed=(next.models||[]).some(m=>m.id===button.dataset.folder);
   button.disabled=downloading||installed;
   setText(button,installed?'已安装':'下载并安装');
 }
	$('download-task').hidden=!download.status;disabled('cancel-download',!downloading);
	const progress=$('download-progress');if(download.total){progress.max=download.total;progress.value=download.done||0;}else progress.removeAttribute('value');
	setText($('download-label'),[download.status==='complete'?'下载完成':download.status==='checking'?'正在读取模型清单…':download.status==='cancelled'?'已取消，可再次点击续传':download.error||'正在下载',download.file||'',download.total?`${((download.done||0)/1048576).toFixed(1)} / ${(download.total/1048576).toFixed(1)} MB`:''].filter(Boolean).join(' · '));
    const local = Boolean(next.title) && !next.desktop;
    document.body.classList.toggle('fullscreen',Boolean(next.fullscreen));
	document.body.classList.toggle('subtitles-separate',next.subtitleLayout==='separate');
	document.body.classList.toggle('controls-visible',Boolean(next.controlsVisible));
	setText($('subtitle-layout'),next.subtitleLayout==='separate'?'独立字幕区':'画面内字幕');
	disabled('subtitle-layout',!local);
	disabled('unload',!local);
	const dialog=$('model-dialog');
	if(Boolean(next.modelDialog)!==dialogTargetOpen){dialogTargetOpen=Boolean(next.modelDialog);if(dialogTargetOpen)dialog.show();else dialog.close();}
	const catalog=next.models||[];
	for(const button of document.querySelectorAll('[data-remove]')){button.hidden=!catalog.some(m=>m.id===button.dataset.remove);button.disabled=Boolean(next.modelBusy)||downloading;}
 const modelSignature=JSON.stringify([catalog,next.selectedModel]);
	if(modelSignature!==lastModels){
	  lastModels=modelSignature;
	  $('model-select').replaceChildren(...catalog.map(model=>{
	    const option=document.createElement('md-select-option');option.value=model.id;option.displayText=model.name;option.selected=model.id===next.selectedModel;
	    const label=document.createElement('div');label.slot='headline';label.textContent=model.name;option.append(label);return option;
	  }));
	  requestAnimationFrame(()=>{$('model-select').value=state?.selectedModel||'';});
	}
	$('model-select').disabled=Boolean(next.modelBusy);
	$('backend-select').disabled=Boolean(next.modelBusy);
	$('backend-select').value=next.backend||'auto';
	setText($('device-status'),next.deviceStatus||'正在检测推理设备…');
	const selected=catalog.find(m=>m.id===next.selectedModel);
	if(removeId && (!next.modelDialog || !catalog.some(m=>m.id===removeId) || downloading || next.modelBusy)) confirmRemoval('');
 disabled('remove-model',!selected||next.modelBusy||downloading);
 setText($('model-folder'),selected?.folder||'未找到完整模型，请打开 models 目录检查文件');
	setText($('model-status'),(next.status?.includes('卸载')?next.status:'')||next.modelError||(next.preparing?'正在装载模型…':next.modelBusy?'当前任务进行中；暂停播放并停止转写后可切换。':'模型可切换，现有逐字稿会自动保存。'));
    setText($('fullscreen'),next.fullscreen?'退出全屏':'全屏');
    setText($('engine'),next.engine||'Qwen3-ASR 1.7B');
    disabled('fullscreen',!local);
    $('idle').hidden = local || next.desktop;
    $('system').hidden = !next.desktop;
    video.hidden = !local;
    $('caption').hidden = !local;
	setText($('caption'), next.caption || ' ');
    setText($('system-note'), next.recording ? '字幕显示在可拖动的置顶窗口。' : '会话已结束，可在右侧导出逐字稿。');
    setText($('desktop').querySelector('span'), next.recording ? '停止系统字幕' : '系统声音');
    setText($('batch').querySelector('span'), next.batch ? '停止转写' : '极速转写');
    setText($('status'), next.status || '');
    $('status').title = uiLabel(next.status || '');
    setText($('adapter'), next.adapter || '未检测到硬件显卡');
    $('adapter').title = next.adapter || '';
    setText($('media-title'), local ? next.title : '');
    setText($('clock'), next.time + ' / ' + next.total);
    setText($('play').querySelector('span'), next.playing && local ? '暂停' : '播放');
    setText($('play-icon'), next.playing && local ? 'pause' : 'play_arrow');
    setText($('speed'), (next.speed || '1.0') + '×');
    for (const id of ['play', 'back', 'forward', 'speed', 'batch']) disabled(id, !local);
    disabled('open', next.recording);
    disabled('folder', next.recording || next.queue);
    disabled('desktop', next.queue);
    disabled('md', !next.hasCaptions);
    disabled('srt', !next.hasCaptions);
    playback.disabled = !local || !next.length;
    playback.max = next.length || 1;
    if (!playback.matches(':active')) playback.value = next.pos || 0;

    const captions = next.captions || [];
    const signature = JSON.stringify([next.desktop, next.caption, captions]);
    if (signature !== lastCaptions) {
      lastCaptions = signature;
      const lines = captions.map((entry) => {
        const item = document.createElement('li');
        const timestamp = document.createElement('time');
        timestamp.textContent = entry.time;
        const p = document.createElement('p');
        p.textContent = entry.text;
        if (next.desktop) item.append(timestamp, p);
        else {
          const button = document.createElement('button');
          button.type = 'button';
          button.title = (uiEnglish?'Seek to ':'跳到 ') + entry.time;
          button.append(timestamp, p);
          button.addEventListener('click', () => send('seek', {position: entry.offset}));
          item.append(button);
        }
        item.classList.toggle('active', Boolean(next.caption) && entry.text === next.caption);
        return item;
      });
      $('transcript-list').replaceChildren(...lines);
      $('transcript-list').hidden = !lines.length;
      $('empty-transcript').hidden = Boolean(lines.length);
      if (next.desktop && lines.length) $('transcript-list').scrollTop = $('transcript-list').scrollHeight;
    }
    publishVideoBounds();
  }

  bridge?.addEventListener('message', (event) => render(event.data));
  $('idle').addEventListener('click',()=>send('button',{button:101}));
  $('idle').addEventListener('keydown',event=>{if(event.key==='Enter'||event.key===' '){event.preventDefault();send('button',{button:101});}});
  $('open-exports').addEventListener('click',()=>send('openExports'));
  $('stop-fast').addEventListener('click',()=>send('stopFast'));
  $('ui-language').addEventListener('change',()=>send('setLanguage',{language:$('ui-language').value}));
  $('folder').addEventListener('click', () => send('folder'));
  $('fullscreen').addEventListener('click',()=>send('fullscreen'));
	$('unload').addEventListener('click',()=>send('unload'));
	$('subtitle-layout').addEventListener('click',()=>send('subtitleLayout',{layout:state?.subtitleLayout==='separate'?'overlay':'separate'}));
	$('models').addEventListener('click',()=>send('showModels'));
	$('models-done').addEventListener('click',()=>send('closeModels'));
	$('cancel-download').addEventListener('click',()=>send('cancelDownload'));
	$('model-dialog').addEventListener('cancel',event=>{event.preventDefault();send('closeModels');});
  $('model-dialog').addEventListener('closed',()=>send('modelDialogClosed'));
	$('models-folder').addEventListener('click',()=>send('openModels'));
	$('remove-model').addEventListener('click',()=>confirmRemoval(state.selectedModel));
 $('keep-model').addEventListener('click',()=>{confirmRemoval('');$('remove-model').focus();});
 $('confirm-remove').addEventListener('click',()=>{if(removeId)send('uninstallModel',{modelId:removeId});confirmRemoval('');});
 $('rescan-models').addEventListener('click',()=>send('rescanModels'));
	const selectEngine=()=>send('selectModel',{modelId:$('model-select').value,backend:$('backend-select').value});
	$('model-select').addEventListener('change',selectEngine);
	$('backend-select').addEventListener('change',selectEngine);
  window.addEventListener('keydown',event=>{
    if(event.key==='Escape' && state?.fullscreen){event.preventDefault();send('fullscreen');}
    if(event.key.toLowerCase()==='f' && state?.title && !state.desktop && !state.modelDialog){event.preventDefault();send('fullscreen');}
  });
  for (const button of document.querySelectorAll('[data-action]')) {
    button.addEventListener('click', () => {
      if (!button.hasAttribute('disabled')) send('button', {button: Number(button.dataset.action)});
    });
  }
  playback.addEventListener('change', () => send('seek', {position: Number(playback.value)}));
  new ResizeObserver(publishVideoBounds).observe(video);
  window.addEventListener('resize', publishVideoBounds);
  window.addEventListener('dragover', (event) => {
    event.preventDefault();
    if (event.dataTransfer) event.dataTransfer.dropEffect = state?.recording ? 'none' : 'copy';
  });
  window.addEventListener('drop', (event) => {
    event.preventDefault();
    const file = event.dataTransfer?.files[0];
    if (file && !state?.recording) bridge?.postMessageWithAdditionalObjects({action: 'drop'}, [file]);
  });
  Promise.all([...['md-filled-button', 'md-filled-tonal-button', 'md-outlined-button','md-outlined-select','md-select-option','md-dialog','md-slider'].map((tag) => customElements.whenDefined(tag)),document.fonts.ready])
    .then(() => {
      const style=document.createElement('style');style.textContent='.scroller{scrollbar-width:thin;scrollbar-color:#c8bddb transparent}.scroller::-webkit-scrollbar{width:6px}.scroller::-webkit-scrollbar-thumb{background:#c8bddb;border-radius:8px}';$('model-dialog').shadowRoot.append(style);
      const scroller=$('model-dialog').shadowRoot.querySelector('.scroller');
      scroller.addEventListener('scroll',()=>{
        for(const select of document.querySelectorAll('.model-fields md-outlined-select')){
          if(select.open)select.open=false;
        }
      },{passive:true});
      send('ready', {material: true});
      publishVideoBounds();
    });
})();
