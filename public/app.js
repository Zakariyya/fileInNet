import {fileTitle} from './media-preview.js';
import {setupUploadQueue} from './upload-queue.js';
import {icon,el,bytes,filterQuery,typeIcon,api,createPager,setupDeviceLabel,deviceBadge} from './common.js';
setupDeviceLabel();
const $ = id => document.getElementById(id);
let canOpenFolder = false;
let files = [], category = '全部', origin = '', qrUrl = '', toastTimer, revision = 0;
function toast(text) {
  $('toast').textContent = text;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => $('toast').textContent = '', 3500);
}
async function copy(value) {
  try {
    if (navigator.clipboard && window.isSecureContext) await navigator.clipboard.writeText(value);
    else {
      const field = el('textarea');
      field.value = value;
      (document.querySelector('dialog[open]') || document.body).append(field);
      field.select();
      const ok = document.execCommand('copy');
      field.remove();
      if (!ok) throw Error();
    }
    toast('链接已复制');
  } catch { window.prompt('请复制以下链接', value); }
}
function button(glyph, label, action, text = false) {
  const btn = el('button',text ? 'send-btn' : 'icon-btn');
  btn.title = label;
  btn.setAttribute('aria-label',label);
  btn.append(icon(glyph));
  if (text) btn.append(label);
  btn.onclick = action;
  return btn;
}
function showQR(file) {
  displayQR({
    path: file ? '/receive/' + file.id : '/shared.html',
    image: file ? '/api/files/' + file.id + '/qr' : '/api/shared/qr',
    title: file ? '发送到手机 / iPad' : '扫码传文件',
    help: '连接同一局域网，用手机或 iPad 相机扫码。',
    caption: file ? file.name : '可多选上传到电脑，也可勾选共享文件下载。'
  });
}
function displayQR({path,image,title,help,caption}) {
  if (!origin) return toast('请先连接局域网，然后重启程序');
  qrUrl = origin + path;
  $('qr-name').textContent = caption;
  $('qr-title').textContent = title;
  $('qr-help').textContent = help;
  const img = new Image();
  img.alt = '用手机或 iPad 相机扫描此二维码';
  img.onerror = () => $('qr-box').textContent = '二维码加载失败，可复制下方链接';
  img.src = image;
  $('qr-box').replaceChildren(img);
  $('qr-dialog').showModal();
}
async function removeFile(file, control) {
  if(control.disabled)return;
  control.disabled=true;
  try { await api('/api/files/' + encodeURIComponent(file.id),{method:'DELETE'}); await refresh(); }
  catch (err) { toast(err.message); }
  finally { control.disabled=false; }
}
const pager=createPager(document.getElementById('pager'),refresh);
function renderFiles(result) {
  const rows = files.map(file => {
    const row = el('div','file-row'), data = el('div','file-data'), actions = el('div','row-actions');
    data.append(fileTitle(file),el('div','metadata',bytes(file.size) + ' · ' + new Date(file.created).toLocaleString('zh-CN',{hour12:false})));
    data.lastElementChild.append(deviceBadge(file));
    const download = el('a','icon-btn');
    download.href = '/download/' + file.id;
    download.title = '下载文件';
    download.setAttribute('aria-label','下载 ' + file.name);
    download.append(icon('download'));
    actions.append(button('qr','发送到手机 / iPad',() => showQR(file),true),download);
    if (canOpenFolder) actions.append(button('folder','打开所在文件夹',async () => {
      try {
        await api('/api/files/'+file.id+'/folder',{method:'POST',headers:{'X-Jinchuan-Action':'open-folder'}});
      } catch (err) { toast(err.message); }
    },true));
    const remove=button('trash','删除共享副本',event => removeFile(file,event.currentTarget));
    remove.title='删除共享副本（直接删除）';
    actions.append(remove);
    row.append(typeIcon(file.name),data,actions);
    return row;
  });
  $('files').replaceChildren(...rows);
  $('count').textContent = result.total;
  $('total').textContent = '共 ' + result.total + ' 个文件 · ' + bytes(result.totalBytes);
  $('empty').hidden = files.length > 0;
  $('empty-title').textContent = result.total ? '没有匹配的文件' : '还没有共享文件';
  $('empty-help').textContent = result.total ? '试试其他分类或搜索词' : '添加文件后，即可在这里下载或扫码发送';
}
async function refresh() {
  const current = ++revision;
  try {
    const [info,list] = await Promise.all([api('/api/info'),api('/api/files?'+filterQuery(category,document.getElementById('search').value,pager.page))]);
    if (current !== revision) return;
    origin = info.origin;
    canOpenFolder = info.canOpenFolder === true;
    files = list.items; pager.update(list);
    $('origin').textContent = origin || '未检测到局域网地址';
    $('copy-origin').disabled = !origin;
    $('transfer-qr').disabled = !origin;
    $('status').textContent = origin ? '局域网就绪' : '仅本机';
    $('status').classList.toggle('live',!!origin);
    renderFiles(list);
  } catch {
    if (current !== revision) return;
    $('status').textContent = '连接中断';
    $('status').classList.remove('live');
    if (!files.length) {
      $('empty-title').textContent = '暂时无法读取文件';
      $('empty-help').textContent = '请确认电脑上的传输程序正在运行';
    }
  }
}
const queue=setupUploadQueue(refresh,toast);
$('choose').onclick = () => $('picker').click();
$('picker').onchange = e => { queue.enqueue(e.target.files); e.target.value = ''; };
const drop = $('drop');
drop.ondragover = e => { e.preventDefault(); drop.classList.add('drag'); };
drop.ondragleave = e => { if (!drop.contains(e.relatedTarget)) drop.classList.remove('drag'); };
drop.ondrop = e => { e.preventDefault(); drop.classList.remove('drag'); queue.enqueue(e.dataTransfer.files); };
$('search').oninput = () => { pager.reset(); refresh(); };
document.querySelectorAll('.tabs button').forEach(btn => btn.onclick = () => {
  document.querySelector('.tabs [aria-pressed=true]').setAttribute('aria-pressed','false');
  btn.setAttribute('aria-pressed','true');
  category = btn.textContent; pager.reset();
  refresh();
});
$('copy-origin').onclick = () => copy(origin);
$('copy-link').onclick = () => copy(qrUrl);
document.querySelector('.dialog-close').onclick = () => $('qr-dialog').close();
window.addEventListener('focus',refresh);
setInterval(() => { if (!document.hidden && !queue.busy) refresh(); },10000);
refresh();

$('transfer-qr').onclick = () => showQR();






