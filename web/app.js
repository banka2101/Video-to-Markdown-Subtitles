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
  let hotwordTarget=false,hotwordKey='',editingHotword='',pendingHotword='';
  const hotwordDialog=$('hotword-dialog');
  function editHotword(profile){
    editingHotword=profile?.id||'';
    $('hotword-name').value=profile?.name||'';
    $('hotword-text').value=profile?.text||'';
    $('hotword-name').focus();
  }
  function renderHotwords(data){
    if(Boolean(data.hotwordDialog)!==hotwordTarget){hotwordTarget=Boolean(data.hotwordDialog);if(hotwordTarget)hotwordDialog.show();else hotwordDialog.close();}
    if(!hotwordTarget)return;
    const profiles=data.hotwordProfiles||[];
    if(editingHotword&&!profiles.some(p=>p.id===editingHotword))editHotword(null);
    if(pendingHotword&&data.status.startsWith('热词设置已保存')&&profiles.some(p=>p.id===pendingHotword)){editingHotword=pendingHotword;pendingHotword='';}
    const signature=JSON.stringify([profiles,data.hotwordSupported,uiEnglish]);
    if(signature!==hotwordKey){
      hotwordKey=signature;
      const rows=profiles.map(profile=>{
        const row=document.createElement('div');row.className='hotword-row';
        const label=document.createElement('label'),check=document.createElement('md-checkbox');
        check.checked=profile.enabled;check.disabled=!data.hotwordSupported||Boolean(profile.error);
        check.addEventListener('change',()=>send('enableHotwords',{profile:profile.id,enabled:check.checked}));
        const name=document.createElement('span');name.textContent=profile.name+(profile.error?' · '+profile.error:'');
        label.append(check,name);
        const edit=document.createElement('md-outlined-button');edit.textContent=uiEnglish?'Edit':'编辑';
        edit.onclick=()=>editHotword(profile);
        const remove=document.createElement('md-outlined-button');remove.textContent=uiEnglish?'Delete':'删除';
        remove.onclick=()=>{
          if(remove.dataset.confirm!=='yes'){remove.dataset.confirm='yes';remove.textContent=uiEnglish?'Confirm delete':'确认删除';return;}
          send('deleteHotwords',{profile:profile.id});
        };
        row.append(label,edit,remove);return row;
      });
      $('hotword-list').replaceChildren(...rows);
    }
    setText($('hotword-support'),data.hotwordSupported?'当前 Qwen GGUF 支持上下文热词提示':'当前模型适配器未启用热词，可先编辑词表，切换 Qwen GGUF 后使用');
    setText($('hotword-status'),data.status||'');
  }
  $('hotwords').onclick=()=>send('showHotwords');
  $('hotwords-done').onclick=()=>send('closeHotwords');
  hotwordDialog.addEventListener('cancel',e=>{e.preventDefault();send('closeHotwords');});
  hotwordDialog.addEventListener('closed',()=>send('modelDialogClosed'));
  $('new-hotwords').onclick=()=>editHotword(null);
  $('import-hotwords').onclick=()=>send('importHotwords');
  $('folder-hotwords').onclick=()=>send('openHotwords');
  $('save-hotwords').onclick=()=>{
    const name=$('hotword-name').value.trim().replace(/\.txt$/i,'');
    if(!name){$('hotword-name').reportValidity();setText($('hotword-status'),'请输入词表名称');return;}
    const id=name+'.txt';
    pendingHotword=id;send('saveHotwords',{profile:id,text:$('hotword-text').value,detail:id===editingHotword?'edit':'new'});
  };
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
  let lastServerDeepSeekKey=null;
  let deepSeekKeyVisible=false;
  function setDeepSeekKeyVisible(visible){
    deepSeekKeyVisible=Boolean(visible);
    const input=$('deepseek-key'), btn=$('deepseek-key-toggle');
    if(input)input.type=deepSeekKeyVisible?'text':'password';
    if(btn){
      btn.setAttribute('aria-pressed',String(deepSeekKeyVisible));
      btn.querySelector('.eye-open').hidden=deepSeekKeyVisible;
      btn.querySelector('.eye-closed').hidden=!deepSeekKeyVisible;
    }
  }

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

  const menu=$('player-menu');
  const option=(detail,extra={})=>send('playerOption',{detail,...extra});
  const closeMenu=()=>send('closePlayerMenu');
  let menuKey='';
  function positionMenu(){
    if(menu.hidden)return;
    const m=state.playerMenu,scale=devicePixelRatio;
    menu.style.left=Math.max(8,Math.min(m.X/scale,innerWidth-menu.offsetWidth-8))+'px';
    menu.style.top=Math.max(8,Math.min(m.Y/scale,innerHeight-menu.offsetHeight-8))+'px';
    const r=menu.getBoundingClientRect();
    send('menuBounds',{x:Math.round(r.left*scale),y:Math.round(r.top*scale),width:Math.round(r.width*scale),height:Math.round(r.height*scale)});
  }
  function renderPlayerMenu(data){
    const m=data.playerMenu;
    if(!m?.Page||!data.fullscreen){
      menu.hidden=true;menuKey='';return;
    }
    const key=JSON.stringify([m,data.gains,data.speed,data.playing,data.videoSize,data.videoTop,data.subtitleLayout]);
    if(key===menuKey)return;
    menuKey=key;menu.hidden=false;menu.replaceChildren();
    const t=(cn,en)=>uiEnglish?en:cn;
    const item=(label,action,hint='',disabled=false)=>{
      const b=document.createElement('button');
      b.textContent=label;b.disabled=disabled;
      const value=document.createElement('small');value.textContent=hint;b.append(value);
      b.onclick=action;menu.append(b);
    };
    const control=(label,id,hint='')=>item(label,()=>{closeMenu();$(id).click();},hint);
    const divider=()=>menu.append(document.createElement('hr'));
    function note(text){const p=document.createElement('p');p.textContent=text;menu.append(p);}
    if(m.Page==='main'){
      control(data.playing?t('暂停','Pause'):t('播放','Play'),'play');
      control(t('后退 10 秒','Back 10 seconds'),'back');
      control(t('前进 10 秒','Forward 10 seconds'),'forward');
      item(t('播放倍速','Speed'),()=>$('speed').click(),data.speed+'×');
      divider();
      item(t('顺时针旋转 90°','Rotate clockwise 90°'),()=>option('rotate'),m.Rotation+'°');
      item(t('缩放填充','Zoom to fill'),()=>option('fill'),m.Fill?'✓':t('适应窗口','Fit'));
      item(t('音频均衡器','Audio equalizer'),()=>option('eq'),'›');
      item(t('视频属性','Properties'),()=>option('properties'),'›');
      divider();
      item(t('放大字幕','Larger captions'),()=>send('fontUp'),'A+',data.videoSize>=48);
      item(t('缩小字幕','Smaller captions'),()=>send('fontDown'),'A−',data.videoSize<=16);
      item(t('字幕位置','Caption position'),()=>send('captionPosition'),$('captionPosition').textContent);
      item(t('字幕布局','Caption layout'),()=>$('subtitle-layout').click(),$('subtitle-layout').textContent);
      divider();control(t('退出全屏','Exit fullscreen'),'fullscreen');
    }else{
      item('‹  '+(m.Page==='eq'?t('音频均衡器','Audio equalizer'):t('视频属性','Properties')),()=>option('main'),t('返回','Back'));
      divider();
      if(m.Page==='properties'){
        const names=uiEnglish?['File','Duration','Resolution','Frame rate','Video','Audio','Hardware decoder']:['文件','时长','分辨率','帧率','视频编码','音频编码','硬件解码'];
        m.Info.forEach((v,i)=>note(names[i]+' · '+(v||'—')));
      }else{
        ['100 Hz','300 Hz','1 kHz','3 kHz','10 kHz'].forEach((name,i)=>{
          const row=document.createElement('label');row.textContent=name;
          const slider=document.createElement('md-slider'),value=document.createElement('output');
          slider.min=-12;slider.max=12;slider.step=1;slider.value=data.gains[i];slider.setAttribute('aria-label',name);
          value.textContent=slider.value+' dB';
          slider.oninput=()=>value.textContent=slider.value+' dB';
          slider.onchange=()=>{const gains=[...state.gains];gains[i]=Number(slider.value);option('gains',{gains});};
          row.append(slider,value);menu.append(row);
        });
        divider();item(t('恢复平直','Reset to flat'),()=>option('gains',{gains:[0,0,0,0,0]}));
      }
    }
    if(m.Error)note(m.Error);
    positionMenu();menu.focus({preventScroll:true});
  }
  new ResizeObserver(positionMenu).observe(menu);
  window.addEventListener('resize',positionMenu);
  window.addEventListener('contextmenu',e=>{
    if(!state?.fullscreen)return;
    e.preventDefault();
    if(!menu.contains(e.target))send('playerMenu',{x:Math.round(e.clientX*devicePixelRatio),y:Math.round(e.clientY*devicePixelRatio)});
  });
  let dismissedClick=false;
  document.addEventListener('pointerdown',e=>{
    dismissedClick=false;
    if(e.button===0&&!menu.hidden&&!menu.contains(e.target)){
      dismissedClick=true;e.preventDefault();e.stopImmediatePropagation();
      send('closePlayerMenu',{detail:'dismiss'});
    }
  },true);
  document.addEventListener('click',e=>{
    if(dismissedClick){dismissedClick=false;e.preventDefault();e.stopImmediatePropagation();}
  },true);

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
	if(!offersReady&&next.downloadOffers){offersReady=true;for(const offer of next.downloadOffers){const row=document.createElement('article');const title=document.createElement('strong');title.textContent=offer.Name;const note=document.createElement('p');note.textContent=uiLabel(offer.Note);row.append(title,note);if(offer.Repo){const button=document.createElement('md-filled-tonal-button');button.textContent=offer.Supported?'下载并安装':'仅下载权重（未适配）';button.dataset.download=offer.ID;button.dataset.folder=offer.Folder;button.addEventListener('click',()=>send('downloadModel',{modelId:offer.ID}));row.append(button);const remove=document.createElement('md-outlined-button');remove.textContent=uiLabel('卸载');remove.dataset.remove=offer.Folder;remove.addEventListener('click',()=>confirmRemoval(offer.Folder));row.append(remove);}const source=document.createElement('md-outlined-button');source.textContent=uiLabel(offer.Repo?'模型页面':'查看官方说明');source.addEventListener('click',()=>send('downloadSource',{modelId:offer.ID}));row.append(source);$('download-offers').append(row);}}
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
	if(Boolean(next.modelDialog)!==dialogTargetOpen){
	  dialogTargetOpen=Boolean(next.modelDialog);
	  if(dialogTargetOpen)dialog.show();
	  else {dialog.close();setDeepSeekKeyVisible(false);lastServerDeepSeekKey=null;}
	}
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
	const selected=catalog.find(m=>m.id===next.selectedModel);
	const isCloud=selected?.engine==='deepseek';
	$('model-select').disabled=Boolean(next.modelBusy);
	$('backend-select').disabled=Boolean(next.modelBusy)||isCloud;
	$('backend-select').value=next.backend||'auto';
	setText($('device-status'),next.deviceStatus||'正在检测推理设备…');
	if(removeId && (!next.modelDialog || !catalog.some(m=>m.id===removeId) || downloading || next.modelBusy)) confirmRemoval('');
 disabled('remove-model',!selected||isCloud||next.modelBusy||downloading);
 setText($('model-folder'),selected?.folder||'未找到完整模型，请打开 models 目录检查文件');
	$('deepseek-panel').hidden=!isCloud;
	if(isCloud){
	  const serverKey=next.deepseekApiKey||'';
	  if(serverKey!==lastServerDeepSeekKey){
	    lastServerDeepSeekKey=serverKey;
	    $('deepseek-key').value=serverKey;
	  }
	  const keyState=next.deepseekKeySet?(uiEnglish?'Saved in portable settings.json ('+next.deepseekKeyHint+')':'已保存于便携目录 settings.json（'+next.deepseekKeyHint+'）'):(uiEnglish?'No API Key configured':'尚未配置 API Key');
	  $('deepseek-key-state').textContent=keyState;
	  $('deepseek-live-mode').value=next.deepseekLiveMode||'balanced';
	  $('deepseek-live-mode').disabled=Boolean(next.modelBusy);
	  disabled('deepseek-save',next.modelBusy);
	  disabled('deepseek-test',next.deepseekTesting);
	  $('deepseek-clear').hidden=!next.deepseekKeySet;
	  disabled('deepseek-clear',next.modelBusy);
	  setText($('deepseek-test-status'),next.deepseekTestStatus||'');
	}
	setText($('model-status'),(next.status?.includes('卸载')?next.status:'')||next.modelError||(next.preparing?'正在装载模型…':next.modelBusy?'当前任务进行中；暂停播放并停止转写后可切换。':'模型可切换，现有逐字稿会自动保存。'));
    setText($('fullscreen'),next.fullscreen?'退出全屏':'全屏');
    setText($('engine'),next.engine||'Qwen3-ASR 1.7B');
    disabled('fullscreen',!local);
    $('idle').hidden = local || next.recording;
    $('system').hidden = !next.recording;
    video.hidden = !local;
    $('caption').hidden = !local;
	document.body.classList.toggle('caption-top',Boolean(next.videoTop));
    const size=next.videoSize||28;
    document.body.style.setProperty('--caption-size',(next.fullscreen?size:Math.max(12,Math.floor(size*.75)))+'px');
    disabled('fontDown',!local||size<=16);
    disabled('fontUp',!local||size>=48);
    disabled('captionPosition',!local);
    setText($('captionPosition'),next.videoTop?'字幕上置':'字幕下置');
    const caption=$('caption');
    const content=next.displayCaption||'';
    if(caption.dataset.text!==content){
      caption.dataset.text=content;
      const old=caption.lastElementChild;
      if(old){
        if(matchMedia('(prefers-reduced-motion: reduce)').matches)old.remove();
        else old.animate([{opacity:1},{opacity:0,transform:'translateY(-4px)'}],85).onfinish=()=>old.remove();
      }
      if(content){
        const line=document.createElement('span');line.textContent=content;caption.append(line);
      }
    }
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
    for(const [id,zh,en] of [['back','后退 10 秒','Back 10s'],['forward','前进 10 秒','Forward 10s']]){const label=$(id).lastChild;if(label.nodeType===3)label.data=uiEnglish?en:zh;}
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
    renderHotwords(next);
    renderPlayerMenu(next);
    publishVideoBounds();
  }

  bridge?.addEventListener('message', (event) => render(event.data));
  video.addEventListener('click',()=>send('button',{button:103}));
  $('idle').addEventListener('click',()=>send('button',{button:101}));
  $('idle').addEventListener('keydown',event=>{if(event.key==='Enter'||event.key===' '){event.preventDefault();send('button',{button:101});}});
  $('open-exports').addEventListener('click',()=>send('openExports'));
  $('stop-fast').addEventListener('click',()=>send('stopFast'));
  $('ui-language').addEventListener('change',()=>send('setLanguage',{language:$('ui-language').value}));
  $('folder').addEventListener('click', () => send('folder'));
  for(const id of ['fontDown','fontUp','captionPosition'])$(id).addEventListener('click',()=>send(id));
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
	$('deepseek-key-toggle').addEventListener('click',()=>setDeepSeekKeyVisible(!deepSeekKeyVisible));
	$('deepseek-save').addEventListener('click',()=>{
	  const key=$('deepseek-key').value.trim();
	  send('saveDeepSeek',{apiKey:key,liveMode:$('deepseek-live-mode').value,clearKey:key===''});
	});
	$('deepseek-live-mode').addEventListener('change',()=>{
	  send('saveDeepSeek',{apiKey:'',liveMode:$('deepseek-live-mode').value,clearKey:false});
	});
	$('deepseek-test').addEventListener('click',()=>{
	  send('testDeepSeek',{apiKey:$('deepseek-key').value.trim()});
	});
	$('deepseek-clear').addEventListener('click',()=>{
	  $('deepseek-key').value='';
	  lastServerDeepSeekKey='';
	  send('saveDeepSeek',{apiKey:'',liveMode:$('deepseek-live-mode').value,clearKey:true});
	});
	$('deepseek-docs').addEventListener('click',()=>send('openDeepSeekDocs'));
  window.addEventListener('keydown',event=>{
    const editable=event.composedPath().some(el=>el instanceof HTMLElement&&(el.matches('input,textarea,select,md-slider,md-outlined-text-field')||el.isContentEditable));
    if(state?.fullscreen&&!state.fast&&!state.modelDialog&&!state.hotwordDialog&&menu.hidden&&!editable){
      const actions={' ':103,ArrowLeft:104,ArrowRight:105};
      if(actions[event.key]){
        event.preventDefault();event.stopPropagation();
        if(event.key!==' '||!event.repeat)send('button',{button:actions[event.key]});
        return;
      }
    }
    if(event.key==='Escape'&&!menu.hidden){event.preventDefault();closeMenu();return;}
    if(event.key==='Escape' && state?.fullscreen){event.preventDefault();send('fullscreen');}
    if(event.key.toLowerCase()==='f' && state?.title && !state.desktop && !state.modelDialog&&!state.hotwordDialog){event.preventDefault();send('fullscreen');}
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
  Promise.all([...['md-filled-button', 'md-filled-tonal-button', 'md-outlined-button','md-outlined-select','md-select-option','md-dialog','md-slider','md-checkbox','md-outlined-text-field'].map((tag) => customElements.whenDefined(tag)),document.fonts.ready])
    .then(() => {
      const style=document.createElement('style');style.textContent='.scroller{scrollbar-width:thin;scrollbar-color:#c8bddb transparent}.scroller::-webkit-scrollbar{width:6px}.scroller::-webkit-scrollbar-thumb{background:#c8bddb;border-radius:8px}';$('model-dialog').shadowRoot.append(style);
      const scroller=$('model-dialog').shadowRoot.querySelector('.scroller');
      scroller.addEventListener('scroll',()=>{
        for(const select of document.querySelectorAll('#model-dialog md-outlined-select')){
          if(select.open)select.open=false;
        }
      },{passive:true});
      send('ready', {material: true});
      publishVideoBounds();
    });
})();
