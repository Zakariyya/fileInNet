import {el,icon,typeIcon,bytes,parallelUploads,uploadListUpdates,uploadFile} from './common.js';

export function setupUploadQueue(refresh,notify){
  const $=id=>document.getElementById(id);
  let pending=[], sharing=false;
  let paintPending=false;
  function schedulePendingPaint(){
    if(paintPending)return;
    paintPending=true;
    requestAnimationFrame(()=>{paintPending=false;renderPending();});
  }
  function renderPending() {
    $('queue').hidden = !pending.length;
    $('queue-title').textContent = '待共享文件（' + pending.length + '）';
    $('share').disabled = sharing;
    $('share').textContent = sharing ? '正在共享…' : '共享文件';
    $('pending-list').replaceChildren(...pending.map(item => {
      const row = el('div','pending'), data = el('div','file-data');
      data.append(el('strong','filename',item.file.name),el('div','metadata',bytes(item.file.size) + (item.error ? ' · ' + item.error : '')));
      if (item.progress !== null) {
        const bar = el('progress');
        bar.max = 100; bar.value = item.progress;
        bar.setAttribute('aria-label',item.file.name+' 共享进度');
        data.append(bar);
      }
      row.append(typeIcon(item.file.name),data);
      if (!sharing) {
        const remove=el('button','icon-btn');
        remove.setAttribute('aria-label','取消选择 '+item.file.name);
        remove.title='取消选择';
        remove.append(icon('close'));
        remove.onclick=()=>{pending=pending.filter(p=>p!==item);renderPending();};
        row.append(remove);
      }
      return row;
    }));
  }
  function enqueue(selected) {
    for (const file of selected) pending.push({ file, progress:null, error:'' });
    renderPending();
  }
  $('share').onclick = async () => {
    if (sharing || !pending.length) return;
    sharing = true;
    const batch = [...pending];
    const updates=uploadListUpdates(refresh);
    let successes = 0;
    renderPending();
    try {
      await parallelUploads(batch,async item=>{
        item.error = ''; item.progress = 0;
        renderPending();
        try {
          await uploadFile(item.file, progress => { item.progress=progress; schedulePendingPaint(); });
          successes++;
          updates.published();
          pending = pending.filter(p => p !== item);
          renderPending();
        } catch (err) { item.error = err.message; item.progress = null; }
      });
      await updates.finish();
    } finally {
      sharing = false;
      renderPending();
      notify('已共享 ' + successes + ' 个文件' + (successes < batch.length ? '，失败的文件可重试' : ''));
    }
  };
  return {enqueue,get busy(){return sharing;}};
}

