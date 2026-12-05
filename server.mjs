
import express from 'express';
import {registerUploads} from './chunks.mjs';
import QRCode from 'qrcode';
import { createWriteStream } from 'node:fs';
import { mkdir, mkdtemp, lstat, readFile, readdir, rename, rm, stat, writeFile } from 'node:fs/promises';
import { networkInterfaces } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { pipeline } from 'node:stream/promises';
import { randomUUID } from 'node:crypto';
import { spawn } from 'node:child_process';

const root = path.dirname(fileURLToPath(import.meta.url));
if (process.platform === 'win32') {
  const launcher = spawn(path.join(root, '近传.exe'), [], { detached: true, stdio: 'ignore' });
  launcher.once('spawn', () => { launcher.unref(); process.exit(0); });
  launcher.once('error', err => { console.error(err.message); process.exit(1); });
  await new Promise(() => {});
}
const store = path.resolve(process.env.FILE_STORE || path.join(root, 'storage'));
const port = Number(process.env.PORT || 8787);
const uuid = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/;
const interfaces = Object.entries(networkInterfaces()).flatMap(([name, entries]) =>
  entries.filter(item => item.family === 'IPv4' && !item.internal && !item.address.startsWith('169.254.'))
    .map(item => ({ name, address: item.address }))
);
const physical = interfaces.filter(item => !/virtual|vethernet|vpn|docker|wsl|vmware|vbox|tailscale|tun\d|utun/i.test(item.name));
const address = process.env.LAN_IP || physical[0]?.address;
if (address && !interfaces.some(item => item.address === address)) throw new Error('LAN_IP 必须是本机的 IPv4 地址');
const origin = address ? `http://${address}:${port}` : null;
const hosts = new Set(['localhost', '127.0.0.1', address].filter(Boolean).map(ip => `${ip}:${port}`));
const app = express();
app.disable('x-powered-by');
app.use((req, res, next) => {
  if (!hosts.has(req.headers.host)) return res.sendStatus(403);
  if (['POST','DELETE'].includes(req.method) && req.headers.origin && req.headers.origin !== `http://${req.headers.host}`) return res.sendStatus(403);
  res.set('X-Content-Type-Options', 'nosniff');
  res.set('Referrer-Policy', 'no-referrer');
  if (req.path.startsWith('/api/')) res.set('Cache-Control', 'no-store');
  next();
});

