// Synthetic, disposable roots only; never reads ordinary cards, keys or stories.
import http from 'node:http';
import { spawn } from 'node:child_process';
import { mkdtemp, mkdir, writeFile, readFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import path from 'node:path';
import assert from 'node:assert/strict';
import { readActionStream } from '../internal/studio/assets/action-stream.mjs';

const artifact = path.resolve('artifacts/studio-streaming-20261027'); await mkdir(artifact,{recursive:true});
const root = await mkdtemp(path.join(tmpdir(),'studio-streaming-'));
const fixture = path.join(root,'card.json');
await writeFile(fixture,JSON.stringify({data:{name:'柳寒衣 · 流式验收',description:'合成角色，仅用于隔离验收。',first_mes:'山门前，柳寒衣等待你的行动。\n'+('月色照着旧屋，林间传来轻微的风声。\n'.repeat(24))}}));
const listen = s => new Promise(resolve=>s.listen(0,'127.0.0.1',()=>resolve(s.address().port)));
const read = async r => { let s='';for await(const b of r)s+=b;return s; };
let mode='auto',calls=0,finished=0,cancelled=0,release=null,child,lose=false,reasoningReplay=false;
const frames=[];
const send=(res,delta,finish=null)=>res.write(`data: ${JSON.stringify({choices:[{index:0,delta,finish_reason:finish}]})}\n\n`);
const mock=http.createServer(async(req,res)=>{
 try {
  const input=JSON.parse(await read(req));calls++;const thisMode=mode;
  if(!input.stream){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({choices:[{message:{role:'assistant',content:'合成摘要，旧屋线索仍待查明。'},finish_reason:'stop'}]}));return;}
  if(thisMode==='unsupported'){res.writeHead(400).end(JSON.stringify({error:{message:'stream unsupported'}}));return;}
  res.setHeader('Content-Type','text/event-stream');res.flushHeaders();
  const repair=input.messages.some(m=>m.role==='tool');
  if(repair){reasoningReplay=input.messages.some(m=>m.role==='assistant'&&m.reasoning_content==='合成公开思考：观察当前场景。');if(!reasoningReplay){res.destroy();return;}}
  send(res,{role:'assistant',...(thisMode==='no-thinking'?{}:{reasoning_content:thisMode==='overflow'?'思'.repeat(30000):thisMode==='failure'?'未提交回合专用标记':'合成公开思考：观察当前场景。'}),...(repair?{}:{content:'柳寒衣接过钥匙，'})});
  frames.push({event:'first_delta',at:Date.now(),call:calls,mode:thisMode});
  // Browser acceptance can pause the repair response after the first tool
  // receipt, making its progress and retained prose inspectable on screen.
  if(thisMode==='gated'||(thisMode==='repair-gated'&&repair))await new Promise(resolve=>{release=resolve;res.once('close',()=>{cancelled++;resolve()})});
  release=null;if(res.destroyed)return;
  if(thisMode==='failure'){send(res,{},'length');res.end('data: [DONE]\n\n');finished++;return;}
  if(!repair)send(res,{content:'将它收进衣袖。她站在旧屋门前，等你决定下一步。'});
  const hasKey=input.messages[0].content.includes('"钥匙":"柳寒衣"');
  const submission=repair?{plan_update:{mode:'replace_document',markdown:'## 安排\n调查旧屋。'}}:{state_changes:hasKey?[]:[{kind:'inventory',key:'钥匙',value:'柳寒衣'}],...(['repair','repair-gated'].includes(thisMode)?{}:{plan_update:{mode:'replace_document',markdown:'## 安排\n调查旧屋。'}})};
  const args=JSON.stringify(submission),middle=Math.floor(args.length/2);
  send(res,{tool_calls:[{index:0,function:{arguments:args.slice(0,middle)}}]});
  send(res,{tool_calls:[{index:0,id:`call-${calls}`,type:'function',function:{name:'submit_interactive_turn',arguments:args.slice(middle)}}]});
  send(res,{},'tool_calls');res.end('data: [DONE]\n\n');finished++;frames.push({event:'finished',at:Date.now(),call:calls});
 }catch(error){res.destroy(error);}
});
const mockPort=await listen(mock),reservation=http.createServer(),appPort=await listen(reservation);await new Promise(r=>reservation.close(r));
const binary=path.resolve((process.env.LORE_BROWSER_BINARY ?? process.env.STORY_STUDIO_BROWSER_BINARY)||'bin/Lore.exe');
async function start(){child=spawn(binary,[],{windowsHide:true,cwd:process.cwd(),stdio:['ignore','ignore','pipe'],env:{...process.env,LORE_OPEN_BROWSER:'false',PORT:String(appPort),LORE_PROJECT_ROOT:path.join(root,'projects'),LORE_STORY_ROOT:path.join(root,'stories'),LORE_WORLD_BOOK_ROOT:path.join(root,'worldbooks'),LORE_CARD_PATH:fixture,LORE_WORLD_BOOK_ID:'',LLM_API_BASE:`http://127.0.0.1:${mockPort}`,LLM_MODEL:'synthetic-stream',LLM_API_KEY:'synthetic-only',LLM_THINKING_MODE:'',LORE_PLANNING_ENABLED:'true',LORE_MAX_TURN_CALLS:'5'}});child.stderr.on('data',b=>process.stderr.write(b));child.on('error',e=>console.error(e));for(let i=0;i<100;i++){try{if((await fetch(`http://127.0.0.1:${appPort}/api/session`)).ok)return;}catch{}await new Promise(r=>setTimeout(r,100));}throw Error('isolated Lore did not start');}
async function stop(){if(child&&child.exitCode===null){const end=new Promise(r=>child.once('exit',r));child.kill();await end;}}
await start();
const proxy=http.createServer(async(req,res)=>{
 if(req.url==='/test/status'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({root,appPort,mode,calls,finished,cancelled,gated:Boolean(release),reasoningReplay,frames}));return;}
 if(req.url==='/test/mode'&&req.method==='POST'){mode=await read(req);res.end(mode);return;}
 if(req.url==='/test/release'&&req.method==='POST'){release?.();res.end('released');return;}
 if(req.url==='/test/lose'&&req.method==='POST'){lose=true;res.end('armed');return;}
 if(req.url==='/test/restart'&&req.method==='POST'){await stop();await start();res.end('restarted');return;}
 if(req.url==='/test/stop'&&req.method==='POST'){res.end('stopped');setTimeout(()=>void shutdown(),100);return;}
 if(req.url==='/test/mobile'){res.setHeader('Content-Type','text/html; charset=utf-8');res.end('<!doctype html><title>390 × 844 手机流式验收</title><style>body{margin:20px;background:#333;color:white;font:14px sans-serif}iframe{width:390px;height:844px;border:0}</style><p>隔离合成验收 · 390 × 844 CSS viewport</p><iframe title="手机故事工作台" src="/"></iframe>');return;}
 const upstream=http.request({hostname:'127.0.0.1',port:appPort,path:req.url,method:req.method,headers:req.headers},response=>{
  res.writeHead(response.statusCode,response.headers);res.flushHeaders();
  const drop=req.url==='/api/action'&&lose;if(drop)lose=false;
  if(!drop){response.pipe(res);return;}
  let buffer='';response.setEncoding('utf8');response.on('data',part=>{buffer+=part;let i;while((i=buffer.indexOf('\n\n'))>=0){const frame=buffer.slice(0,i+2);buffer=buffer.slice(i+2);if(frame.startsWith('event: committed')){res.destroy();return;}res.write(frame);}});response.on('end',()=>res.end());
 });req.pipe(upstream);upstream.on('error',()=>res.destroy());res.on('close',()=>upstream.destroy());
});
const proxyPort=await listen(proxy),url=`http://127.0.0.1:${proxyPort}`;
const metadata={url,root,fixture,binary,appPort,mockPort};await writeFile(path.join(artifact,'server.json'),JSON.stringify(metadata,null,2));console.log(JSON.stringify(metadata));
async function shutdown(){release?.();await stop();proxy.closeAllConnections();mock.closeAllConnections();proxy.close();mock.close();}
process.once('SIGINT',()=>void shutdown());process.once('SIGTERM',()=>void shutdown());
const api=async(route,body)=>{const r=await fetch(url+route,body===undefined?{}:{method:'POST',body});if(!r.ok)throw Error(`${route}: ${r.status}`);return r;};
const session=async()=>await(await api('/api/session')).json();
async function action(request,observe=()=>{}){const response=await fetch(url+'/api/action',{method:'POST',headers:{'Content-Type':'application/json',Accept:'text/event-stream'},body:JSON.stringify(request)});assert.equal(response.status,200);const events=[];await readActionStream(response,request,e=>{events.push(e);observe(e)});return events;}
async function fresh(id){const s=await session();return{request_id:id,action:'交出钥匙',story_id:s.memory.story_id,expected_turn_id:s.memory.turn_id};}
if(!process.argv.includes('--serve')){
 const evidence=[];
 try{
  await api('/test/mode','gated');const req=await fresh('first');let signal;const seen=new Promise(r=>signal=r);const active=action(req,e=>{if(e.type==='text_delta')signal()});await seen;assert.equal((await session()).history?.length||0,0);assert.equal(finished,0);evidence.push({check:'first_delta_before_finish_and_commit',pass:true,calls,finished});await api('/test/release','');assert.equal((await active).at(-1).type,'committed');assert.equal((await session()).history.length,1);
  const before=calls;assert.equal((await action(req))[0].data.replayed,true);assert.equal(calls,before);evidence.push({check:'idempotent_replay',pass:true});
  await api('/test/mode','failure');const failed=await action(await fresh('failed'));assert.equal(failed.at(-1).type,'failed');assert.equal((await session()).history.length,1);evidence.push({check:'failed_preview_not_published',pass:true});
  // Restart the story so planning must be initialized and actually repaired.
  let s=await session();await api('/api/restart',JSON.stringify({project_id:s.project.id,story_id:s.memory.story_id}));
  await api('/test/mode','repair');const repair=await action(await fresh('repair'));assert.equal(repair.at(-1).type,'committed');assert.ok(repair.some(e=>e.type==='tool_result'&&!e.data.ready));assert.ok(reasoningReplay);evidence.push({check:'reasoning_tool_replay',pass:true});
  await api('/test/mode','no-thinking');const plain=await action(await fresh('plain'));assert.ok(!plain.some(e=>e.type==='thinking_delta'));assert.equal(plain.at(-1).type,'committed');
  await api('/test/mode','overflow');const limited=await action(await fresh('limited'));assert.ok(limited.some(e=>e.type==='preview_truncated'));assert.equal(limited.at(-1).type,'committed');
  await api('/test/mode','auto');await api('/test/lose','');const lost=await fresh('lost');await assert.rejects(action(lost));assert.ok((await session()).history.some(t=>t.request_id==='lost'));const lostCalls=calls;await action(lost);assert.equal(calls,lostCalls);evidence.push({check:'lost_committed_readback_replay',pass:true});
  const saved = await session();
  await api('/test/restart', '');
  const restored = await session();
  assert.deepEqual(restored.history, saved.history);
  evidence.push({check:'restart_restores_canonical_history',pass:true});

  // Completed turns retain public model diagnostics. Failed previews and credentials stay out.
  const traceFor = id => restored.history.find(turn => turn.request_id === id).trace;
  assert.equal(traceFor('repair').calls[0].thinking, '合成公开思考：观察当前场景。');
  assert.equal(traceFor('plain').calls[0].thinking, '');
  assert.ok(!JSON.stringify(restored).includes('synthetic-only'));
  const journal = await readFile(path.join(root, 'projects', saved.project.id, 'stories', 'story.db'));
  assert.ok(!journal.includes('未提交回合专用标记'));
  assert.ok(!journal.includes('synthetic-only'));
  evidence.push({check:'saved_diagnostics_without_credentials_or_failed_previews',pass:true});
  await writeFile(path.join(artifact,'http-acceptance.json'),JSON.stringify({pass:true,root,evidence,calls,finished,reasoningReplay,frames},null,2));console.log('HTTP streaming acceptance PASS');
 }finally{await shutdown();}
}
