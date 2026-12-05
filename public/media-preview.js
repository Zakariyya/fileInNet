import {el,icon,kind} from './common.js';

let mimeTypes={};
if(typeof window!=='undefined'){
  try{
    const response=await fetch('/media-types.json');
    if(response.ok)mimeTypes=await response.json();
  }catch{}
}

export function previewable(file){
  return ['image','video','music'].includes(kind(file.name).glyph);
}
export function previewLabel(file){
  return {video:'播放视频',music:'播放音频',image:'查看图片'}[kind(file.name).glyph];
}
export function deviceProfile(ua,touch=0){
  if(/iPad|iPhone|iPod/i.test(ua)||(/Macintosh/i.test(ua)&&touch>1))return 'ios';
  return /Android/i.test(ua)?'android':'desktop';
}
export function fileTitle(file){
  if(!previewable(file))return el('strong','filename',file.name);
  const button=el('button','filename preview-trigger',file.name);
  button.type='button';
  button.title='预览 '+file.name;
  button.onclick=()=>showPreview(file);
  return button;
}

function nativePlayer(url,device,video){
  if(device==='android'){
    const link=el('a','viewer-link','用本机播放器打开');
    link.href='intent://'+url.host+url.pathname+'#Intent;scheme='+url.protocol.slice(0,-1)+';action=android.intent.action.VIEW;type='+(video?'video/*':'audio/*')+';S.browser_fallback_url='+encodeURIComponent(url.href)+';end';
    return link;
  }
  if(device==='ios'){
    const link=el('a','viewer-link','用 VLC 播放');
    link.href='vlc-x-callback://x-callback-url/stream?url='+encodeURIComponent(url.href);
    link.title='使用已安装的 VLC';
    return link;
  }
}

export function tryNativeVideoPlayer(media,device){
  if(device!=='ios'||typeof media.webkitEnterFullscreen!=='function')return;
  try{media.webkitEnterFullscreen();}catch{
    // Safari may need metadata before opening its native player.
    if(!media.readyState)media.addEventListener('loadedmetadata',()=>{
      if(media.isConnected&&!media.webkitDisplayingFullscreen){
        try{media.webkitEnterFullscreen();}catch{/* Continue inline. */}
      }
    },{once:true});
  }
}
export function showPreview(file){
  const glyph=kind(file.name).glyph, video=glyph==='video', playable=video||glyph==='music';
  const id=encodeURIComponent(file.id), url=new URL('/media/'+id,location.href);
  const device=deviceProfile(navigator.userAgent,navigator.maxTouchPoints);
  const dialog=el('dialog','media-viewer');
  dialog.setAttribute('aria-label','预览 '+file.name);
  const surface=el('div','viewer-surface'+(video?' viewer-surface-video':''));
  const close=el('button','viewer-close');
  close.type='button';
  close.setAttribute('aria-label','关闭预览');close.append(icon('close'));
  close.onclick=()=>dialog.close();
  const media=el(video?'video':playable?'audio':'img','viewer-media');
  if(playable){media.controls=true;media.preload='metadata';if(video)media.playsInline=true;}
  else media.alt=file.name;
  const footer=el('div','viewer-foot');
  footer.append(el('span','viewer-name',file.name));
  if(playable){
    const external=nativePlayer(url,device,video);
    if(external){external.onclick=()=>media.pause();footer.append(external);}
  }
  const download=el('a','viewer-link','下载原文件');download.href='/download/'+id;
  footer.append(download);
  const status=el('p','viewer-error');
  status.setAttribute('role','status');status.hidden=true;
  let closed=false, failed=false;
  const fail=message=>{
    if(closed)return;
    footer.hidden=false;
    failed=true;status.textContent=message;status.hidden=false;media.hidden=true;
  };
  media.onerror=()=>{
    if(closed)return;
    fail('当前浏览器无法预览此文件，可下载原文件。');
  };
  media.onloadedmetadata=()=>{if(!closed&&!failed){status.hidden=true;media.hidden=false;}};
  surface.append(media,status,footer,close);
  dialog.append(surface);
  dialog.onclick=e=>{
    if(e.target===dialog||e.target===surface)dialog.close();
  };
  dialog.onclose=()=>{
    closed=true;media.onerror=null;media.onloadedmetadata=null;
    if(playable){media.pause();media.removeAttribute('src');media.load();}
    dialog.remove();
  };
  document.body.append(dialog);dialog.showModal();
  const play=()=>{
    footer.hidden=video&&device!=='desktop';
    failed=false;status.hidden=true;media.hidden=false;
    media.src=url.href;
    if(video)tryNativeVideoPlayer(media,device);
    if(playable)media.play().catch(()=>{});
  };
  const mime=mimeTypes[file.name.split('.').pop().toLowerCase()];
  if(playable&&device!=='desktop'&&mime&&!media.canPlayType(mime)){
    const platform=device==='ios'?'苹果设备':'安卓设备';
    fail('这台'+platform+'的浏览器未声明支持此格式，可用本机播放器或下载原文件。');
    const attempt=el('button','viewer-link','尝试播放');
    attempt.type='button';attempt.onclick=()=>{attempt.remove();play();};
    footer.prepend(attempt);
  }else play();
}
