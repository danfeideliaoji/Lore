import test from 'node:test';
import assert from 'node:assert/strict';
import { ProjectClient } from '../assets/project-client.mjs';

function fixture() {
 const a='p_'+'a'.repeat(32), b='p_'+'b'.repeat(32);
 const documents=new Map([[a,{id:a,title:'作品甲',description:'',outline:'',characters:[],chapters:[],revision:'v1',primary_character:null,memory:{}}],[b,{id:b,title:'作品乙',description:'',outline:'',characters:[],chapters:[],revision:'v1',primary_character:null,memory:{}}]]);
 let current=a, loseSave=false, loseCreate=false, loseDelete=false, conflict=false, creates=0, deletes=0;
 const storage=new Map();const local={getItem:k=>storage.get(k)||null,setItem:(k,v)=>storage.set(k,v),removeItem:k=>storage.delete(k)};
 const story={snapshot:()=>({connected:true,pending:null,recoveryRequired:false,working:false,session:{project:{id:current},memory:{busy:false,story_id:'story-'+current,turn_id:0}}}),refresh:async()=>true,
 async json(path,options={}) {
  const body=options.body?JSON.parse(options.body):{};
  if(path==='/api/projects'&&!options.method)return {current_id:current,items:[...documents.values()].map(d=>({id:d.id,title:d.title}))};
  if(path==='/api/project/worldbooks')return {books:[]};
  if(path==='/api/project'&&!options.method)return structuredClone(documents.get(current));
  if(path==='/api/project'&&options.method==='DELETE') {
   assert.equal(body.project_id,current);assert.equal(body.story_id,'story-'+current);assert.equal(body.revision,documents.get(current).revision);assert.equal(body.expected_turn_id,0);
   deletes++;documents.delete(current);current=[...documents.keys()][0];
   if(loseDelete)throw Error('删除响应丢失');return structuredClone(documents.get(current));
  }
  if(path==='/api/project'&&options.method==='PUT') {
   if(conflict||body.revision!==documents.get(current).revision)throw Object.assign(Error('版本冲突'),{status:409});
   documents.set(current,{...documents.get(current),...body.fields,revision:'v2'});
   if(loseSave)throw Error('响应丢失');return structuredClone(documents.get(current));
  }
  if(path==='/api/projects'&&options.method==='POST') {
   if(!documents.has(body.id)){creates++;documents.set(body.id,{id:body.id,title:body.title,description:'',outline:'',characters:[],chapters:[],revision:'v1',memory:{}})}
   if(loseCreate)throw Error('创建响应丢失');return structuredClone(documents.get(body.id));
  }
  if(path==='/api/project/open'){current=body.project_id;return structuredClone(documents.get(current))}
  throw Error(path);
 }};
 return {a,b,story,storage:local,documents,selectOther:id=>current=id,setLoseSave:()=>loseSave=true,setLoseCreate:()=>loseCreate=true,setLoseDelete:()=>loseDelete=true,setConflict:()=>conflict=true,creates:()=>creates,deletes:()=>deletes};
}

test('deleting a work requires confirmation, preserves cancelled drafts and reconciles a lost response',async()=>{
 const f=fixture();let approved=false,confirmed;
 const model=new ProjectClient({story:f.story,storage:f.storage,confirmDelete:async state=>{confirmed=state;return approved}});
 await model.load();model.edit({outline:'未保存的大纲'});
 assert.equal(await model.deleteCurrent(),false);assert.equal(f.deletes(),0);assert.equal(model.snapshot().draft.outline,'未保存的大纲');assert.ok(confirmed.dirty);
 approved=true;f.setLoseDelete();
 assert.equal(await model.deleteCurrent(),true);assert.equal(f.deletes(),1);assert.equal(model.snapshot().document.id,f.b);assert.equal(model.snapshot().dirty,false);
 assert.equal(f.storage.getItem('lore.project-draft.v1.'+f.a),null);
});

