import { WorldBookClient } from './worldbook-client.mjs';
import { canEditStory } from './editor-state.mjs';

export function attachWorldBookEditor(storyClient){
  const id=name=>document.getElementById(name),dialog=id('worldbookDialog');
  let discardApproved=false,discardResolver=null;
  const confirmDiscard=()=>new Promise(resolve=>{
    const pending=Boolean(model.snapshot().pendingCreation);
    id('worldbookDiscardTitle').textContent=pending?'暂时离开待确认的新增？':'放弃未保存的修改？';
    id('worldbookDiscardMessage').textContent=pending?'新增结果还未确认。关闭后会保留原请求，下次打开可继续确认，避免重复添加。':'这些修改还未保存到世界书。你可以继续编辑，或放弃修改并读取已保存内容。';
    id('discardWorldbookDraft').textContent=pending?'保留请求并离开':'放弃修改';
    discardResolver=resolve;id('worldbookDiscardDialog').showModal();
  });
  const settleDiscard=allow=>{const resolve=discardResolver;discardResolver=null;id('worldbookDiscardDialog').close();resolve?.(allow);};
  id('keepWorldbookDraft').onclick=()=>settleDiscard(false);id('discardWorldbookDraft').onclick=()=>settleDiscard(true);
  id('worldbookDiscardDialog').addEventListener('cancel',event=>{event.preventDefault();settleDiscard(false);});
  const withDiscard=async action=>{
	if(model.snapshot().working)return false;
    if(model.snapshot().dirty&&!(await confirmDiscard()))return false;
    discardApproved=true;try{return await action();}finally{discardApproved=false;}
  };
  const canSave=()=>canEditStory(storyClient.snapshot());
  const model=new WorldBookClient({request:(path,options)=>storyClient.json(path,options),confirmDiscard:()=>discardApproved,canSave,onSaved:()=>storyClient.refresh()});
  const controls={name:id('entryName'),keys:id('entryKeys'),secondary_keys:id('entrySecondaryKeys'),enabled:id('entryEnabled'),constant:id('entryConstant'),content:id('entryContent')};
  let formSignature='',catalogSignature='',listSignature='',viewMode='read';
  const node=(tag,value,className)=>{const n=document.createElement(tag);n.textContent=value;if(className)n.className=className;return n;};
  const token=book=>book.scope+':'+book.book_id;
  function render(s){
    id('worldbookError').hidden=!s.error;id('worldbookError').textContent=s.error;
    id('worldbookStatus').textContent=s.status;
    id('worldbookBinding').textContent=s.book?(s.book.current?'当前故事使用中':'仅查看此书 · 不改变当前故事'):'';
    id('worldbookListCount').textContent=s.page?`${s.page.entry_count} 条设定`:'设定目录';
    id('worldbookRange').textContent=s.page?(s.page.total?`${s.page.offset+1}–${Math.min(s.page.offset+s.page.entries.length,s.page.total)} / ${s.page.total}${s.query?' 条匹配':''}`:'没有匹配条目'):'';
    id('worldbookClearSearch').hidden=!s.query;id('worldbookClearSearch').disabled=s.working||s.stale;
    const cat=JSON.stringify(s.books);if(cat!==catalogSignature){id('worldbookSelect').replaceChildren();for(const book of s.books){const option=node('option',book.name||'未命名世界书');option.value=token(book);id('worldbookSelect').append(option);}catalogSignature=cat;}
    if(s.book)id('worldbookSelect').value=token(s.book);
    const list=JSON.stringify([s.page?.entries,s.entry?.index,s.book]);if(list!==listSignature){
      const target=id('worldbookEntries');target.replaceChildren();
      for(const entry of s.page?.entries||[]){
        const button=node('button','','worldbook-entry-row');button.type='button';button.dataset.entryIndex=entry.index;
        button.classList.toggle('selected',s.entry?.index===entry.index);
        button.setAttribute('aria-current',s.entry?.index===entry.index?'true':'false');
        const disabled = entry.enabled === false;
        const constant = !disabled && entry.constant === true;
        const status = disabled ? '停用' : '启用';
        button.setAttribute('aria-label',`条目 ${entry.index+1}：${entry.name||'未命名条目'}，${status}${constant?'，常驻':''}`);
        const top=node('span','','worldbook-entry-top');
        top.append(node('span',String(entry.index+1).padStart(2,'0'),'worldbook-entry-number'),node('span',entry.name||'未命名条目','worldbook-entry-title'));
        const flags = node('span', '', 'worldbook-entry-status');
        flags.append(node('span', status, `worldbook-entry-flag${disabled?' is-disabled':''}`));
        if (constant) flags.append(node('span', '常驻', 'worldbook-entry-flag is-constant'));
        const keys=node('span','','worldbook-entry-keys');keys.title=(entry.keys||[]).join('、');
        for(const key of (entry.keys||[]).slice(0,3))keys.append(node('span',key,'worldbook-key'));
        if(entry.keys?.length>3)keys.append(node('span',`+${entry.keys.length-3}`,'worldbook-key-more'));
        if(!entry.keys?.length)keys.append(node('span','未设置触发词','worldbook-key-empty'));
        button.append(top,flags,keys,node('span',(entry.preview||'空正文').replace(/\s+/g,' ').trim(),'worldbook-entry-preview'));
        button.onclick=async()=>{const current=model.snapshot();const accepted=current.entry?.index===entry.index?true:await withDiscard(()=>model.select(entry.index));if(accepted){if(!model.snapshot().dirty)viewMode='read';dialog.classList.add('show-editor');render(model.snapshot());}};target.append(button);
      }
      if(!target.children.length)target.append(node('p',s.book?(s.page?.entry_count===0?'还没有条目，点击“新增条目”写下第一条设定。':'没有匹配的条目，可更换关键词或新增设定。'):'选择一张带世界书的角色卡，或在作品中绑定已有世界书。','muted-copy'));
      listSignature=list;
    }
    for(const button of id('worldbookEntries').querySelectorAll('button'))button.disabled=s.working||s.stale;
    id('worldbookSelect').disabled=s.working||s.stale||!s.books.length;
    id('worldbookSearch').disabled=s.working||s.stale||!s.book;id('worldbookSearchBtn').disabled=s.working||s.stale||!s.book;
    id('worldbookPrev').disabled=s.working||s.stale||!s.page||s.page.offset<=0;
    id('worldbookNext').disabled=s.working||s.stale||!s.page||s.page.offset+s.page.limit>=s.page.total;
    id('worldbookPage').textContent=s.page?`${s.page.total?Math.floor(s.page.offset/s.page.limit)+1:0} / ${Math.ceil(s.page.total/s.page.limit)}`:'0 / 0';
    id('entryForm').hidden=!s.draft;id('entryPlaceholder').hidden=Boolean(s.draft);
    id('entryPlaceholder').textContent=s.working?'正在读取设定…':!s.book?'还没有世界书。先导入带世界设定的角色卡。':s.page?.entry_count===0?'这本世界书还是空的。点击左侧“新增条目”，写下第一条设定。':'选择一条设定，开始阅读。';
    const editing=s.creating||viewMode==='edit';
    id('entryReadView').hidden=!s.draft||editing;id('entryEditFields').hidden=!editing;
    id('entryViewTabs').hidden=s.creating;
    for(const [name,active]of [['entryReadTab',!editing],['entryEditTab',editing]]){id(name).setAttribute('aria-selected',String(active));id(name).tabIndex=active?0:-1;id(name).disabled=s.working||(name==='entryEditTab'&&s.stale);}
    id('entryDetailTitle').textContent=s.draft?.name|| (s.creating?'新条目':'未命名条目');
    id('entryReadContent').textContent=s.draft?.content||'这条设定还没有正文。';
    id('entryReadKeys').textContent=s.draft?.keys?.join('、')||'未设置';
    id('entryReadSecondary').textContent=s.draft?.secondary_keys?.join('、')||'未设置';
    id('entryReadStatus').textContent=s.draft?.enabled===false?'已停用':s.draft?.constant?'常驻 · 每轮注入':s.draft?.enabled===null?'默认启用':'启用';
    id('entryReadHint').textContent=s.dirty?'正在预览未保存的修改。':s.entry&&s.page&&!s.page.entries.some(row=>row.index===s.entry.index)?'所选条目不在当前搜索结果中。':'查看不会改动设定；保存后下一次行动生效。';
    id('worldbookAddBtn').disabled=s.working||s.stale||!s.book||Boolean(s.pendingCreation)||(s.page?.entry_count||0)>=10000;
    // Preserve cursor and untouched null/multiline fields; update a form only
    // when its authoritative entry/version changes, not on each keystroke.
    const signature=JSON.stringify([s.book?.scope,s.book?.book_id,s.entry?.index,s.entry?.revision,s.formVersion]);
    if(s.draft&&signature!==formSignature){
      controls.name.value=s.draft.name;controls.keys.value=(s.draft.keys||[]).join('\n');controls.secondary_keys.value=(s.draft.secondary_keys||[]).join('\n');
      controls.enabled.value=s.draft.enabled===null?'default':String(s.draft.enabled);controls.content.value=s.draft.content;
      controls.constant.checked = s.draft.constant === true;
      formSignature=signature;
    }
    for(const field of Object.values(controls))field.disabled=s.working||s.stale||Boolean(s.pendingCreation);
    id('entrySaveBtn').disabled=s.working||s.stale||!s.draft||!s.dirty||!canSave();
    id('entrySaveBtn').textContent=s.pendingCreation?'确认上次新增':s.creating?'保存新增条目':'保存条目';
    id('entrySaveBtn').hidden=!editing;
    id('entryReloadBtn').hidden=s.creating;
    id('entryReloadBtn').disabled=s.working||s.stale||!s.entry;
    id('entryCancelNewBtn').hidden=!s.creating;id('entryCancelNewBtn').disabled=s.working||Boolean(s.pendingCreation);
    id('entryDirty').textContent=s.pendingCreation?'新增结果待确认':s.dirty?'有未保存修改':'修改已保存';
    id('entryOrdinal').textContent=s.creating?'新增条目 · 尚未保存':s.entry?`条目 ${s.entry.index+1}`:'条目详情';
    controls.name.required=controls.content.required=s.creating;
  }
  model.subscribe(render);
  storyClient.subscribe(state=>{
    model.changeStory(state.session?.memory?.story_id||'');
    for(const name of ['worldbookBtn','mobileWorldbookBtn','consoleWorldbookBtn'])id(name).disabled=!state.connected||state.recoveryRequired;
    const edit=model.snapshot();id('entrySaveBtn').disabled=edit.working||edit.stale||!edit.draft||!edit.dirty||!canSave();
  });
  const setView=mode=>{viewMode=mode;render(model.snapshot());};
  id('entryReadTab').onclick=()=>setView('read');id('entryEditTab').onclick=()=>setView('edit');
  for(const name of ['entryReadTab','entryEditTab'])id(name).onkeydown=event=>{if(['ArrowLeft','ArrowRight','Home','End'].includes(event.key)){event.preventDefault();const mode=event.key==='Home'?'read':event.key==='End'?'edit':viewMode==='read'?'edit':'read';const target=id(mode==='read'?'entryReadTab':'entryEditTab');if(!target.disabled){setView(mode);target.focus();}}};
  const selectFirst=async()=>{const state=model.snapshot();if(!state.dirty&&!state.creating&&!state.pendingCreation&&!state.stale&&state.page?.entries.length){const ok=await model.select(state.page.entries[0].index);if(ok)setView('read');}};
  const search=async(query,offset=0)=>{if(await model.search(query,offset))await selectFirst();};
  const open=async()=>{
    const story=storyClient.snapshot();if(!story.connected||story.recoveryRequired)return;
    if(!dialog.open)dialog.showModal();id('worldbookSearch').value='';viewMode='read';if(await model.open(story.session?.memory?.story_id||''))await selectFirst();
  };
  for(const name of ['worldbookBtn','mobileWorldbookBtn','consoleWorldbookBtn'])id(name).onclick=open;
  const close=async()=>{if(await withDiscard(()=>model.close())){dialog.close();dialog.classList.remove('show-editor');formSignature='';}};
  id('closeWorldbookBtn').onclick=close;dialog.addEventListener('cancel',event=>{event.preventDefault();close();});
  id('worldbookSelect').onchange=async()=>{const old=model.snapshot();const book=old.books.find(b=>token(b)===id('worldbookSelect').value);const changed=book?await withDiscard(()=>model.chooseBook(book)):false;render(model.snapshot());if(changed){id('worldbookSearch').value=model.snapshot().query;dialog.classList.remove('show-editor');await selectFirst();}};
  id('worldbookSearchForm').onsubmit=async event=>{event.preventDefault();await search(id('worldbookSearch').value);};
  id('worldbookClearSearch').onclick=async()=>{id('worldbookSearch').value='';await search('');};
  id('worldbookPrev').onclick=()=>{const s=model.snapshot();return search(s.query,Math.max(0,s.page.offset-s.page.limit));};
  id('worldbookNext').onclick=()=>{const s=model.snapshot();return search(s.query,s.page.offset+s.page.limit);};
  id('entryBackBtn').onclick=()=>dialog.classList.remove('show-editor');
  id('worldbookAddBtn').onclick=async()=>{if(await withDiscard(()=>model.beginNew())){dialog.classList.add('show-editor');controls.name.focus();}};
  id('entryCancelNewBtn').onclick=async()=>{if(await withDiscard(()=>model.cancelNew())){dialog.classList.remove('show-editor');await selectFirst();}};
  controls.name.oninput=()=>model.setField('name',controls.name.value);
  controls.content.oninput=()=>model.setField('content',controls.content.value);
  for(const name of ['keys','secondary_keys'])controls[name].oninput=()=>model.setField(name,controls[name].value.split(/\r?\n/).map(value=>value.trim()).filter(Boolean));
  controls.enabled.onchange=()=>model.setField('enabled',controls.enabled.value==='default'?null:controls.enabled.value==='true');
  controls.constant.onchange = () => model.setField('constant', controls.constant.checked);
  id('entryForm').onsubmit=async event=>{event.preventDefault();if(await model.save()){id('worldbookSearch').value=model.snapshot().query;setView('read');}};id('entryReloadBtn').onclick=()=>withDiscard(()=>model.reloadEntry());
  window.addEventListener('beforeunload',event=>{if(model.snapshot().dirty){event.preventDefault();event.returnValue='';}});
  window.addEventListener('pagehide',event=>{if(!event.persisted)model.dispose();});
  return model;
}
