import { CharacterClient } from './character-client.mjs';

export function attachCharacterEditor(story,{document:doc=document,window:view=window}={}){
 const id=name=>doc.getElementById(name),dialog=id('characterDialog');
 const model=new CharacterClient({story});
 const controls={name:id('characterName'),description:id('characterDescription'),personality:id('characterPersonality'),scenario:id('characterScenario'),system_prompt:id('characterSystemPrompt')};
 let signature='';
 const confirmDiscard=()=>new Promise(resolve=>{
  const prompt=id('characterDiscardDialog');let settled=false;
  const finish=value=>{if(settled)return;settled=true;prompt.close();resolve(value)};
  id('keepCharacterDraft').onclick=()=>finish(false);id('discardCharacterDraft').onclick=()=>finish(true);
  prompt.oncancel=event=>{event.preventDefault();finish(false)};prompt.showModal();id('keepCharacterDraft').focus();
 });
 const withDiscard=async action=>{if(model.snapshot().working)return false;if(model.snapshot().dirty&&!await confirmDiscard())return false;return action()};
 function render(state){
  id('characterError').textContent=state.error;id('characterError').hidden=!state.error;
  id('characterStatus').textContent=state.working?'正在读取或保存…':state.dirty?'有未保存的主角色修改':state.status;
  id('primaryCharacterEditBtn').disabled=!model.available()||!story.snapshot().session?.has_card;
  id('characterSaveBtn').disabled=!model.canWrite()||!state.dirty;
  id('characterReloadBtn').disabled=state.working||!model.available();id('closeCharacterBtn').disabled=state.working;
  const next=JSON.stringify([state.document?.project_id,state.document?.story_id,state.formVersion]);
  if(state.draft&&next!==signature){for(const [key,control]of Object.entries(controls))control.value=state.draft[key];id('characterAdvanced').open=Boolean(state.draft.system_prompt);signature=next}
  for(const control of Object.values(controls)){control.disabled=state.working||!state.draft;control.readOnly=state.stale;}
 }
 model.subscribe(render);
 story.subscribe(state=>{model.observe(state);render(model.snapshot())});
 id('primaryCharacterEditBtn').onclick=async()=>{
  if(!model.available()||!story.snapshot().session?.has_card)return;
  if(!dialog.open)dialog.showModal();await model.open();if(model.snapshot().draft){controls.description.focus();controls.description.setSelectionRange(0,0);controls.description.scrollTop=0;}
 };
 const close=()=>withDiscard(()=>{if(model.close(true)){dialog.close();return true}return false});
 id('closeCharacterBtn').onclick=close;dialog.addEventListener('cancel',event=>{event.preventDefault();void close()});
 id('characterReloadBtn').onclick=()=>withDiscard(()=>{model.clearDraft();return model.load(false)});
 id('characterForm').onsubmit=event=>{event.preventDefault();return model.save()};
 for(const [key,control]of Object.entries(controls))control.oninput=()=>model.edit(key,control.value);
 view.addEventListener('beforeunload',event=>{if(model.snapshot().dirty){event.preventDefault();event.returnValue=''}});
 view.addEventListener('pagehide',event=>{if(!event.persisted)model.dispose()});
 return model;
}