test('deletion rechecks identity after confirmation and never deletes a different work',async()=>{
 const f=fixture();const model=new ProjectClient({story:f.story,storage:f.storage,confirmDelete:async()=>{f.selectOther(f.b);return true}});
 await model.load();assert.equal(await model.deleteCurrent(),false);assert.equal(f.deletes(),0);assert.equal(f.documents.size,2);
});

test('updated primary character summary does not replace unsaved project fields',async()=>{
 const f=fixture(),model=new ProjectClient({story:f.story,storage:f.storage});await model.load();model.edit({outline:'未保存大纲'});
 model.observeSession({session:{project:{id:f.a},card:{name:'编辑后的主角色',description_preview:'新设定'},memory:{turn_id:0}}});
 assert.equal(model.snapshot().document.primary_character.name,'编辑后的主角色');assert.equal(model.snapshot().draft.outline,'未保存大纲');assert.equal(model.snapshot().document.revision,'v1');assert.ok(model.snapshot().dirty);
});

test('busy, pending and recovery states block delete confirmation and preserve drafts',async()=>{
 for(const block of [{working:true},{pending:{}},{recoveryRequired:true},{connected:false},{session:{project:{id:'p_'+'a'.repeat(32)},memory:{busy:true}}}]){
  const f=fixture();let confirmations=0;const model=new ProjectClient({story:f.story,storage:f.storage,confirmDelete:async()=>{confirmations++;return true}});
  await model.load();model.edit({outline:'保留草稿'});const original=f.story.snapshot;f.story.snapshot=()=>({...original(),...block});
  assert.equal(await model.deleteCurrent(),false);assert.equal(confirmations,0);assert.equal(f.deletes(),0);assert.equal(model.snapshot().draft.outline,'保留草稿');
 }
});

test('manual outline, characters and chapters save together without changing story facts',async()=>{
 const f=fixture(), model=new ProjectClient({story:f.story,storage:f.storage});await model.load();
 model.edit({title:'改名后的作品甲',outline:'寻找玉佩',characters:[{name:'小雨',description:'守门人'}],chapters:[{id:'c1',title:'第一章',content:'手写正文'}]});
 assert.equal(await model.save(),true);assert.equal(model.snapshot().dirty,false);assert.equal(f.documents.get(f.a).chapters[0].content,'手写正文');assert.equal(model.snapshot().catalog.find(d=>d.id===f.a).title,'改名后的作品甲');
 assert.equal(await model.open(f.b),true);assert.equal(model.snapshot().draft.outline,'');
});

test('saving an outline preserves existing characters and chapters without editing them',async()=>{
 const f=fixture(),model=new ProjectClient({story:f.story,storage:f.storage});
 const existing={characters:[{name:'小雨',description:'守门人'}],chapters:[{id:'c1',title:'第一章',content:'手写正文'}]};
 Object.assign(f.documents.get(f.a),structuredClone(existing));
 await model.load();
 model.edit({outline:'寻找玉佩'});
 assert.equal(await model.save(),true);
 const saved=f.documents.get(f.a);
 assert.equal(saved.outline,'寻找玉佩');
 assert.deepEqual(saved.characters,existing.characters);
 assert.deepEqual(saved.chapters,existing.chapters);
});

test('page reload restores an unsaved manuscript and keeps its original version on conflict',async()=>{
 const f=fixture(),first=new ProjectClient({story:f.story,storage:f.storage});await first.load();first.edit({outline:'本地未保存大纲',chapters:[{id:'draft',title:'草稿章',content:'不能因刷新丢失的正文'}]});
 f.documents.set(f.a,{...f.documents.get(f.a),outline:'其他标签已修改',revision:'v3'});
 const restored=new ProjectClient({story:f.story,storage:f.storage});await restored.load();
 assert.equal(restored.snapshot().draft.chapters[0].content,'不能因刷新丢失的正文');assert.equal(restored.snapshot().document.revision,'v1');
 assert.equal(await restored.save(),false);assert.equal(f.documents.get(f.a).outline,'其他标签已修改');assert.equal(restored.snapshot().dirty,true);
});

