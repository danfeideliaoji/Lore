import test from 'node:test';
import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {mkdtemp,readFile,mkdir} from 'node:fs/promises';
import path from 'node:path';
import readline from 'node:readline';
import {fileURLToPath} from 'node:url';

test('Agent HTTP loop saves once, deduplicates, updates controls and restores after restart',
 {skip:!(process.env.LORE_BROWSER_BINARY ?? process.env.STORY_STUDIO_BROWSER_BINARY),timeout:30000}, async t=>{
  await mkdir('.tmp-studio-browser',{recursive:true});
  const root=await mkdtemp(path.resolve('.tmp-studio-browser/agent-only-'));
  const child=spawn(process.execPath,[fileURLToPath(new URL('../studio-browser-harness.mjs',import.meta.url))],{
   windowsHide:true,stdio:['pipe','pipe','pipe'],env:{...process.env,LORE_BROWSER_ROOT:root}
  });
  let address,diagnostics='';
  child.stderr.on('data',value=>{diagnostics+=value;});
  t.after(async()=>{
   if(child.exitCode!==null)return;
   const exited=once(child,'exit');
   if(address)await fetch(address+'/test/stop',{method:'POST'}).catch(()=>{});
   else child.stdin.write('stop\n');
   await exited;
  });
  const lines=readline.createInterface({input:child.stdout});
  const meta=await new Promise((resolve,reject)=>{
   child.once('error',reject);child.once('exit',code=>reject(Error(`Harness exited ${code}: ${diagnostics}`)));
   lines.once('line',line=>{try{resolve(JSON.parse(line));}catch(error){reject(error);}});
  });
  address=meta.url;
  const get=async route=>{const response=await fetch(address+route);assert.ok(response.ok,route);return response.json();};
  const post=async(route,body)=>{
   const response=await fetch(address+route,{method:'POST',...(body?{headers:{'Content-Type':'application/json'},body:JSON.stringify(body)}:{})});
   assert.ok(response.ok,`${route}: ${await response.clone().text()}`);return response;
  };
  let session=await get('/api/session');
  const form=new FormData();form.append('card',new Blob([await readFile(meta.fixture)],{type:'application/json'}),'card.json');
  form.append('project_id',session.project.id);form.append('story_id',session.memory.story_id);form.append('expected_turn_id','0');
  assert.ok((await fetch(address+'/api/card/upload',{method:'POST',body:form})).ok);
  session=await get('/api/session');
  assert.ok(!('turn_mode' in session.llm));
  const saveSkills=async skills=>{
   const doc=await get('/api/project');
   const fields={title:doc.title,description:doc.description,outline:doc.outline,characters:doc.characters,chapters:doc.chapters,skills};
   const response=await fetch(address+'/api/project',{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({project_id:doc.id,revision:doc.revision,fields})});
   assert.ok(response.ok,await response.clone().text());return response.json();
  };
  const skills=[{id:'http-lore',name:'检索操作',description:'核查世界设定',content:'完整操作说明'.repeat(400)+'HTTP-SKILL-END',enabled:true},
   {id:'http-disabled',name:'关闭的 Skill',description:'',content:'HTTP-SKILL-DISABLED',enabled:false}];
  await saveSkills(skills);assert.equal((await get('/api/session')).memory.turn_id,0);
  const action={action:'把铜钥匙交给柳寒衣，去后山旧屋。',request_id:'same-id',story_id:session.memory.story_id,expected_turn_id:0};
  const first=await (await post('/api/action',action)).json();
  assert.ok(first.turn.trace.calls[0].thinking.includes('模拟接口公开文本'));
  assert.ok(first.turn.trace.lore_query.includes('钥匙'));assert.equal(first.turn.trace.entries_scanned,2);
  assert.ok(!first.turn.trace.calls[0].request.includes('synthetic-browser-key'));
  const duplicate=await (await post('/api/action',action)).json();
  assert.deepEqual(duplicate.turn,first.turn);assert.equal(first.turn.execution.model_calls,1);
  assert.equal((await get('/test/status')).calls,1);
  assert.equal((await get('/test/status')).selectedSkillObserved,true);assert.equal((await get('/test/status')).disabledSkillObserved,false);
  assert.ok(first.turn.trace.calls[0].request.includes('HTTP-SKILL-END'));
  await post('/api/config',{api_base:session.llm.api_base,model:session.llm.model,planning_enabled:false,max_turn_calls:2});
  await saveSkills(skills.map(skill=>({...skill,enabled:false})));
  await post('/api/action',{...action,action:'继续观察旧屋。',request_id:'second-id',expected_turn_id:1});
  const before=await get('/api/memory');assert.equal(before.turn_id,2);assert.ok(before.plan);
  assert.equal((await get('/test/status')).calls,2);
  assert.equal((await get('/test/status')).selectedSkillObserved,false);
  await post('/test/restart');
  assert.deepEqual(await get('/api/memory'),before);assert.equal((await get('/test/status')).calls,2);
  session=await get('/api/session');assert.equal(session.llm.max_turn_calls,2);assert.equal(session.llm.planning_enabled,false);assert.equal(session.is_configured,true);
  assert.deepEqual((await get('/api/project')).skills,skills.map(skill=>({...skill,enabled:false})));
  await saveSkills([]);assert.equal(((await get('/api/project')).skills||[]).length,0);
  assert.deepEqual((await (await post('/api/action',action)).json()).turn,first.turn);assert.equal((await get('/test/status')).calls,2);
  assert.ok(session.history[0].trace.calls[0].thinking.includes('模拟接口公开文本'));assert.equal(session.history[1].trace.calls[0].thinking,'');
  assert.ok(!JSON.stringify(session).includes('synthetic-browser-key'));
  const main = session;
  const branch = async change => {
    const current = await get('/api/session');
    await post('/api/branches', {project_id:current.project.id, story_id:current.memory.story_id,
      revision:current.branch_revision, ...change});
    return get('/api/session');
  };
  const fork = await branch({op:'fork',turn:1,name:'另一条路'});
  assert.notEqual(fork.memory.story_id, main.memory.story_id);
  const staleBranch = await fetch(address+'/api/branches',{method:'POST',headers:{'Content-Type':'application/json'},
    body:JSON.stringify({project_id:main.project.id, story_id:fork.memory.story_id, revision:main.branch_revision,
      op:'rename',id:main.memory.story_id,name:'旧页面'})});
  assert.equal(staleBranch.status,409);
  assert.deepEqual(fork.history, main.history.slice(0,1));
  const stale = await fetch(address+'/api/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(action)});
  assert.equal(stale.status,409);
  await post('/api/action',{action:'沿河下山。',request_id:'river',story_id:fork.memory.story_id,expected_turn_id:1});
  const river = await get('/api/session');
  assert.ok(!river.history[1].trace.calls[0].request.includes('继续观察旧屋。'));
  await post('/test/restart');
  assert.deepEqual((await get('/api/session')).history,river.history);
  const restored = await branch({op:'switch',id:main.memory.story_id});
  assert.deepEqual(restored.history,main.history);
  assert.deepEqual(restored.memory,main.memory);
  await branch({op:'rename',id:fork.memory.story_id,name:'河边'});
  assert.equal((await branch({op:'delete',id:fork.memory.story_id})).branches.length,1);
  await post('/api/config',{api_base:session.llm.api_base,model:session.llm.model,clear_api_key:true});
  await post('/test/restart');session=await get('/api/session');assert.equal(session.is_configured,false);assert.equal(session.llm.max_turn_calls,2);
 });
