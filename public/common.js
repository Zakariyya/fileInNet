export function icon(name) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg','svg');
  const use = document.createElementNS(svg.namespaceURI,'use');
  use.setAttribute('href','/icons.svg#' + name);
  svg.setAttribute('aria-hidden','true');
  svg.append(use);
  return svg;
}
export function el(tag, className, content) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (content !== undefined) node.textContent = content;
  return node;
}
export function bytes(value) {
  const units = ['B','KB','MB','GB','TB'];
  let i = 0;
  while (value >= 1024 && i < units.length - 1) { value /= 1024; i++; }
  return new Intl.NumberFormat('zh-CN',{maximumFractionDigits:1}).format(value) + ' ' + units[i];
}
const types = [
    ['图片','image','jpg jpeg jfif png gif avif webp heic heif bmp tiff svg raw dng'],
    ['视频','video','mp4 mkv mov m4v avi webm flv wmv mpg mpeg 3gp ts'],
    ['音乐','music','mp3 wav flac m4a aac ogg opus aiff wma alac'],
    ['文档','file','pdf doc docx xls xlsx ppt pptx txt md csv epub pages numbers key rtf odt ods']
  ];
export function filterQuery(category,search,page){
  const q=new URLSearchParams({page,q:search});
  const type=types.find(([label])=>label===category);
  if(type)q.set('ext',type[2]);
  if(category==='其他'){q.set('ext',types.map(t=>t[2]).join(' '));q.set('invert','1');}
  return q;
}
export function kind(name) {
  const ext = name.includes('.') ? name.split('.').pop().toLowerCase() : '';
  for (const [label, glyph, extensions] of types) if (extensions.split(' ').includes(ext)) return {label,glyph};
  return {label:'其他',glyph:'file'};
}
export function typeIcon(name) {
  const {glyph} = kind(name);
  const badge = el('span','type-icon ' + glyph);
  badge.append(icon(glyph));
  return badge;
}
export async function api(url, options) {
  const response = await fetch(url,{cache:'no-store', ...options});
  if (!response.ok) throw Error((await response.json().catch(() => ({}))).error || '请求失败，请重试');
  return response.status === 204 ? null : response.json();
}
export function createPager(nav, render) {
  const previous = el('button','secondary','上一页');
  const next = el('button','secondary','下一页');
  const position = el('span');
  position.setAttribute('aria-live','polite');
  nav.append(previous,position,next);
  let page = 1;
  let pages=1;
  previous.onclick = () => { if(page>1){page--;render();} };
  next.onclick = () => { if(page<pages){page++;render();} };
  return {
    get page(){return page;},
    reset(){page=1;},
    update(result){
      page=result.page;pages=result.pages;
      position.textContent='第 '+page+' / '+pages+' 页';
      previous.disabled=page===1;next.disabled=page===pages;
      nav.hidden=pages<=1;
    }
  };
}
// Coalesce nearby completions without delaying visibility until the last upload.
export function uploadListUpdates(refresh) {
  let timer;
  return {
    published() {
      if(timer!==undefined)return;
      timer=setTimeout(()=>{timer=undefined;refresh();},200);
    },
    finish() {
      clearTimeout(timer);
      timer=undefined;
      return refresh();
    }
  };
}
const uploadConcurrency = 6;

export async function parallelUploads(items, send) {
  let next=0;
  async function worker(){
    while(next<items.length){const index=next++;await send(items[index],index);}
  }
  await Promise.all(Array.from({length:Math.min(uploadConcurrency,items.length)},worker));
}
let activeTransfers=0;
const transferWaiters=[];
async function withTransferSlot(send){
  if(activeTransfers < uploadConcurrency)activeTransfers++;
  else await new Promise(resolve=>transferWaiters.push(resolve));
  try{return await send();}
  finally{const next=transferWaiters.shift();if(next)next();else activeTransfers--;}
}
function sendBody(method,url,body,headers,progress){
  return withTransferSlot(()=>new Promise((resolve,reject)=>{
    const xhr=new XMLHttpRequest();
    xhr.open(method,url);
    xhr.setRequestHeader('Content-Type','application/octet-stream');
    for(const [key,value] of Object.entries(headers))xhr.setRequestHeader(key,value);
    xhr.upload.onprogress=e=>progress(e.loaded);
    xhr.onload=()=>{
      if(xhr.status>=200&&xhr.status<300)return resolve();
      let message;
      try{message=JSON.parse(xhr.responseText).error;}catch{}
      reject(Object.assign(Error(message||'上传失败，请重试'),{status:xhr.status}));
    };
    xhr.onerror=()=>reject(Error('连接中断，请重试'));
    xhr.send(body);
  }));
}
async function retryPart(send){
  for(let attempt=0;;attempt++){
    try{return await send();}
    catch(err){
      if(attempt>=2 || (err.status>=400&&err.status<500&&err.status!==409))throw err;
      await new Promise(resolve=>setTimeout(resolve,400*(attempt+1)));
    }
  }
}
export async function uploadFile(file,onProgress){
  const device=document.getElementById('device-label').value.trim()||detectedDevice();
  if(file.size<16*1024*1024){
    return sendBody('POST','/api/files',file,{'X-Upload-Device':encodeURIComponent(device),'X-File-Name':encodeURIComponent(file.name)},
      n=>onProgress(file.size?Math.round(100*n/file.size):100));
  }
  const session=await api('/api/uploads',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({name:file.name,size:file.size,device})});
  const url='/api/uploads/'+session.id, size=session.partBytes, count=Math.ceil(file.size/size);
  let next=0,confirmed=0,failed;
  const pending=new Map();
  async function worker(){
    while(!failed && next<count){
      const index=next++,part=file.slice(index*size,Math.min(file.size,(index+1)*size));
      const report=n=>{
        pending.set(index,n);
        onProgress(Math.min(99,Math.floor(100*(confirmed+[...pending.values()].reduce((a,b)=>a+b,0))/file.size)));
      };
      try{
        await retryPart(()=>{report(0);return sendBody('PUT',url+'/'+index,part,{},report);});
        confirmed+=part.size;
      }catch(err){failed=err;}
      finally{pending.delete(index);}
    }
  }
  try{
    await Promise.all(Array.from({length:Math.min(uploadConcurrency,count)},worker));
    if(failed)throw failed;
    await retryPart(()=>api(url+'/complete',{method:'POST'}));
    onProgress(100);
  }catch(err){
    await api(url,{method:'DELETE'}).catch(()=>{});
    throw err;
  }
}
function detectedDevice() {
  const ua=navigator.userAgent;
  if (/iPad/i.test(ua) || (/Macintosh/i.test(ua) && navigator.maxTouchPoints>1)) return 'iPad';
  if (/iPhone/i.test(ua)) return 'iPhone';
  if (/Android/i.test(ua)) return /Mobile/i.test(ua) ? '安卓手机' : '安卓平板';
  return /Mobile/i.test(ua) ? '手机' : '电脑';
}
export function setupDeviceLabel() {
  const field=document.getElementById('device-label');
  const automatic=detectedDevice();
  field.placeholder=automatic;
  try { field.value=localStorage.getItem('jinchuan-device-label') || ''; } catch {}
  field.addEventListener('input',()=>{
    try { localStorage.setItem('jinchuan-device-label',field.value.trim()); } catch {}
  });
}
export function deviceBadge(file) {
  const badge=el('span','device-badge',file.device || '来源未知');
  badge.title='上传设备：'+badge.textContent;
  return badge;
}