test('opening another work after reload restores that work cached manuscript',async()=>{
 const f=fixture(),a=new ProjectClient({story:f.story,storage:f.storage});await a.load();a.edit({chapters:[{id:'draft',title:'尚未保存',content:'甲作品的本地手稿'}]});
 f.selectOther(f.b);const reloaded=new ProjectClient({story:f.story,storage:f.storage});await reloaded.load();assert.equal(reloaded.snapshot().document.id,f.b);
 assert.equal(await reloaded.open(f.a),true);assert.equal(reloaded.snapshot().draft.chapters[0].content,'甲作品的本地手稿');assert.equal(reloaded.snapshot().dirty,true);
});
test('conflicts and declined discard preserve the complete draft',async()=>{
 const f=fixture(),model=new ProjectClient({story:f.story,storage:f.storage,confirmDiscard:async()=>false});await model.load();model.edit({outline:'未保存'});f.setConflict();
 assert.equal(await model.save(),false);assert.equal(model.snapshot().draft.outline,'未保存');assert.equal(await model.open(f.b),false);assert.equal(model.snapshot().document.id,f.a);
});
test('lost successful saves and creates are confirmed before retrying with another identity',async()=>{
 const f=fixture(),model=new ProjectClient({story:f.story,storage:f.storage,uuid:()=> '1'.repeat(32)});await model.load();model.edit({outline:'已保存但响应丢失'});f.setLoseSave();
 assert.equal(await model.save(),true);assert.equal(model.snapshot().document.revision,'v2');f.setLoseCreate();
 assert.equal(await model.create('新作品'),true);assert.equal(f.creates(),1);assert.equal(model.snapshot().document.title,'新作品');
});

test('Skill selection and full text survive draft restore, save confirmation and conflicts',async()=>{
 const f=fixture();
 const first=new ProjectClient({story:f.story,storage:f.storage});await first.load();
 const skills=[{id:'lore',name:'世界书检索',description:'核查设定时',content:'读取操作全文'.repeat(1000),enabled:true}];
 first.edit({skills});
 const reloaded=new ProjectClient({story:f.story,storage:f.storage});await reloaded.load();
 assert.deepEqual(reloaded.snapshot().draft.skills,skills);assert.ok(reloaded.snapshot().dirty);
 f.setLoseSave();assert.equal(await reloaded.save(),true);assert.deepEqual(f.documents.get(f.a).skills,skills);
 reloaded.edit({skills:[{...skills[0],enabled:false}]});f.setConflict();
 assert.equal(await reloaded.save(),false);assert.equal(reloaded.snapshot().draft.skills[0].enabled,false);assert.ok(reloaded.snapshot().dirty);
});

test('empty Skill drafts are cached and a precise save error preserves authoring progress',async()=>{
 const f=fixture(),model=new ProjectClient({story:f.story,storage:f.storage});await model.load();
 model.edit({skills:[{id:'new',name:'',description:'草稿',content:'',enabled:false}]});
 const restored=new ProjectClient({story:f.story,storage:f.storage});await restored.load();
 assert.equal(restored.snapshot().draft.skills.length,1);assert.equal(await restored.save(),false);
 assert.match(restored.snapshot().error,/名称/);assert.equal(restored.snapshot().draft.skills[0].description,'草稿');
 assert.equal(f.documents.get(f.a).skills,undefined);
});

test('discard confirmation rechecks the connection and active work before writing', async t => {
 for (const mode of ['busy', 'changed-work']) {
  for (const method of ['open', 'create', 'bindBook']) {
   await t.test(`${mode}/${method}`, async () => {
    const f = fixture();
    let blocked = false, writes = 0;
    const snapshot = f.story.snapshot;
    f.story.snapshot = () => ({...snapshot(), working: blocked});
    const request = f.story.json;
    f.story.json = async (path, options = {}) => {
     if (options.method) writes++;
     return request(path, options);
    };
    const model = new ProjectClient({story: f.story, storage: f.storage, confirmDiscard: async () => {
     if (mode === 'busy') blocked = true;
     else f.selectOther(f.b);
     return true;
    }});
    await model.load();
    model.edit({outline: '确认期间仍需保护的草稿'});
    assert.equal(await model[method](method === 'open' ? f.b : '新资料'), false);
    assert.equal(writes, 0);
    assert.equal(model.snapshot().draft.outline, '确认期间仍需保护的草稿');
    assert.ok(f.storage.getItem('lore.project-draft.v1.' + f.a));
   });
  }
 }
});

