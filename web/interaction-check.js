// Loaded only by --check-webview; exercises the actual bridge in an invisible test window.
(() => {
 const $=id=>document.getElementById(id);
 const bridge=window.chrome.webview;
 let step=0, exported=false, switched=false;
 function checkSettingsLayout(){
  const boxes=['ui-language','model-select','backend-select'].map(id=>$(id).getBoundingClientRect());
  boxes.forEach((box,i)=>{
   if(box.width<=0 || Math.abs(box.width-boxes[0].width)>1 || (i && box.top-boxes[i-1].bottom<15))
    throw Error('Settings fields overlap or have different widths');
  });
 }
 const report=detail=>bridge.postMessage({action:'testReport',detail});
 const fail=detail=>bridge.postMessage({action:'testFailure',detail});
 const advance=n=>{step=n;report('step '+n);};
 bridge.addEventListener('message',async({data})=>{
  if(data.modelDialog) await $('model-dialog').show(); else await $('model-dialog').close();
  try {
   if(step===0&&data.hasCaptions){advance(1);if(data.playing)$('play').click();}
   else if(step===1&&!data.playing&&!data.modelBusy){advance(1001);$('hotwords').click();}
   else if(step===1001&&data.hotwordDialog){
    if(data.hotwordProfiles.length<3||!data.hotwordSupported)throw Error('missing hotword profiles');
    $('new-hotwords').click();$('hotword-name').value='test-vocabulary';$('hotword-text').value='连续导函数\n奇函数\n特征值';
    advance(1002);$('save-hotwords').click();
   }
   else if(step===1002&&data.hotwordProfiles.some(p=>p.id==='test-vocabulary.txt')){
    const row=[...$('hotword-list').children].find(el=>el.textContent.includes('test-vocabulary'));
    const check=row.querySelector('md-checkbox');check.checked=true;advance(1003);check.dispatchEvent(new Event('change'));
   }
   else if(step===1003&&data.hotwordProfiles.some(p=>p.id==='test-vocabulary.txt'&&p.enabled)){
    report('custom hotword edit and enable passed');
    advance(1005);const row=[...$('hotword-list').children].find(el=>el.textContent.includes('test-vocabulary'));
    const remove=row.querySelectorAll('md-outlined-button')[1];await remove.updateComplete;remove.click();await remove.updateComplete;remove.click();
   }
   else if(step===1005&&!data.hotwordProfiles.some(p=>p.id==='test-vocabulary.txt')){
    report('enabled hotword delete passed');advance(1004);$('hotwords-done').click();
   }
   else if(step===1004&&!data.hotwordDialog){advance(2);$('models').click();}
   else if(step===2&&data.modelDialog){advance(201);$('ui-language').value='en';$('ui-language').dispatchEvent(new Event('change'));}
   else if(step===201&&data.language==='en'){checkSettingsLayout();
    if(document.documentElement.lang!=='en'||!$('open').textContent.includes('Open video'))throw Error('English labels failed');
    step=203;
    const scroller=$('model-dialog').shadowRoot.querySelector('.scroller');
    const select=$('model-select');
    select.open=true;await select.updateComplete;
    if(!select.open)throw Error('model menu did not open');
    const moved=new Promise(resolve=>scroller.addEventListener('scroll',resolve,{once:true}));
    scroller.scrollTop+=60;await moved;await select.updateComplete;
    if(select.open)throw Error('model menu detached during scroll');
    report('scroll dismisses anchored menu');scroller.scrollTop=0;
    advance(202);$('ui-language').value='zh-CN';$('ui-language').dispatchEvent(new Event('change'));
   }
   else if(step===202&&data.language==='zh-CN'){checkSettingsLayout();if(!$('open').textContent.includes('打开视频'))throw Error('Chinese labels failed');report('language round trip passed');advance(21);$('model-dialog').shadowRoot.querySelector('dialog').click();}
   else if(step===21&&!data.modelDialog){report('Material scrim dismissal passed');advance(22);$('models').click();}
   else if(step===22&&data.modelDialog){
    if(!$('model-dialog').open)throw Error('model dialog failed to open');
    const other=(data.models||[]).find(m=>m.id!==data.selectedModel&&m.engine==='gguf'&&m.family!=='gemma');
    if(other){advance(3);$('model-select').value=other.id;$('model-select').dispatchEvent(new Event('change'));}
    else{advance(4);$('models-done').click();}
   }
   else if(step===3&&data.preparing){switched=true;advance(31);}
   else if(step===31&&switched&&!data.preparing&&!data.modelBusy){
    if(data.playing)throw Error('model change resumed a paused course');
    report('model switch passed: '+data.selectedModel+'; '+data.deviceStatus);advance(4);$('models-done').click();
   }
   else if(step===4&&!data.modelDialog){
    if($('model-dialog').open)throw Error('model dialog failed to close');
    advance(5);$('fullscreen').click();
   }
   else if(step===5&&data.fullscreen&&!data.controlsVisible){
    const r=$('video-mount').getBoundingClientRect();
    if(r.top!==0||Math.abs(r.height-innerHeight)>1||Math.abs(r.width-innerWidth)>1)throw Error('fullscreen does not fill viewport: '+JSON.stringify(r));
    report('fullscreen transparent subtitle viewport '+r.width+'x'+r.height);
    if(!$('speed').getBoundingClientRect().width) throw Error('speed hidden');
    advance(51);$('speed').click();
   }
   else if(step===51&&data.speed==='1.25'){
    advance(52);bridge.postMessage({action:'testPlaybackKey',button:32});
   }
   else if(step===52&&data.playing){advance(53);window.dispatchEvent(new KeyboardEvent('keydown',{key:' ',bubbles:true}));}
   else if(step===53&&!data.playing){
    report('speed and video click passed');
    if(!$('forward').offsetWidth || !$('back').offsetWidth || $('fontUp').offsetWidth)throw Error('incorrect transport buttons');
    advance(530);bridge.postMessage({action:'seek',position:40});
   }
   else if(step===530&&Math.abs(data.pos-40)<1){
    advance(5301);bridge.postMessage({action:'testPlaybackKey',button:39});
   }
   else if(step===5301&&Math.abs(data.pos-50)<1){
    advance(5302);window.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowLeft',bubbles:true}));
   }
   else if(step===5302&&Math.abs(data.pos-40)<1){
    report('fullscreen keyboard shortcuts passed');advance(5303);bridge.postMessage({action:'testRightClick'});
   }
   else if(step===5303&&data.playerMenu.Page==='main'){
    advance(5304);$('video-mount').dispatchEvent(new PointerEvent('pointerdown',{button:0,bubbles:true}));$('video-mount').click();
   }
   else if(step===5304&&!data.playerMenu.Page){
    if(data.playing)throw Error('menu dismissal changed playback');
    report('left click dismisses menu without playback passed');advance(531);bridge.postMessage({action:'testRightClick'});
   }
   else if(step===531&&data.playerMenu.Page==='main'){
    const box=$('player-menu').getBoundingClientRect();
    if(!box.width||box.bottom>innerHeight||box.right>innerWidth)throw Error('menu outside viewport');
    advance(532);$('player-menu').querySelectorAll('button')[4].click();
   }
   else if(step===532&&data.playerMenu.Rotation===90){
    advance(533);$('player-menu').querySelectorAll('button')[5].click();
   }
   else if(step===533&&data.playerMenu.Fill){
    advance(534);$('player-menu').querySelectorAll('button')[7].click();
   }
   else if(step===534&&data.playerMenu.Page==='properties'){
    if(!data.playerMenu.Info[2].includes('3840')&&!data.playerMenu.Info[4])throw Error('missing metadata');
    advance(535);bridge.postMessage({action:'playerOption',detail:'eq'});
   }
   else if(step===535&&data.playerMenu.Page==='eq'){
    const slider=$('player-menu').querySelector('md-slider');slider.value=3;advance(536);slider.dispatchEvent(new Event('change'));
   }
   else if(step===536&&data.gains[0]===3){
    advance(537);$('player-menu').querySelectorAll('button')[1].click();
   }
   else if(step===537&&data.gains[0]===0){
    report('menu, rotation, fill, properties and equalizer passed');advance(6);
    bridge.postMessage({action:'closePlayerMenu'});$('subtitle-layout').click();
   }
   else if(step===6&&data.subtitleLayout==='separate'){
    const r=$('video-mount').getBoundingClientRect();
    if(r.height>=innerHeight)throw Error('separate subtitle area did not reserve space');
    document.body.classList.toggle('controls-visible');
    $('caption').textContent='line 1\nline 2';
    if($('video-mount').getBoundingClientRect().height!==r.height)throw Error('unstable viewport');
    $('caption').replaceChildren();delete $('caption').dataset.text;
    document.body.classList.toggle('controls-visible');
    report('fixed viewport passed');advance(61);$('captionPosition').click();
   }
   else if(step===61&&data.videoTop){
    if($('video-mount').getBoundingClientRect().top<=0)throw Error('caption not at top');
    advance(62);$('fontUp').click();
   }
   else if(step===62&&data.videoSize===30){
    report('position and size passed');advance(7);$('fontDown').click();$('captionPosition').click();$('subtitle-layout').click();
   }
   else if(step===7&&data.subtitleLayout==='overlay'){advance(8);$('fullscreen').click();}
   else if(step===8&&!data.fullscreen){advance(9);$('md').click();}
   else if(step===9&&data.status.endsWith('.md')){advance(10);$('srt').click();}
   else if(step===10&&data.status.endsWith('.srt')){exported=true;advance(101);$('batch').click();}
   else if(step===101&&data.fast){
    if(data.captions?.length || !$('transcript-list').hidden || $('fast-panel').hidden || data.playing)throw Error('fast transcription did not isolate playback and transcript');
    advance(102);$('stop-fast').click();
   }
   else if(step===102&&!data.fast){
    if(!$('fast-panel').hidden || !data.hasCaptions)throw Error('stop lost partial transcript');
    report('fast overlay, stop and partial transcript passed');advance(103);$('batch').click();
   }
   else if(step===103&&!data.batch&&data.status.startsWith('极速转写完成')){report('full-speed transcription and automatic MD export passed');advance(11);$('unload').click();}
   else if(step===11&&!data.title&&!data.hasCaptions){
    if(!exported)throw Error('export missing');advance(111);bridge.postMessage({action:'testEndedDesktop'});
   }
   else if(step===111&&data.desktop&&!data.recording){
    if($('idle').hidden||!$('system').hidden||$('idle').getBoundingClientRect().width<=0)throw Error('video picker unavailable after desktop stop');
    advance(12);report('desktop stop restored clickable picker; unload and MD/SRT passed');bridge.postMessage({action:'interactionVerified'});
   }
  }catch(error){step=-1;fail(String(error));}
 });
})();