await mkdir(store, { recursive: true });
async function metadata(id) {
  if (!uuid.test(id)) throw Object.assign(new Error('文件不存在'), { status: 404 });
  return JSON.parse(await readFile(path.join(store, id, 'meta.json'), 'utf8'));
}
function diskName(name) {
  const clean=name.replace(/[<>:"/\\|?*\x00-\x1f]/g,'_').replace(/[ .]+$/,'');
  return !clean || /^(CON|PRN|AUX|NUL|CONIN\$|CONOUT\$|(?:COM|LPT)[1-9¹²³]) *(?:\.|$)/i.test(clean) ? '_'+clean : clean;
}
for(const entry of await readdir(store,{withFileTypes:true})){
  if(!entry.isDirectory()||!uuid.test(entry.name))continue;
  const dir=path.join(store,entry.name), old=path.join(dir,'content');
  const exists=p=>lstat(p).catch(e=>{if(e.code!=='ENOENT')throw e;return null});
  const legacy=await exists(old);if(!legacy)continue;
  if(!legacy.isFile())throw Error('旧副本不是普通文件：'+old);
  const folder=path.join(dir,'files'), target=path.join(folder,diskName((await metadata(entry.name)).name));
  await mkdir(folder,{recursive:true});
  if(!(await lstat(folder)).isDirectory()||await exists(target))throw Error('共享副本目标路径冲突：'+target);
  await rename(old,target);
}
function localDesktop(req) {
  const peer = req.socket.remoteAddress;
  return peer === '127.0.0.1' || peer === address;
}
registerUploads(app,store,diskName);
app.get('/api/info', (req, res) => res.json({ origin, canOpenFolder: localDesktop(req) }));
app.post('/api/files/:id/folder', async (req, res) => {
  if (!localDesktop(req) || req.get('X-Jinchuan-Action') !== 'open-folder') return res.sendStatus(403);
  await metadata(req.params.id);
  const child = spawn(process.platform === 'darwin' ? 'open' : 'xdg-open',
    [path.join(store,req.params.id,'files')],{stdio:'ignore'});
  child.once('error', () => res.status(500).json({error:'无法打开文件夹'}));
  child.once('spawn', () => { child.unref(); res.sendStatus(204); });
});
let decoded=new Map(), signature='',revision=0;
async function catalog(){
  const entries=await readdir(store,{withFileTypes:true}),rows=[],current=new Map();
  for(const entry of entries){
    const id=entry.name;
    if(!entry.isDirectory()||!uuid.test(id))continue;
    try{
      const dir=path.join(store,id),info=await lstat(path.join(dir,'meta.json'),{bigint:true});
      if(!info.isFile())continue;
      const stamp=[info.ino,info.mtimeNs,info.size].join(':');
      let item=decoded.get(id);
      if(item?.stamp!==stamp)item={stamp,f:await metadata(id)};
      if(item.f.id!==id)continue;
      const data=await lstat(path.join(dir,'files',diskName(item.f.name)));
      if(!data.isFile())continue;
      rows.push({...item.f,size:data.size});current.set(id,item);
    }catch(err){if(err.code!=='ENOENT'&&err.code!=='ENOTDIR'&&!(err instanceof SyntaxError))throw err;}
  }
  rows.sort((a,b)=>b.created-a.created||b.id.localeCompare(a.id));
  const key=JSON.stringify(rows);
  if(key!==signature){signature=key;revision++;}
  decoded=current;return {rows,ids:new Set(current.keys()),totalBytes:rows.reduce((n,f)=>n+f.size,0),rev:revision};
}app.get('/api/files', async (req,res)=>{
  const {rev,rows,totalBytes}=await catalog();
  if(req.query.page===undefined)return res.json(rows);
  const query=String(req.query.q||'').trim().toLowerCase();
  const exts=new Set(String(req.query.ext||'').split(' ').filter(Boolean));
  const key=f=>String(f.created).padStart(16,'0')+'-'+f.id;
  const bounded=req.query.ceiling ? rows.filter(f=>key(f)<=req.query.ceiling) : rows;
  const matched=(req.query.batch==='1'?bounded:rows).filter(f=>{
    const n=f.name.toLowerCase(),ext=n.includes('.')?n.split('.').pop():'';
    return n.includes(query)&&(!exts.size || exts.has(ext)!==(req.query.invert==='1'));
  });
  const pages=Math.max(1,Math.ceil(matched.length/10));
  const page=Math.min(pages,Math.max(1,Number.parseInt(req.query.page)||1));
  let start=(page-1)*10;
  if(req.query.before){start=matched.findIndex(f=>key(f)<req.query.before);if(start<0)start=matched.length;}
  const items=matched.slice(start,start+10);
  res.json({items,page,pages,total:rows.length,totalBytes,matched:matched.length,top:rows.length?key(rows[0]):'',covered:bounded.length,
    nextBefore:start+10<matched.length?key(items.at(-1)):'',revision:rev});
});
app.post('/api/files/present',express.urlencoded({extended:false,limit:'16kb'}),async(req,res)=>{
  const {ids}=await catalog();res.json([].concat(req.body.id||[]).filter(id=>ids.has(id)));
});
app.post('/api/files', async (req, res) => {
  if (req.headers['content-type'] !== 'application/octet-stream') return res.sendStatus(415);
  let name;
  try { name = decodeURIComponent(req.headers['x-file-name'] || ''); } catch { return res.sendStatus(400); }
  if (!name || name.length > 255 || /[\\/\x00-\x1f\x7f]/.test(name)) return res.status(400).json({ error: '文件名无效' });
  const id = randomUUID();
  const temp = await mkdtemp(path.join(store, '.upload-'));
  try {
    await mkdir(path.join(temp,'files'));
    const body = path.join(temp,'files',diskName(name));
    await pipeline(req, createWriteStream(body, { flags: 'wx' }));
    let device='';
    try{device=decodeURIComponent(req.get('X-Upload-Device')||'').trim()}catch{}
    if([...device].length>40||/[\r\n\0]/.test(device))device='';
    const file = { id, name, device, size: (await stat(body)).size, created: Date.now() };
    await writeFile(path.join(temp, 'meta.json'), JSON.stringify(file));
    await rename(temp, path.join(store, id));
    res.status(201).json(file);
  } finally {
    await rm(temp, { recursive: true, force: true });
  }
});
app.get('/api/files/:id', async (req, res) => res.json(await metadata(req.params.id)));
app.get(['/api/shared/qr','/api/upload/qr'], async (req, res) => {
  if (!origin) return res.status(503).json({ error: '请连接局域网后重启程序' });
  res.type('png').send(await QRCode.toBuffer(origin + '/shared.html', {width:320, margin:4}));
});
app.get('/api/files/:id/qr', async (req, res) => {
  const file = await metadata(req.params.id);
  if (!origin) return res.status(503).json({ error: '请连接局域网后重启程序' });
  res.type('png').send(await QRCode.toBuffer(`${origin}/receive/${file.id}`, { width: 320, margin: 4 }));
});
const mediaTypes=JSON.parse(await readFile(path.join(root,'public','media-types.json'),'utf8'));
app.get('/media/:id',async(req,res)=>{
  const f=await metadata(req.params.id);
  const type=mediaTypes[path.extname(f.name).slice(1).toLowerCase()];
  if(typeof type!=='string')return res.sendStatus(415);
  res.set({'Content-Type':type,'Content-Disposition':'inline',"Content-Security-Policy":"sandbox; default-src 'none'; style-src 'unsafe-inline'"});
  res.sendFile(path.join(store,f.id,'files',diskName(f.name)),{dotfiles:'allow'});
});
app.get('/download/:id', async (req, res, next) => {
  const file = await metadata(req.params.id);
  res.type('application/octet-stream').download(path.join(store,file.id,'files',diskName(file.name)), file.name, err => { if (err) next(err); });
});
app.delete('/api/files/:id', async (req, res) => {
  const file = await metadata(req.params.id);
  const retired = path.join(store, '.deleted-' + file.id);
  await rename(path.join(store, file.id), retired);
  await rm(retired, { recursive: true, force: true });
  res.sendStatus(204);
});
app.get('/receive/:id', (req, res) => res.sendFile(path.join(root, 'public', 'receive.html')));
app.use(express.static(path.join(root, 'public')));
app.use((err, req, res, next) => {
  if (res.headersSent) return next(err);
  const status = err.code === 'ENOENT' ? 404 : err.code === 'ENOSPC' ? 507 : err.status || 500;
  if (status >= 500) console.error(err.message);
  res.status(status).json({ error: status === 404 ? '文件已移除或链接无效' : status === 507 ? '电脑磁盘空间不足' : '操作失败，请重试' });
});

for (const ip of new Set(['127.0.0.1', address].filter(Boolean))) {
  const server = app.listen(port, ip, () => console.log(`${ip === '127.0.0.1' ? '本机' : '局域网'}  http://${ip}:${port}`));
  server.requestTimeout = 0; // Large uploads can take several minutes over Wi-Fi.
  server.on('error', err => { console.error(err.message); process.exit(1); });
}
console.log('文件存储目录  ' + store);











