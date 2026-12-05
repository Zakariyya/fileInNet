// Integration properties against the shipped HTML and JS. All HTTP is fulfilled
// in this test, including DELETE; the user's library is never opened.
const assert = require('node:assert/strict');
const {readFile} = require('node:fs/promises');
const path = require('node:path');
const {execFileSync} = require('node:child_process');
const {chromium, devices} = require('playwright-core');

async function check(browser, profile, width, video) {
  const page = await browser.newPage({...devices[profile], viewport:{width,height:820}});
  const files = [{id:'v', name:'sample.webm', size:video.length, created:2},
    {id:'i', name:'sample.png', size:68, created:1}];
  let deletions=0, dialogs=0;
  page.on('dialog', async d => {dialogs++; await d.dismiss()});
  await page.route('**/*', async route=>{
    const url=new URL(route.request().url());
    const key=url.pathname.slice(1);
    if(key==='api/files')return route.fulfill({json:{items:files,page:1,pages:1,
      total:files.length,matched:files.length,revision:deletions+1,covered:files.length,top:''}});
    if(key==='api/files/v' && route.request().method()==='DELETE'){
      deletions++;files.splice(files.findIndex(f=>f.id==='v'),1);
      return route.fulfill({status:204});
    }
    if(key==='media/v')return route.fulfill({contentType:'video/webm',body:video});
    if(key==='media/i')return route.fulfill({contentType:'image/png',body:Buffer.from(
      'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+j+i8AAAAASUVORK5CYII=','base64')});
    if(!/^[\w.-]+$/.test(key))throw Error('Unexpected route '+key);
    const types={js:'text/javascript',html:'text/html',svg:'image/svg+xml',css:'text/css',json:'application/json'};
    return route.fulfill({contentType:types[key.split('.').pop()],body:await readFile(path.join(__dirname,'../public',key))});
  });
  try {
    await page.goto('http://localhost/shared.html');
    assert.deepEqual(await page.locator('.tabs button').allTextContents(),['全部','图片','视频','音乐','文档','其他']);
    await page.locator('#mobile-picker').setInputFiles({name:'pending.txt',mimeType:'text/plain',buffer:Buffer.from('test')});
    assert(await page.locator('#share').isVisible());
    for(const [name,tag] of [['sample.webm','video'],['sample.png','img']]){
      await page.getByRole('button',{name,exact:true}).tap();
      const media=page.locator('dialog '+tag);
      if(tag==='video'){
        await page.waitForFunction(()=>document.querySelector('video')?.readyState>=2);
        assert.equal(await page.evaluate(()=>!!document.fullscreenElement),false);
        assert(await page.locator('.viewer-foot').isHidden());
      }
      await media.tap();
      const box=await media.boundingBox();
      await page.touchscreen.tap(box.x+box.width/2,box.y/2);
      await page.locator('.media-viewer').waitFor({state:'detached'});
    }
    const row=page.locator('.swipe-file').first();
    await row.scrollIntoViewIfNeeded();
    assert.equal(await row.evaluate(e=>e.scrollLeft),0);
    const box=await row.boundingBox(), cdp=await page.context().newCDPSession(page);
    const touch=(type,x)=>cdp.send('Input.dispatchTouchEvent',{type,touchPoints:x===undefined?[]:[{x,y:box.y+box.height/2}]});
    const x=box.x+box.width*.8;
    await touch('touchStart',x);
    for(let i=1;i<=8;i++){await touch('touchMove',x-i*14);await page.waitForTimeout(16)}
    await touch('touchEnd');
    await page.waitForFunction(()=>document.querySelector('.swipe-file').scrollLeft>=65);
    assert.equal(deletions,0);
    await row.locator('.swipe-delete').tap();
    await page.getByRole('button',{name:'sample.webm',exact:true}).waitFor({state:'detached'});
    assert.equal(deletions,1);assert.equal(dialogs,0);
  } finally { await page.context().close() }
}

(async()=>{
  const video=execFileSync('ffmpeg',['-loglevel','error','-f','lavfi','-i','color=s=96x64:d=2','-c:v','libvpx','-f','webm','pipe:1']);
  const browser=await chromium.launch({executablePath:process.env.CHROME_PATH});
  try{
    for(const [profile,width] of [['Pixel 7',360],['iPad (gen 7)',768],['iPad (gen 7)',1024]])await check(browser,profile,width,video);
    console.log('Passed 3 touch profiles');
  }finally{await browser.close()}
})().catch(e=>{console.error(e);process.exitCode=1});
