import test from 'node:test';
import assert from 'node:assert/strict';
import { CharacterClient } from '../assets/character-client.mjs';

function fixture(){
 let current={project_id:'p_one',story_id:'story',expected_turn_id:0,revision:'1',fields:{name:'角色',description:'完整描述'.repeat(100),personality:'冷静',scenario:'城门',system_prompt:''}},lost=false,conflict=false,puts=0;
 const records=new Map(),storage={getItem:k=>records.get(k)||null,setItem:(k,v)=>records.set(k,v),removeItem:k=>records.delete(k)};
 let selected='p_one';const story={snapshot:()=>({connected:true,session:{has_card:true,project:{id:selected},memory:{story_id:'story',turn_id:0,busy:false}}}),refresh:async()=>true,async json(path,options={}){
  if(options.method==='PUT'){puts++;if(conflict)throw Object.assign(Error('版本冲突'),{status:409});const body=JSON.parse(options.body);current={...body,revision:'2'};if(lost)throw Error('lost');}
  return structuredClone(current);
 }};
 return {make:()=>new CharacterClient({story,storage}),story,storage,puts:()=>puts,lose:()=>lost=true,conflict:()=>conflict=true,switch:()=>selected='p_other'};
}

test('character editor reads full text and confirms a lost response without another write',async()=>{
 const f=fixture(),model=f.make();await model.open();assert.ok(model.snapshot().draft.description.length>200);
 model.edit('description','新描述');f.lose();assert.equal(await model.save(),true);assert.equal(f.puts(),1);assert.equal(model.snapshot().dirty,false);assert.equal(model.snapshot().document.revision,'2');
});

test('character drafts survive reopen and conflicts preserve fields and original version',async()=>{
 const f=fixture();let model=f.make();await model.open();model.edit('description','未保存的角色资料');model=f.make();await model.open();assert.equal(model.snapshot().draft.description,'未保存的角色资料');f.conflict();
 assert.equal(await model.save(),false);assert.equal(model.snapshot().draft.description,'未保存的角色资料');assert.equal(model.snapshot().document.revision,'1');
});

test('changed work freezes the old character draft and never sends it to another project',async()=>{
 const f=fixture(),model=f.make();await model.open();model.edit('name','未保存姓名');f.switch();model.observe(f.story.snapshot());
 assert.equal(await model.save(),false);assert.equal(f.puts(),0);assert.equal(model.snapshot().draft.name,'未保存姓名');assert.ok(model.snapshot().stale);
});
