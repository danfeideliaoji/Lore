import { ProjectClient } from './project-client.mjs';
import { projectDeleteConfirmation } from './project-delete-dialog.mjs';
import { attachSkillEditor } from './skill-editor.mjs';

export function attachProjectEditor(story) {
 const id=name=>document.getElementById(name),dialog=id('projectDialog');
 let formSignature='';
 const confirmDiscard=()=>new Promise(resolve=>{
  const prompt=id('projectDiscardDialog');let finished=false;
  const finish=value=>{if(finished)return;finished=true;prompt.close();resolve(value)};
  id('keepProjectDraft').onclick=()=>finish(false);id('discardProjectDraft').onclick=()=>finish(true);
  prompt.oncancel=e=>{e.preventDefault();finish(false)};prompt.showModal();
 });
 const model=new ProjectClient({story,confirmDiscard,confirmDelete:projectDeleteConfirmation()});
 const skillEditor=attachSkillEditor(model);
 const defaultContextHint=id('contextHint').textContent;
 id('projectSelect').onchange=()=>{id('contextHint').textContent=defaultContextHint};
 const text=(tag,value)=>{const n=document.createElement(tag);n.textContent=value;return n};
 const show=async()=>{if(!dialog.open)dialog.showModal();await model.load()};
 for(const name of ['projectBtn','projectName'])id(name).onclick=show;
 const close=async()=>{if(!model.snapshot().working&&await model.discard())dialog.close()};id('closeProjectBtn').onclick=close;dialog.addEventListener('cancel',e=>{e.preventDefault();void close()});
 function render(state) {
  id('projectError').hidden=!state.error;id('projectError').textContent=state.error;
  id('projectStatus').textContent=state.working?'正在保存或读取…':state.dirty?'有未保存修改':state.status;
  id('projectStatus').classList.toggle('dirty', state.dirty);
  const blocked=state.working||state.stale||!model.canWrite();
  id('contextExport').disabled=blocked||state.dirty||!state.document?.primary_character;
  id('contextImport').disabled=blocked||Boolean(state.pendingCreate);
  id('contextExport').title=state.dirty?'请先保存作品资料':!state.document?.primary_character?'请先选择角色卡':'导出当前已保存的故事';
  skillEditor.render(state,blocked);
  id('projectPrimary').textContent=state.document?.primary_character?`${state.document.primary_character.name}：${state.document.primary_character.description_preview}`:'尚未选择主角色。关闭此面板后，可通过“选卡”导入。';
  for(const name of ['projectSaveBtn','projectOpenBtn','projectCreateBtn','projectBindBook','projectDeleteBtn'])id(name).disabled=blocked;
  id('projectDeleteBtn').disabled ||= !state.document || Boolean(state.pendingCreate);
  id('projectDeleteCurrent').textContent=state.document?.primary_character?.name ? `${state.document.title}（角色：${state.document.primary_character.name}）` : state.document?.title||'';
  id('projectSaveBtn').disabled ||= !state.dirty;
  id('projectBindBook').disabled ||= !state.document?.primary_character||!state.sources.length;
  id('projectReloadBtn').disabled=state.working;id('closeProjectBtn').disabled=state.working;
  id('projectCreateBtn').textContent=state.pendingCreate?'继续上次创建':'新建作品';
  if(state.pendingCreate)id('projectNewTitle').value=state.pendingCreate.title;
  const options=(target,items,selected)=>{target.replaceChildren();for(const item of items){const n=text('option',item.title||item.name);n.value=item.id||item.book_id;target.append(n)}target.value=selected||items[0]?.book_id||''};
  const signature=JSON.stringify([state.document?.id,state.document?.revision,state.formVersion,state.catalog,state.sources]);
  if(signature!==formSignature&&state.draft){
   for(const [field,name]of [['title','projectTitle'],['description','projectDescription'],['outline','projectOutline']])id(name).value=state.draft[field]||'';
   const choices=state.catalog.map(item=>{
    if(!state.catalog.some(other=>other.id!==item.id&&other.title===item.title))return item;
    const tag=item.id===state.document.id?'当前作品':item.id.slice(-6);
    return {...item,title:item.title+'（'+tag+'）'};
   });
   id('contextHint').textContent=defaultContextHint;
   options(id('projectSelect'),choices,state.document.id);options(id('projectSourceBook'),state.sources,'');
   id('projectCurrentBook').textContent=state.document.world_book_id?'当前世界书已归入作品，可通过“世界书”逐条编辑。':'尚未绑定世界书。';
   formSignature=signature;
  }
  for(const name of ['projectTitle','projectDescription','projectOutline'])id(name).disabled=blocked;
 }
 model.subscribe(render);
 story.subscribe(state=>{model.observeSession(state);id('projectName').textContent=state.session?.project?.title||'作品';id('projectBtn').disabled=!state.connected||!state.session?.project;id('projectName').disabled=!state.connected||!state.session?.project;if(dialog.open)render(model.snapshot())});
 for(const [field,name]of [['title','projectTitle'],['description','projectDescription'],['outline','projectOutline']])id(name).oninput=()=>model.edit({[field]:id(name).value});
 id('projectSaveBtn').onclick=()=>model.save();id('projectReloadBtn').onclick=()=>model.load();id('projectOpenBtn').onclick=()=>model.open(id('projectSelect').value);id('projectCreateBtn').onclick=()=>model.create(id('projectNewTitle').value);
 id('projectBindBook').onclick=()=>model.bindBook(id('projectSourceBook').value);
 id('contextExport').onclick=()=>model.exportContext((blob,title,turn)=>{
  const link=document.createElement('a');
  const safeTitle=Array.from(title.replace(/[<>:"/\\|?*\x00-\x1f]/g,'_')).slice(0,60).join('');
  link.download=safeTitle+'-第'+turn+'回合-上下文.json';
  link.href=URL.createObjectURL(blob);
  link.click();
  setTimeout(()=>URL.revokeObjectURL(link.href),30000);
 });
 id('contextImport').onclick=()=>id('contextFile').click();
 id('contextFile').onchange=async event=>{
  const file=event.target.files[0];
  event.target.value='';
  if(!file)return;
  const imported=await model.importContext(file);
  if(imported){
   const select=id('projectSelect');
   select.value=imported.id;
   id('contextHint').textContent='已选中《'+imported.title+'》的新副本。点击“打开作品”即可续聊。';
   select.focus({preventScroll:true});
  }
 };
 id('projectDeleteBtn').onclick=()=>model.deleteCurrent();
 return model;
}
