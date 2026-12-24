import test from 'node:test';
import assert from 'node:assert/strict';
import { attachStateSchemaEditor } from '../assets/state-schema-editor.mjs';

class Node {
  constructor(tag = '') { this.tagName = tag; this.children = []; this.value = ''; this.events = {}; this.open = false; }
  append(...items) { this.children.push(...items); }
  replaceChildren(...items) { this.children = items; }
  addEventListener(name, fn) { this.events[name] = fn; }
  showModal() { this.open = true; }
  close() { this.open = false; }
}

test('state field drafts survive close, are isolated by story, and save explicitly', async () => {
  const nodes = new Map();
  const doc = { getElementById(id) { if (!nodes.has(id)) nodes.set(id, new Node()); return nodes.get(id); }, createElement(tag) { return new Node(tag); } };
  const saved = new Map();
  const storage = { getItem: k => saved.get(k) || null, setItem: (k,v) => saved.set(k,v), removeItem: k => saved.delete(k) };
  let current = {project_id:'p', story_id:'s', revision:'1', expected_turn_id:0, schema:{fields:[]}}, puts = 0;
  let active = 's', listener;
  const story = {snapshot: () => ({connected:true, session:{has_card:true, project:{id:'p'}, memory:{story_id:active}}}), subscribe(fn) {listener=fn; fn(this.snapshot());}, async refresh() {}, async json(path, options={}) { if (options.method === 'PUT') { puts++; current = {...JSON.parse(options.body), revision:'2'}; } return structuredClone(current); }};
  const editor = attachStateSchemaEditor(story, {document:doc, storage, confirm:()=>true});
  await editor.open();
  doc.getElementById('stateSchemaAdd').onclick();
  const card = doc.getElementById('stateSchemaFields').children[0];
  const name = card.children[1].children[1]; name.value = '体力'; name.oninput();
  editor.close();
  await editor.open();
  assert.equal(doc.getElementById('stateSchemaFields').children[0].children[1].children[1].value, '体力');
  active = 'other'; listener(story.snapshot());
  await doc.getElementById('stateSchemaForm').onsubmit({preventDefault(){}});
  assert.equal(puts, 0);
  active = 's'; listener(story.snapshot());
  await doc.getElementById('stateSchemaForm').onsubmit({preventDefault(){}});
  assert.equal(puts, 1);
  assert.equal(current.schema.fields[0].name, '体力');
  assert.equal(saved.size, 0);
});
