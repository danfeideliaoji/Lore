import { storageKey } from './storage-key.mjs';
import {validSkillDrafts, skillSaveError} from './project-skills.mjs';
import { canEditStory } from './editor-state.mjs';

const createKey=storageKey('project-create.v1');
const draftKey=id=>storageKey('project-draft.v1.' + id);
const fields = doc => ({title:doc.title,description:doc.description||'',outline:doc.outline||'',characters:doc.characters||[],chapters:doc.chapters||[],skills:doc.skills||[]});
const sameFields=(a,b)=>JSON.stringify(fields(a))===JSON.stringify(fields(b));
const boundedText=(value,max)=>typeof value==='string'&&Array.from(value).length<=max;
const validDraft=f=>f&&boundedText(f.title,120)&&boundedText(f.description,2000)&&boundedText(f.outline,20000)&&Array.isArray(f.characters)&&f.characters.length<=16&&Array.isArray(f.chapters)&&f.chapters.length<=100&&f.characters.every(r=>r&&boundedText(r.name,120)&&boundedText(r.description,4000))&&f.chapters.every(c=>c&&boundedText(c.id,80)&&boundedText(c.title,120)&&boundedText(c.content,100000))&&validSkillDrafts(f.skills||[]);

export class ProjectClient {
 constructor({story,storage=globalThis.localStorage,uuid=()=>globalThis.crypto.randomUUID(),confirmDiscard=async()=>false,confirmDelete=async()=>false}) {
  this.story=story;this.storage=storage;this.uuid=uuid;this.confirmDiscard=confirmDiscard;this.confirmDelete=confirmDelete;this.confirmingDelete=false;this.listeners=new Set();
  this.value={document:null,draft:null,catalog:[],sources:[],dirty:false,stale:false,working:false,error:'',status:'',formVersion:0,pendingCreate:null};
  try {const p=JSON.parse(storage.getItem(createKey));if(p&&/^p_[a-f0-9]{32}$/.test(p.id)&&typeof p.title==='string'&&p.title&&Array.from(p.title).length<=120&&/^p_[a-f0-9]{32}$/.test(p.current_project_id))this.value.pendingCreate=p;}catch{}
 }
 snapshot(){return structuredClone(this.value)}
 subscribe(fn){this.listeners.add(fn);fn(this.snapshot());return()=>this.listeners.delete(fn)}
 emit(){for(const fn of this.listeners)fn(this.snapshot())}
 observeSession(state){if(this.value.document&&state.session?.project?.id!==this.value.document.id){this.value.stale=true;this.value.error='当前作品已改变，请重新读取；未保存草稿仍保留。';this.emit()}else if(this.value.document&&state.session?.card!==undefined){this.value.document.primary_character=structuredClone(state.session.card);this.value.document.memory=structuredClone(state.session.memory)}}
 available(){return !this.value.working&&canEditStory(this.story.snapshot())}
 matchesProject(id){return this.value.document?.id===id&&this.story.snapshot().session?.project?.id===id}
 canWrite(){return this.available()&&!this.value.stale&&this.matchesProject(this.value.document?.id)}
 clearDraft(id=this.value.document?.id){try{if(id)this.storage.removeItem(draftKey(id))}catch{}}
 async discard(canProceed=()=>true){
  if(!this.value.dirty)return canProceed();
  const document=this.value.document;
  if(!await this.confirmDiscard())return false;
  if(this.value.document!==document||!canProceed())return false;
  this.clearDraft();
  return true;
 }
 adopt(doc){this.clearDraft(doc.id);this.value.catalog=this.value.catalog.map(item=>item.id===doc.id?{...item,title:doc.title}:item);this.value.document=structuredClone(doc);this.value.draft=structuredClone(fields(doc));this.value.dirty=false;this.value.stale=false;this.value.error='';this.value.formVersion++}
 cachedDraft(id){try{const raw=this.storage.getItem(draftKey(id));if(!raw||raw.length>4*1024*1024)return null;const d=JSON.parse(raw);if(d.id===id&&boundedText(d.revision,128)&&d.revision&&validDraft(d.fields))return d}catch{};return null}
 restoreDocument(doc){const cached=this.cachedDraft(doc.id);this.adopt(doc);if(cached&&!sameFields(cached.fields,doc)){this.value.document.revision=cached.revision;this.value.draft=structuredClone(fields(cached.fields));this.value.dirty=true;try{this.storage.setItem(draftKey(doc.id),JSON.stringify(cached))}catch{};this.value.status=cached.revision===doc.revision?'已恢复本地未保存草稿。':'已恢复草稿，作品版本已改变；保存时需要处理冲突。'}}
 edit(patch){if(!this.value.draft||this.value.working||this.value.stale)return;Object.assign(this.value.draft,structuredClone(patch));this.value.dirty=!sameFields(this.value.draft,this.value.document);
  if(this.value.dirty){try{const data=JSON.stringify({id:this.value.document.id,revision:this.value.document.revision,fields:this.value.draft});if(!validDraft(this.value.draft)||new TextEncoder().encode(data).length>4*1024*1024)throw Error();this.storage.setItem(draftKey(this.value.document.id),data)}catch{this.value.error='浏览器无法缓存当前草稿，请及时保存作品资料。'}}else{this.clearDraft()};this.emit()}
 request(path,body,method='POST'){return this.story.json(path,{method,headers:{'Content-Type':'application/json'},body:JSON.stringify(body)})}
 async run(action,{refreshOnError=false}={}){
  if(!this.available())return false;
  this.value.working=true;
  this.value.error='';
  this.emit();
  try{
   return await action();
  }catch(error){
   this.value.error=error.message;
   if(refreshOnError){
    try{await this.story.refresh()}catch{/* Keep the original operation error. */}
   }
   return false;
  }finally{
   this.value.working=false;
   this.emit();
  }
 }
 async readCurrentProject(){
  const [catalog,doc,sources]=await Promise.all([
   this.story.json('/api/projects'),
   this.story.json('/api/project'),
   this.story.json('/api/project/worldbooks'),
  ]);
  if(doc.id!==catalog.current_id||doc.id!==this.story.snapshot().session?.project?.id){
   throw Error('作品发生变化，请重新读取。');
  }
  return {catalog,doc,sources};
 }
 async load(){
  if(!this.available()||!await this.discard(()=>this.available()))return false;
  return this.run(async()=>{
   const {catalog,doc,sources}=await this.readCurrentProject();
   this.value.catalog=catalog.items;
   this.value.sources=sources.books;
   this.value.status='作品资料已加载。';
   this.restoreDocument(doc);
   return true;
  });
 }
 async save(){
  if(!this.canWrite()||!this.value.dirty)return false;
  const doc=this.value.document,draft=structuredClone(this.value.draft);
  const invalidSkill=skillSaveError(draft.skills);
  if(invalidSkill){
   this.value.error=invalidSkill;
   this.emit();
   return false;
  }
  return this.run(async()=>{
   let saved;
   try{
    saved=await this.request('/api/project',{project_id:doc.id,revision:doc.revision,fields:draft},'PUT');
   }catch(error){
    const current=await this.story.json('/api/project');
    if(current.id!==doc.id||!sameFields(current,draft))throw error;
    saved=current;
   }
   if(saved.id!==doc.id||!this.matchesProject(doc.id))throw Error('作品已切换，草稿仍保留。');
   this.adopt(saved);
   this.value.status='作品资料已保存。';
   await this.story.refresh();
   return true;
  },{refreshOnError:true});
 }
 async openConfirmed(id,current){
  try {await this.request('/api/project/open',{project_id:id,expected_project_id:current})}
  catch(error){const observed=await this.story.json('/api/projects');if(observed.current_id!==id)throw error}
  await this.story.refresh();const doc=await this.story.json('/api/project');if(doc.id!==id||this.story.snapshot().session?.project?.id!==id)throw Error('作品切换待确认，请重新读取。');
  this.value.status='已打开作品。';this.restoreDocument(doc);this.value.catalog=(await this.story.json('/api/projects')).items;return true;
 }
 async open(id){
  if(!this.canWrite()||!await this.discard(()=>this.canWrite()))return false;
  const current=this.value.document.id;
  return this.run(()=>this.openConfirmed(id,current));
 }
 async create(title){
  if(!this.canWrite()||!await this.discard(()=>this.canWrite()))return false;
  title=title.trim();
  if(!title||Array.from(title).length>120){
   this.value.error='请输入1–120个字符的作品名称。';
   this.emit();
   return false;
  }
  let pending=this.value.pendingCreate;
  try {if(!pending){pending={id:'p_'+this.uuid().replaceAll('-',''),title,current_project_id:this.value.document.id};this.storage.setItem(createKey,JSON.stringify(pending));this.value.pendingCreate=pending}}
  catch{this.value.error='无法记录创建请求，请允许浏览器本地存储后再创建。';this.emit();return false}
  return this.run(async()=>{
   let catalog=await this.story.json('/api/projects');
   if(!catalog.items.some(d=>d.id===pending.id)){
    try{
     await this.request('/api/projects',pending);
    }catch(error){
     catalog=await this.story.json('/api/projects');
     if(!catalog.items.some(d=>d.id===pending.id))throw error;
    }
   }
   const result=await this.openConfirmed(pending.id,this.value.document.id);
   this.storage.removeItem(createKey);
   this.value.pendingCreate=null;
   return result;
  });
 }
 async exportContext(download){
  if(!this.canWrite()||this.value.dirty||!this.value.document.primary_character)return false;
  const {id,title,revision}=this.value.document;
  const memory=this.story.snapshot().session.memory;
  const query=new URLSearchParams({project_id:id,story_id:memory.story_id,turn:memory.turn_id,revision});
  return this.run(async()=>{
   const response=await this.story.fetch('/api/project/context?'+query,{cache:'no-store',signal:AbortSignal.timeout(120000)});
   if(!response.ok){
    const details=await response.json().catch(()=>({}));
    throw Error(details.error||'导出失败，请重新读取作品。');
   }
   const blob=await response.blob();
   if(!this.matchesProject(id))throw Error('作品已切换，请重新导出。');
   download(blob,title,memory.turn_id);
   this.value.status='已请求下载上下文文件。';
   return true;
  });
 }
 async importContext(file){
  if(!this.canWrite()||!file||this.value.pendingCreate)return false;
  const current=this.value.document.id;
  return this.run(async()=>{
   if(file.size>128*1024*1024||!file.size)throw Error('请选择非空且不超过 128 MiB 的上下文文件。');
   const id='p_'+this.uuid().replaceAll('-','');
   const query=new URLSearchParams({project_id:current,id});
   let info;
   try{
    info=await this.story.json('/api/project/context?'+query,{method:'POST',headers:{'Content-Type':'application/json'},body:file});
   }catch(error){
    if(error.status)throw error;
    const catalog=await this.story.json('/api/projects').catch(()=>null);
    info=catalog?.items.find(item=>item.id===id);
    if(!info)throw Error('导入结果待确认，请重新读取作品列表后再试。');
   }
   if(info.id!==id||!this.matchesProject(current))throw Error('作品已切换，请重新读取作品列表确认导入结果。');
   this.value.catalog.push(info);
   this.value.status='已导入独立副本。';
   return info;
  });
 }
 async deleteCurrent(){
  if(!this.canWrite()||this.value.pendingCreate||this.confirmingDelete)return false;
  const target=structuredClone(this.value.document),memory=this.story.snapshot().session?.memory,storyID=memory?.story_id,turnID=memory?.turn_id;
  this.confirmingDelete=true;let approved;
  try{approved=await this.confirmDelete(this.snapshot())}finally{this.confirmingDelete=false}
  if(!approved||!this.canWrite()||this.value.document.id!==target.id||this.value.document.revision!==target.revision||this.story.snapshot().session?.memory?.story_id!==storyID||this.story.snapshot().session?.memory?.turn_id!==turnID)return false;
  return this.run(async()=>{
   try{
    await this.request('/api/project',{project_id:target.id,story_id:storyID,revision:target.revision,expected_turn_id:turnID},'DELETE');
   }catch(error){
    const catalog=await this.story.json('/api/projects');
    if(catalog.items.some(item=>item.id===target.id))throw error;
   }
   await this.story.refresh();
   const {catalog,doc,sources}=await this.readCurrentProject();
   if(catalog.items.some(item=>item.id===target.id))throw Error('删除结果待确认，请重新读取作品列表。');
   this.clearDraft(target.id);
   this.value.catalog=catalog.items;
   this.value.sources=sources.books;
   this.restoreDocument(doc);
   this.value.status='作品已移入本地回收目录，已切换到其他作品。';
   return true;
  },{refreshOnError:true});
 }
 async bindBook(bookID){
  if(!this.canWrite()||!await this.discard(()=>this.canWrite()))return false;
  const projectID=this.value.document.id;
  return this.run(async()=>{
   let doc;
   try{
    doc=await this.request('/api/project/worldbook',{project_id:projectID,book_id:bookID});
   }catch(error){
    doc=await this.story.json('/api/project');
    if(doc.id!==projectID||doc.world_book_id!==bookID)throw error;
   }
   if(doc.id!==projectID||!this.matchesProject(projectID))throw Error('作品已切换，草稿仍保留。');
   this.adopt(doc);
   await this.story.refresh();
   this.value.status='世界书已复制并绑定到当前作品，公共原件保留。';
   return true;
  });
 }
}
