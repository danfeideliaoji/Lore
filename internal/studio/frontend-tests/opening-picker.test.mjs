import test from 'node:test';
import assert from 'node:assert/strict';
import { attachOpeningPicker } from '../assets/opening-picker.mjs';

test('opening picker preserves pending choice, requires confirmation and blocks unsafe mutations', () => {
  const nodes = new Map();
  const get = id => { if (!nodes.has(id)) nodes.set(id, { children: [], value: '', append(node) { this.children.push(node); }, replaceChildren() { this.children = []; } }); return nodes.get(id); };
  const doc = { getElementById: get, createElement: () => ({}) };
  let update, confirmed = false, calls = [];
  const client = { subscribe(fn) { update = fn; }, restart(id) { calls.push(id); } };
  attachOpeningPicker(client, { document: doc, confirm: () => confirmed });
  const state = { connected: true, session: { has_card: true, memory: { story_id: 'one' }, card: { opening_id: 'alt-2', opening_notice: '网页开场已跳过', openings: [
    { id: 'alt-2', title: '备用开场白 2', content: '码头' }, { id: 'alt-3', title: '备用开场白 3', content: '<button>文本</button>' },
  ] } } };
  update(state);
  assert.equal(get('openingSelect').value, 'alt-2'); assert.ok(get('openingApplyBtn').disabled);
  assert.match(get('openingSelect').children[1].textContent, /<button>/);
  get('openingSelect').value = 'alt-3'; get('openingSelect').onchange();
  assert.equal(get('openingSelect').value, 'alt-3'); assert.equal(get('openingApplyBtn').disabled, false);
  get('openingApplyBtn').onclick(); assert.deepEqual(calls, []);
  confirmed = true;
  for (const block of [{ working: true }, { pending: {} }, { recoveryRequired: true }, { connected: false }, { session: { ...state.session, memory: { ...state.session.memory, busy: true } } }]) {
    update({ ...state, ...block }); assert.ok(get('openingApplyBtn').disabled); get('openingApplyBtn').onclick();
  }
  assert.deepEqual(calls, []);
  update(state); get('openingApplyBtn').onclick(); assert.deepEqual(calls, ['alt-3']);
  update({ ...state, session: { ...state.session, memory: { story_id: 'two' }, card: { ...state.session.card, opening_id: 'alt-3' } } });
  assert.equal(get('openingSelect').value, 'alt-3'); assert.ok(get('openingApplyBtn').disabled);
  update({ ...state, session: { ...state.session, card: { openings: [], opening_notice: '没有可用开场' } } });
  assert.ok(get('openingSelect').hidden); assert.equal(get('openingNotice').textContent, '没有可用开场');
});
