import express from 'express';
import { randomUUID } from 'node:crypto';
import { mkdir,open,writeFile,rename,rm,stat } from 'node:fs/promises';
import path from 'node:path';

export function registerUploads(app,store,diskName){
  const sessions=new Map(), partBytes=4*1024*1024;
  async function remove(s){
    s.cancelled=true;
    if(!s.active){sessions.delete(s.id);await rm(s.dir,{recursive:true,force:true});}
  }
  const timer=setInterval(()=>{
    for(const s of sessions.values())if(!s.active&&Date.now()-s.used>30*60000)remove(s).catch(console.error);
  },60000);
  timer.unref();
  app.post('/api/uploads',express.json({limit:'8kb'}),async(req,res)=>{
    const {name,size,device=''}=req.body||{};
    if(typeof name!=='string'||!name||name.length>255||/[\\/\r\n\0]/.test(name)||!Number.isSafeInteger(size)||size<1||size>2**40)return res.sendStatus(400);
    const id=randomUUID(),dir=path.join(store,'.parts-'+id);
    await mkdir(dir);
    try{
      await mkdir(path.join(dir,'files'));
      const file=path.join(dir,'files',diskName(name));
      await writeFile(file,'',{flag:'wx'});
      sessions.set(id,{id,dir,file,name,size,device:typeof device==='string'?device.slice(0,40):'',parts:new Map(),active:0,used:Date.now()});
      res.status(201).json({id,partBytes});
    }catch(err){await rm(dir,{recursive:true,force:true});throw err;}
  });
  app.put('/api/uploads/:id/:index',async(req,res)=>{
    const s=sessions.get(req.params.id),i=Number(req.params.index);
    if(!s||s.cancelled||s.finishing)return res.sendStatus(404);
    if(!Number.isSafeInteger(i)||i<0||i>=Math.ceil(s.size/partBytes))return res.sendStatus(400);
    if(s.parts.has(i))return res.sendStatus(s.parts.get(i)?204:409);
    s.parts.set(i,false);s.active++;
    let fd,n=0;
    try{
      fd=await open(s.file,'r+');
      const expected=Math.min(partBytes,s.size-i*partBytes);
      for await(const data of req){
        if(n+data.length>expected)throw Error('分片过长');
        for(let p=0;p<data.length;){
          const {bytesWritten}=await fd.write(data,p,data.length-p,i*partBytes+n);
          if(!bytesWritten)throw Error('写入失败');
          p+=bytesWritten;n+=bytesWritten;
        }
      }
      await fd.close();fd=null;
      if(n!==expected)throw Error('分片不完整');
      s.parts.set(i,true);res.sendStatus(204);
    }catch(err){s.parts.delete(i);throw err;}
    finally{try{await fd?.close();}finally{s.active--;s.used=Date.now();if(s.cancelled)await remove(s);}}
  });
  app.post('/api/uploads/:id/complete',async(req,res)=>{
    const id=req.params.id,s=sessions.get(id);
    if(!s){
      if(/^[\da-f-]{36}$/.test(id)&&await stat(path.join(store,id,'meta.json')).catch(()=>null))return res.sendStatus(204);
      return res.sendStatus(404);
    }
    if(s.active||s.cancelled||s.parts.size!==Math.ceil(s.size/partBytes))return res.sendStatus(409);
    s.finishing=true;s.active++;
    try{
      if((await stat(s.file)).size!==s.size)return res.sendStatus(409);
      const f={id,name:s.name,size:s.size,device:s.device,created:Date.now()};
      await writeFile(path.join(s.dir,'meta.json'),JSON.stringify(f));
      await rename(s.dir,path.join(store,id));sessions.delete(id);res.status(201).json(f);
    }finally{s.active--;s.finishing=false;if(s.cancelled)await remove(s);}
  });
  app.delete('/api/uploads/:id',async(req,res)=>{
    const s=sessions.get(req.params.id);if(s)await remove(s);res.sendStatus(204);
  });
}
