import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

// Exercise the real DOM adapter and client together without native browser prompts.
class Element {
  constructor(tag = '') {
    this.tag = tag; this.children = []; this.dataset = {}; this.events = {};
    this.open = false; this.value = ''; this.disabled = false;
    this.classList = { toggle() {}, add() {}, remove() {} };
  }
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.children = children; }
  querySelectorAll(tag) { return this.children.filter(child => child.tag === tag); }
  addEventListener(name, callback) { this.events[name] = callback; }
  setAttribute(name,value) { this[name]=value; }
  showModal() { assert.equal(this.open, false); this.open = true; }
  close() { this.open = false; }
  focus() {}
}

async function loadWorldBookEditor() {
 let source = await readFile(new URL('../assets/worldbook-editor.js', import.meta.url), 'utf8');
 for (const name of ['worldbook-client.mjs', 'editor-state.mjs']) {
  source = source.replace(`'./${name}'`, JSON.stringify(new URL('../assets/' + name, import.meta.url).href));
 }
 return import('data:text/javascript;base64,' + Buffer.from(source).toString('base64'));
}

test('worldbook opens directly in full reading view and editing preserves drafts until explicit save',async()=>{
 const nodes=new Map();const get=id=>{if(!nodes.has(id))nodes.set(id,new Element());return nodes.get(id)};
 const oldDocument=globalThis.document,oldWindow=globalThis.window;
 globalThis.document={getElementById:get,createElement:tag=>new Element(tag)};globalThis.window={addEventListener(){}};
 try{
  const {attachWorldBookEditor}=await loadWorldBookEditor();
  const long='宗门设定。\n'.repeat(150);let puts=0;
  let saved={index:0,revision:'v1',name:'太阳神宫',keys:['太阳神宫','神主','体修','火山'],secondary_keys:null,enabled:true,content:long};
  const other={...saved,index:1,name:'蜀山剑门',content:'剑门设定。',enabled:false,constant:true};
  const book={scope:'current',book_id:'book',name:'道渊世界',entry_count:2,current:true};
  const story={snapshot:()=>({connected:true,session:{memory:{story_id:'story'}}}),subscribe(fn){fn(this.snapshot())},refresh:async()=>{},async json(path,options={}){
   if(path.startsWith('/api/worldbooks?'))return {story_id:'story',books:[book]};
   if(path.startsWith('/api/worldbook?')){const empty=new URLSearchParams(path.split('?')[1]).get('q')==='不存在';return {entries:empty?[]:[{...saved,preview:long},{...other,preview:other.content}],offset:0,limit:30,total:empty?0:2,entry_count:2};}
   if(path.startsWith('/api/worldbook/entries/')){
    if(options.method==='PUT'){puts++;saved={...saved,...JSON.parse(options.body),revision:'v2'};return saved}
    return path.includes('/1?')?structuredClone(other):structuredClone(saved);
   }
   throw Error(path);
  }};
  const model=attachWorldBookEditor(story);await get('worldbookBtn').onclick();
  const statusLabels = index => get('worldbookEntries').children[index].children
    .find(node => node.className === 'worldbook-entry-status')?.children.map(node => node.textContent);
  assert.equal(model.snapshot().entry.index,0);assert.equal(get('entryReadContent').textContent,long);assert.equal(get('entryReadView').hidden,false);assert.equal(get('entryEditFields').hidden,true);assert.equal(puts,0);
  assert.equal(get('worldbookEntries').children[0]['aria-current'],'true');
  assert.deepEqual(statusLabels(0), ['启用']);
  assert.deepEqual(statusLabels(1), ['停用']);
  get('entryEditTab').onclick();assert.equal(get('entryEditFields').hidden,false);
  assert.equal(get('entryConstant').checked, false);
  get('entryConstant').checked = true; get('entryConstant').onchange();
  get('entryContent').value='修改后的宗门设定。';get('entryContent').oninput();get('entryReadTab').onclick();
  assert.equal(get('entryReadContent').textContent,'修改后的宗门设定。');assert.match(get('entryDirty').textContent,/未保存/);assert.equal(puts,0);
  get('worldbookSearch').value='不存在';await get('worldbookSearchForm').onsubmit({preventDefault(){}});
  assert.equal(model.snapshot().draft.content,'修改后的宗门设定。');assert.match(get('worldbookRange').textContent,/没有匹配/);
  await get('worldbookClearSearch').onclick();
  const pending=get('worldbookEntries').children[1].onclick();get('keepWorldbookDraft').onclick();await pending;
  assert.equal(model.snapshot().entry.index,0);assert.equal(model.snapshot().draft.content,'修改后的宗门设定。');
  get('entryEditTab').onclick();await get('entryForm').onsubmit({preventDefault(){}});
  assert.equal(puts,1);assert.equal(saved.constant, true);assert.match(get('entryReadStatus').textContent, /常驻/);assert.equal(model.snapshot().dirty,false);assert.equal(get('entryReadView').hidden,false);assert.equal(get('entryEditFields').hidden,true);
  await get('worldbookClearSearch').onclick();
  assert.deepEqual(statusLabels(0), ['启用', '常驻']);
  assert.match(get('worldbookEntries').children[0]['aria-label'], /启用，常驻$/);
  model.dispose();
 }finally{globalThis.document=oldDocument;globalThis.window=oldWindow}
});