test('overlapping work switches execute only one write', async () => {
 const f = fixture(), model = new ProjectClient({story: f.story, storage: f.storage});
 await model.load();
 let writes = 0;
 const request = f.story.json;
 f.story.json = async (path, options) => {
  if (path === '/api/project/open') writes++;
  return request(path, options);
 };
 assert.deepEqual(await Promise.all([model.open(f.b), model.open(f.b)]), [true, false]);
 assert.equal(writes, 1);
});

test('a late save response preserves the previous work draft after a work switch', async () => {
 const f = fixture(), model = new ProjectClient({story: f.story, storage: f.storage});
 await model.load();
 model.edit({outline: '旧作品的待确认草稿'});
 const started = Promise.withResolvers(), response = Promise.withResolvers();
 const request = f.story.json;
 f.story.json = async (path, options = {}) => {
  const result = await request(path, options);
  if (path === '/api/project' && options.method === 'PUT') {
   started.resolve();
   await response.promise;
  }
  return result;
 };
 const saving = model.save();
 await started.promise;
 f.selectOther(f.b);
 model.observeSession(f.story.snapshot());
 response.resolve();
 assert.equal(await saving, false);
 assert.equal(model.snapshot().document.id, f.a);
 assert.equal(model.snapshot().document.revision, 'v1');
 assert.equal(model.snapshot().draft.outline, '旧作品的待确认草稿');
 assert.ok(model.snapshot().dirty);
 assert.ok(model.snapshot().stale);
 assert.ok(f.storage.getItem('lore.project-draft.v1.' + f.a));
});

test('context import keeps drafts and reconciles lost responses by the new project id',async()=>{
 const f=fixture(),original=f.story.json;
 const id='p_'+'c'.repeat(32);
 const model=new ProjectClient({story:f.story,storage:f.storage,uuid:()=>id.slice(2)});
 await model.load();
 model.edit({title:'未保存标题'});
 let imports=0;
 const file=new Blob(['{}']);
 f.story.json=async(path,options)=>{
  if(!path.startsWith('/api/project/context?'))return original(path,options);
  assert.equal(options.body,file);
  assert.equal(options.method,'POST');
  assert.equal(new URLSearchParams(path.split('?')[1]).get('project_id'),f.a);
  imports++;
  f.documents.set(id,{id,title:'外部作品'});
  throw Error('响应丢失');
 };
 assert.equal(await model.importContext({size:128*1024*1024+1}),false);
 assert.equal((await model.importContext(file)).id,id);
 assert.equal(imports,1);
 assert.equal(model.snapshot().document.id,f.a);
 assert.equal(model.snapshot().draft.title,'未保存标题');
 assert.equal(model.snapshot().catalog.at(-1).id,id);
 assert.equal(model.snapshot().dirty,true);
});

test('context export downloads only the loaded saved project and checks errors',async()=>{
 const f=fixture();
 f.documents.get(f.a).primary_character={name:'旅人'};
 const model=new ProjectClient({story:f.story,storage:f.storage});
 await model.load();
 let downloaded;
 f.story.fetch=async path=>{
  const q=new URLSearchParams(path.split('?')[1]);
  assert.equal(q.get('story_id'),'story-'+f.a);
  assert.equal(q.get('turn'),'0');
  assert.equal(q.get('revision'),'v1');
  return new Response('context');
 };
 assert.equal(await model.exportContext(blob=>{downloaded=blob}),true);
 assert.equal(await downloaded.text(),'context');
 f.story.fetch=async()=>Response.json({error:'作品已改变'},{status:409});
 assert.equal(await model.exportContext(()=>assert.fail()),false);
 assert.match(model.snapshot().error,/作品已改变/);
 model.edit({title:'草稿'});
 assert.equal(await model.exportContext(()=>assert.fail()),false);
});
