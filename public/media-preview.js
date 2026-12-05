import {el,icon,kind} from './common.js';

export function previewable(file){
  return ['image','video'].includes(kind(file.name).glyph);
}

export function fileTitle(file){
  if(!previewable(file))return el('strong','filename',file.name);
  const button=el('button','filename preview-trigger',file.name);
  button.type='button';
  button.title='预览 '+file.name;
  button.onclick=()=>showPreview(file);
  return button;
}

function nativePlayer(url){
  if(/Android/i.test(navigator.userAgent)){
    const link=el('a','viewer-link','用本机播放器打开');
    link.href='intent://'+url.host+url.pathname+'#Intent;scheme='+url.protocol.slice(0,-1)+';action=android.intent.action.VIEW;type=video/*;S.browser_fallback_url='+encodeURIComponent(url.href)+';end';
    return link;
  }
  if(/iPad|iPhone|iPod/.test(navigator.userAgent)||(/Macintosh/.test(navigator.userAgent)&&navigator.maxTouchPoints>1)){
    const link=el('a','viewer-link','用 VLC 播放');
    link.href='vlc-x-callback://x-callback-url/stream?url='+encodeURIComponent(url.href);
    link.title='使用已安装的 VLC';
    return link;
  }
}

export function showPreview(file){
  const video=kind(file.name).glyph==='video';
  const url=new URL('/media/'+encodeURIComponent(file.id),location.href);
  const dialog=el('dialog','media-viewer');
  dialog.setAttribute('aria-label','预览 '+file.name);
  const close=el('button','viewer-close');
  close.setAttribute('aria-label','关闭预览');close.append(icon('close'));
  close.onclick=()=>dialog.close();
  const media=el(video?'video':'img','viewer-media');
  if(video){media.controls=true;media.playsInline=true;media.preload='metadata';}
  else media.alt=file.name;
  const footer=el('div','viewer-foot');
  footer.append(el('span','viewer-name',file.name));
  if(video){
    const external=nativePlayer(url);
    if(external){external.onclick=()=>media.pause();footer.append(external);}
  }
  const download=el('a','viewer-link','下载原文件');download.href='/download/'+file.id;
  footer.append(download);
  const error=el('p','viewer-error','当前设备无法预览此文件，可下载原文件。');
  error.hidden=true;media.onerror=()=>{error.hidden=false;media.hidden=true;};
  dialog.append(media,error,footer,close);
  dialog.onclick=e=>{if(e.target===dialog)dialog.close();};
  dialog.onclose=()=>{
    media.onerror=null;
    if(video){media.pause();media.removeAttribute('src');media.load();}
    dialog.remove();
  };
  document.body.append(dialog);dialog.showModal();media.src=url.href;
  if(video)media.play().catch(()=>{});
}