test('page discard dialog preserves a cancelled draft and rereads after approval', async () => {
  const nodes = new Map();
  const get = id => {
    if (!nodes.has(id)) nodes.set(id, new Element());
    return nodes.get(id);
  };
  const oldDocument = globalThis.document, oldWindow = globalThis.window;
  globalThis.document = { getElementById: get, createElement: tag => new Element(tag) };
  globalThis.window = { addEventListener() {} };
  try {
    const { attachWorldBookEditor } = await loadWorldBookEditor();
    const book = { scope: 'current', book_id: 'book', name: '验收书', entry_count: 1, current: true };
    const entry = { index: 0, revision: 'saved-revision', name: '钥匙', keys: ['钥匙'], secondary_keys: null, enabled: true, content: '已保存正文' };
    let reads = 0;
    const story = { snapshot: () => ({ connected: true, session: { memory: { story_id: 'story' } } }),
      subscribe(callback) { callback(this.snapshot()); }, refresh: async () => {},
      async json(path) {
        if (path.startsWith('/api/worldbooks?')) return { story_id: 'story', books: [book] };
        if (path.startsWith('/api/worldbook?')) return { entries: [entry], offset: 0, limit: 30, total: 1, entry_count: 1 };
        if (path.startsWith('/api/worldbook/entries/0?')) { reads++; return structuredClone(entry); }
        throw Error('Unexpected request: ' + path);
      } };
    const model = attachWorldBookEditor(story);
    await get('worldbookBtn').onclick();
    await get('worldbookEntries').children[0].onclick();
    get('entryContent').value = '未保存草稿'; get('entryContent').oninput();
    const cancelled = get('entryReloadBtn').onclick();
    assert.equal(get('worldbookDiscardDialog').open, true);
    get('keepWorldbookDraft').onclick(); await cancelled;
    assert.equal(model.snapshot().dirty, true);
    assert.equal(get('entryContent').value, '未保存草稿');
    assert.equal(reads, 1);
    const approved = get('entryReloadBtn').onclick();
    get('discardWorldbookDraft').onclick(); await approved;
    assert.equal(get('entryContent').value, '已保存正文');
    assert.equal(model.snapshot().dirty, false);
    assert.equal(reads, 2);
    get('entryContent').value = '关闭前草稿'; get('entryContent').oninput();
    const closing = get('closeWorldbookBtn').onclick();
    get('worldbookDiscardDialog').events.cancel({ preventDefault() {} }); await closing;
    assert.equal(get('worldbookDialog').open, true);
    assert.equal(model.snapshot().draft.content, '关闭前草稿');
    model.dispose();
  } finally { globalThis.document = oldDocument; globalThis.window = oldWindow; }
});

test('new-entry form opens, protects its unsaved draft and cancels without saving', async () => {
  const nodes=new Map();const get=id=>{if(!nodes.has(id))nodes.set(id,new Element());return nodes.get(id)};
  const oldDocument=globalThis.document,oldWindow=globalThis.window;
  globalThis.document={getElementById:get,createElement:tag=>new Element(tag)};globalThis.window={addEventListener(){}};
  try{
    const {attachWorldBookEditor}=await loadWorldBookEditor();
    const book={scope:'current',book_id:'book',name:'验收书',entry_count:0,current:true};
    const story={snapshot:()=>({connected:true,session:{memory:{story_id:'s'}}}),subscribe(fn){fn(this.snapshot())},refresh:async()=>{},async json(path){
      if(path.startsWith('/api/worldbooks?'))return {story_id:'s',books:[book]};
      if(path.startsWith('/api/worldbook?'))return {entries:[],entry_count:0,total:0,offset:0,limit:30};
      throw Error('Unexpected request: '+path);
    }};
    const model=attachWorldBookEditor(story);await get('worldbookBtn').onclick();await get('worldbookAddBtn').onclick();
    assert.equal(get('entryForm').hidden,false);assert.equal(get('entrySaveBtn').textContent,'保存新增条目');
    get('entryName').value='北门';get('entryName').oninput();get('entryContent').value='北门有守卫。';get('entryContent').oninput();
    const cancelled=get('entryCancelNewBtn').onclick();assert.equal(get('worldbookDiscardDialog').open,true);get('keepWorldbookDraft').onclick();await cancelled;
    assert.equal(model.snapshot().draft.content,'北门有守卫。');
    const discarded=get('entryCancelNewBtn').onclick();get('discardWorldbookDraft').onclick();await discarded;
    assert.equal(get('entryForm').hidden,true);assert.equal(model.snapshot().creating,false);model.dispose();
  }finally{globalThis.document=oldDocument;globalThis.window=oldWindow;}
});
