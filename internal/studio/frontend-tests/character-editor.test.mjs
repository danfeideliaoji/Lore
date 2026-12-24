import test from 'node:test';
import assert from 'node:assert/strict';
import { attachCharacterEditor } from '../assets/character-editor.mjs';

test('primary character dialog edits full description, protects cancelled drafts and saves explicitly',async()=>{
 const nodes=new Map();const get=id=>{if(!nodes.has(id))nodes.set(id,{value:'',open:false,events:{},addEventListener(name,fn){this.events[name]=fn},showModal(){this.open=true},close(){this.open=false},focus(){},setSelectionRange(){}});return nodes.get(id)};
 let current={project_id:'p',story_id:'s',expected_turn_id:0,revision:'1',fields:{name:'角色',description:'完整描述'.repeat(100),personality:'',scenario:'',system_prompt:''}},puts=0;
 const story={snapshot:()=>({connected:true,session:{has_card:true,project:{id:'p'},memory:{story_id:'s',turn_id:0}}}),subscribe(fn){fn(this.snapshot())},refresh:async()=>true,async json(path,options={}){if(options.method==='PUT'){puts++;current={...JSON.parse(options.body),revision:'2'}}return structuredClone(current)}};
 const model=attachCharacterEditor(story,{document:{getElementById:get},window:{addEventListener(){}}});const store=new Map();model.storage={getItem:k=>store.get(k)||null,setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)};
 await get('primaryCharacterEditBtn').onclick();assert.ok(get('characterDescription').value.length>200);assert.equal(puts,0);
 get('characterDescription').value='完整修改正文';get('characterDescription').oninput();
 const closing=get('closeCharacterBtn').onclick();assert.ok(get('characterDiscardDialog').open);get('keepCharacterDraft').onclick();await closing;
 assert.ok(get('characterDialog').open);assert.equal(model.snapshot().draft.description,'完整修改正文');
 await get('characterForm').onsubmit({preventDefault(){}});assert.equal(puts,1);assert.equal(model.snapshot().dirty,false);assert.equal(get('characterDescription').value,'完整修改正文');
 model.dispose();
});
