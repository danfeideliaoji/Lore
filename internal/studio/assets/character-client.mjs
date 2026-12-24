import { storageKey } from './storage-key.mjs';
import { canEditStory } from './editor-state.mjs';

const fieldNames=['name','description','personality','scenario','system_prompt'];
const same=(a,b)=>Boolean(a&&b&&fieldNames.every(key=>a[key]===b[key]));
const valid=fields=>fields&&fieldNames.every(key=>typeof fields[key]==='string')&&fields.name.trim()&&Array.from(fields.name).length<=512;
const draftKey=doc=>storageKey(`primary-character.v1.${doc.project_id}.${doc.story_id}`);

export class CharacterClient {
 constructor({story,storage=globalThis.localStorage}){
  this.story=story;this.storage=storage;this.listeners=new Set();this.serial=0;this.disposed=false;
  this.value={open:false,document:null,draft:null,dirty:false,working:false,stale:false,error:'',status:'',formVersion:0};
 }
 snapshot(){return structuredClone(this.value)}
 subscribe(fn){this.listeners.add(fn);fn(this.snapshot());return()=>this.listeners.delete(fn)}
 emit(){if(!this.disposed)for(const fn of this.listeners)fn(this.snapshot())}
 available(){return !this.disposed&&!this.value.working&&canEditStory(this.story.snapshot())}
 identity(){const s=this.story.snapshot().session;return {project_id:s?.project?.id,story_id:s?.memory?.story_id}}
 matches(doc){const id=this.identity();return doc?.project_id===id.project_id&&doc?.story_id===id.story_id}
 canWrite(){return this.value.open&&this.available()&&!this.value.stale&&this.matches(this.value.document)&&Boolean(this.value.draft)}
 clearDraft(doc=this.value.document){try{if(doc)this.storage?.removeItem(draftKey(doc))}catch{}}
 adopt(doc){this.value.document=structuredClone(doc);this.value.draft=structuredClone(doc.fields);this.value.dirty=false;this.value.stale=false;this.value.error='';this.value.formVersion++;this.clearDraft(doc)}
 active(token){return !this.disposed&&this.value.open&&token===this.serial}
 async open(){if(this.value.open)return true;this.value.open=true;return this.load()}
 async load(restore=true){
  if(!this.available()||!this.story.snapshot().session?.has_card)return false;
  const identity=this.identity(),token=++this.serial;this.value.working=true;this.value.error='';this.emit();
  try{
   const doc=await this.story.json('/api/project/character?'+new URLSearchParams(identity));
   if(!this.active(token))return false;
   if(!this.matches(doc)||!valid(doc.fields)||!doc.revision)throw Error('主角色或故事已经改变，请重新读取。');
   let cached;
   if(restore){try{const raw=this.storage?.getItem(draftKey(doc));if(raw&&raw.length<=16*1024*1024){const parsed=JSON.parse(raw);if(valid(parsed.fields)&&typeof parsed.revision==='string'&&Number.isInteger(parsed.expected_turn_id)&&parsed.expected_turn_id>=0)cached=parsed}}catch{}}
   this.adopt(doc);this.value.status='完整角色设定已加载，保存后用于后续生成。';
   if(cached&&!same(cached.fields,doc.fields)){
    this.value.document.revision=cached.revision;this.value.document.expected_turn_id=cached.expected_turn_id;this.value.draft=cached.fields;this.value.dirty=true;
    this.value.status='已恢复未保存的角色草稿；原版本已保留，冲突时不会覆盖新资料。';this.cacheDraft();
   }
   return true;
  }catch(error){if(this.active(token))this.value.error=error.message;return false}finally{if(this.active(token)){this.value.working=false;this.emit()}}
 }
 cacheDraft(){
  if(!this.value.document)return;
  if(!this.value.dirty){this.clearDraft();return}
  try{if(!this.storage)throw Error();this.storage.setItem(draftKey(this.value.document),JSON.stringify({revision:this.value.document.revision,expected_turn_id:this.value.document.expected_turn_id,fields:this.value.draft}))}
  catch{this.value.error='浏览器无法缓存这份角色草稿，请及时保存；当前编辑内容仍保留。'}
 }
 edit(key,value){
  if(!this.canWrite()||!fieldNames.includes(key)||typeof value!=='string')return;
  this.value.draft[key]=value;this.value.dirty=!same(this.value.draft,this.value.document.fields);this.value.error='';this.cacheDraft();this.emit();
 }
 async save(){
  if(!this.canWrite()||!this.value.dirty)return false;
  if(!valid(this.value.draft)){this.value.error='请填写主角色名称，最多 512 个字符。';this.emit();return false}
  const original=structuredClone(this.value.document),candidate=structuredClone(this.value.draft),token=++this.serial;
  this.value.working=true;this.value.error='';this.emit();
  try{
   let saved;
   try{saved=await this.story.json('/api/project/character',{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({...original,fields:candidate})})}
   catch(error){
    if(!this.active(token))return false;
    if([400,404,409,507].includes(error.status))throw error;
    try{const read=await this.story.json('/api/project/character?'+new URLSearchParams({project_id:original.project_id,story_id:original.story_id}));if(same(read.fields,candidate))saved=read}catch{}
    if(!saved)throw Error('保存结果尚未确认。角色草稿已保留，请重新读取检查或重试保存。');
   }
   if(!this.active(token))return false;
   if(!this.matches(saved)||!saved.revision||!same(saved.fields,candidate))throw Error('保存结果与角色草稿不一致，请重新读取检查。');
   this.adopt(saved);this.value.status='主角色已保存，后续生成使用新设定；已有剧情保留。';await this.story.refresh();return true;
  }catch(error){if(this.active(token))this.value.error=error.message;return false}finally{if(this.active(token)){this.value.working=false;this.emit()}}
 }
 observe(state){
  if(!this.value.open||!this.value.document)return;
  if(state.session?.project?.id!==this.value.document.project_id||state.session?.memory?.story_id!==this.value.document.story_id){++this.serial;this.value.working=false;this.value.stale=true;this.value.error='作品或故事已切换，角色草稿保留。请关闭后在原故事重新打开。';this.emit()}
 }
 close(discard=false){if(this.value.working||this.value.dirty&&!discard)return false;if(discard)this.clearDraft();++this.serial;this.value.open=false;this.emit();return true}
 dispose(){++this.serial;this.disposed=true;this.listeners.clear()}
}
