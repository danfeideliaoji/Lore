import test from 'node:test';
import assert from 'node:assert/strict';
import { attachStateValueEditor } from '../assets/state-value-editor.mjs';
import { addStatePreset } from '../assets/state-presets.mjs';

class Node {
  constructor() { this.children=[]; this.value=''; this.checked=false; this.events={}; }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children=nodes; }
  addEventListener(name, fn) { this.events[name]=fn; }
  showModal() { this.open=true; }
  close() { this.open=false; }
}

test('manual state draft is restored and cannot be sent to another story', async () => {
  const nodes = new Map(), get = id => { if (!nodes.has(id)) nodes.set(id,new Node()); return nodes.get(id); };
  const doc = {getElementById:get,createElement:()=>new Node()}, data = new Map();
  const storage = {getItem:k=>data.get(k)||null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)};
  let active='s', listener, writes=0, sent;
  const state = {schema:{fields:[{scope:'actor',name:'体力',type:'number',min:0,max:100}]}};
  const story = {snapshot:()=>({connected:true,session:{has_card:true,card:{name:'主角'},project:{id:'p'},memory:{story_id:active}}}),subscribe(fn){listener=fn;fn(this.snapshot())},async refresh(){},async json(path, options={}){if(options.method==='PUT'){writes++;sent=JSON.parse(options.body)}return {project_id:'p',story_id:'s',expected_turn_id:0,revision:'1',state}}};
  const editor=attachStateValueEditor(story,{document:doc,storage,confirm:()=>true});
  await editor.open(); get('stateValueInput').value='80'; get('stateValueInput').oninput(); editor.close();
  await editor.open(); assert.equal(get('stateValueInput').value,'80');
  active='other';listener(story.snapshot());await get('stateValueForm').onsubmit({preventDefault(){}});assert.equal(writes,0);
  active='s';listener(story.snapshot());await get('stateValueForm').onsubmit({preventDefault(){}});
  assert.equal(writes,1);assert.deepEqual(sent.change,{kind:'actor_field',key:'体力',actor:'主角',value:'80'});assert.equal(data.size,0);
});

test('preset adds missing fields without replacing existing definitions', () => {
  const existing = [{scope:'actor',name:'职业',type:'enum',options:['术士']}];
  const result = addStatePreset(existing,'fantasy');
  assert.deepEqual(result[0],existing[0]);
  assert.equal(result.filter(f=>f.scope==='actor' && f.name==='职业').length,1);
  assert.ok(result.some(f=>f.name==='等级' && f.max===20));
  assert.equal(addStatePreset(result,'fantasy').length,result.length);
});
