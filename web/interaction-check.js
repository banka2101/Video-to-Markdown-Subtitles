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
   else if(step===1&&!data.playing&&!data.modelBusy){advance(2);$('models').click();}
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
    advance(6);$('subtitle-layout').click();
   }
   else if(step===6&&data.subtitleLayout==='separate'){
    const r=$('video-mount').getBoundingClientRect();
    if(r.height>=innerHeight)throw Error('separate subtitle area did not reserve space');
    report('separate subtitle area passed');advance(7);$('subtitle-layout').click();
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
    if(!exported)throw Error('export missing');advance(12);report('unload and MD/SRT passed');bridge.postMessage({action:'interactionVerified'});
   }
  }catch(error){step=-1;fail(String(error));}
 });
})();
