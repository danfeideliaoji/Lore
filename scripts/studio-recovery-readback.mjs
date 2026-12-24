// Read-only acceptance of an existing isolated story; no model is configured.
import assert from 'node:assert/strict';
import http from 'node:http';
import path from 'node:path';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {readFile,readdir,writeFile} from 'node:fs/promises';
import {createHash} from 'node:crypto';

const root=path.resolve(process.argv[2]);
assert(root.startsWith(path.resolve('.tmp-studio-browser')+path.sep),'Use an isolated acceptance directory');
const digest=value=>createHash('sha256').update(value).digest('hex');
async function hashes(dir){
  const result={};
  for(const entry of await readdir(dir,{withFileTypes:true})){
    const name=path.join(dir,entry.name);
    if(entry.isDirectory())Object.assign(result,await hashes(name));
    else if(entry.name==='story.db')result[path.relative(root,name)]=digest(await readFile(name));
  }
  return result;
}
let child;
async function stop(){if(child&&child.exitCode===null){const exited=once(child,'exit');child.kill();await exited;}}
async function snapshot(){
  const reservation=http.createServer();await new Promise(resolve=>reservation.listen(0,'127.0.0.1',resolve));const port=reservation.address().port;await new Promise(resolve=>reservation.close(resolve));
  child=spawn(path.resolve((process.env.LORE_BROWSER_BINARY ?? process.env.STORY_STUDIO_BROWSER_BINARY)||'bin/Lore.exe'),[],{windowsHide:true,stdio:['ignore','ignore','ignore'],env:{...process.env,LORE_OPEN_BROWSER:'false',PORT:String(port),LLM_API_BASE:'http://127.0.0.1:9',LLM_MODEL:'readback-no-model',LLM_API_KEY:'',LLM_THINKING_MODE:'',LORE_PROJECT_ROOT:path.join(root,'projects'),LORE_STORY_ROOT:path.join(root,'stories'),LORE_WORLD_BOOK_ROOT:path.join(root,'worldbooks'),LORE_CARD_PATH:'',LORE_WORLD_BOOK_ID:''}});
  try{
    for(let i=0;i<60;i++){
      try{const response=await fetch(`http://127.0.0.1:${port}/api/session`,{signal:AbortSignal.timeout(2000)});if(response.ok){const session=await response.json();assert.equal(session.is_configured,false);return {history:session.history,memory:session.memory,project:session.project};}}
      catch(error){if(child.exitCode!==null)throw new Error(`Readback service exited ${child.exitCode}`);if(error.code==='ERR_ASSERTION')throw error;}
      await new Promise(resolve=>setTimeout(resolve,100));
    }
    throw new Error('Readback service startup timed out');
  }finally{await stop();}
}
const before=await hashes(path.join(root,'projects'));
const first=await snapshot();const second=await snapshot();
assert.deepEqual(second,first);assert.deepEqual(await hashes(path.join(root,'projects')),before);
const result={status:'PASS',turns:first.memory.turn_id,independent_starts:2,no_model_configured:true,snapshots_equal:true,journals_unchanged:true,journal_hashes:before,summary:first.memory.summary,at:new Date().toISOString()};
await writeFile(path.join(root,'recovery-readback.json'),JSON.stringify(result,null,2));console.log(JSON.stringify(result));
