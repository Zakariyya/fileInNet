import test from 'node:test';
import assert from 'node:assert/strict';
import {deviceProfile,previewable,previewLabel,tryNativeVideoPlayer} from './public/media-preview.js';
import {parallelUploads,kind,filterQuery} from './public/common.js';

test('upload scheduling covers each index once with at most six in flight',async()=>{
 for(const length of [0,1,5,6,7,17,63]){
  let active=0,peak=0;
  const items=Array.from({length},(_,i)=>i),done=[];
  await parallelUploads(items,async(value,index)=>{
   assert.equal(value,index);peak=Math.max(peak,++active);
   await new Promise(resolve=>setImmediate(resolve));
   done.push(index);active--;
  });
  assert.equal(peak,Math.min(length,6));
  assert.deepEqual(done.sort((a,b)=>a-b),items);
 }
});
test('every declared category extension agrees with its filter and preview action',()=>{
 for(const [category,playable] of [['图片',true],['视频',true],['音乐',true],['文档',false]]){
  for(const ext of filterQuery(category,'',1).get('ext').split(' ')){
   const file={name:'样本.'+ext.toUpperCase()};
   assert.equal(kind(file.name).label,category);
   assert.equal(previewable(file),playable);
  }
 }
});

test('iPad desktop UA, Android, desktop and audio are handled separately',()=>{
 assert.equal(deviceProfile('Mozilla Macintosh Safari',5),'ios');
 assert.equal(deviceProfile('Mozilla iPhone',1),'ios');
 assert.equal(deviceProfile('Android Chrome',1),'android');
 assert.equal(deviceProfile('Macintosh Chrome',0),'desktop');
 assert.equal(previewable({name:'music.AIFF'}),true);
 assert.equal(previewLabel({name:'music.AIFF'}),'播放音频');
});
test('native playback or inline fallback without browser fullscreen',()=>{
 const calls=[];
 const media={readyState:1,webkitEnterFullscreen(){calls.push('native')},requestFullscreen(){calls.push('browser')}};
 tryNativeVideoPlayer(media,'ios');
 tryNativeVideoPlayer(media,'android');
 tryNativeVideoPlayer({requestFullscreen:media.requestFullscreen},'ios');
 tryNativeVideoPlayer({...media,webkitEnterFullscreen(){throw Error('denied')}},'ios');
 assert.deepEqual(calls,['native']);
});
