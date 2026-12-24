import assert from 'node:assert/strict';
import test from 'node:test';
import { createStoryStateLedger } from '../assets/story-state-ledger.mjs';

class Element {
  constructor(tagName) {
    this.tagName = tagName;
    this.children = [];
    this.attributes = {};
    this.dataset = {};
    this.style = {};
    this.textContent = '';
  }
  setAttribute(name, value) { this.attributes[name] = String(value); }
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.children = children; }
}

const doc = { createElement: tag => new Element(tag) };
const find = (root, predicate) => predicate(root) ? root : root.children.map(el => find(el, predicate)).find(Boolean);
const byClass = (root, name) => find(root, el => el.className?.split(' ').includes(name));
const stateSession = (turn, inventory, changes = []) => ({
  has_card: true,
  card: { name: '旅人' },
  memory: { story_id: 'story', turn_id: turn, state: {
    inventory, location: '旧宅', goals: { 约定: '等到午夜' }, world_fields: { 天气: '雨' },
    actor_fields: { 旅人: { 声望: -30 } },
    schema: { fields: [{ scope: 'actor', name: '声望', min: -100, max: 100 }] },
  } },
  history: [{ id: turn, state_changes: changes }],
});

function ledger({ mobile = false, initial } = {}) {
  globalThis.document = doc;
  const saved = new Map(initial ? [['lore.state-display.v1', initial]] : []);
  const view = {
    matchMedia: () => ({ matches: mobile, addEventListener() {} }),
    localStorage: {
      getItem: key => saved.get(key),
      setItem: (key, value) => saved.set(key, value),
    },
  };
  return { ...createStoryStateLedger(() => {}, { doc, view }), saved };
}

test('a holder without custom state has a selectable ledger and loses the item after transfer', () => {
  const {element, update} = ledger();
  update(stateSession(1, { 铜钥匙: '守门人' }));
  const holder = find(element, el => el.tagName === 'button' && el.textContent === '守门人');
  assert.ok(holder, 'NPC with an inventory record must appear in the actor tabs');
  holder.onclick();
  assert.ok(find(byClass(element, 'story-state-ledger__sections'), el => el.textContent === '铜钥匙'));
  update(stateSession(2, { 铜钥匙: '旅人' }));
  assert.equal(find(element, el => el.tagName === 'button' && el.textContent === '守门人'), undefined);
  assert.ok(find(byClass(element, 'story-state-ledger__sections'), el => el.textContent === '铜钥匙'));
});

test('Denova signed metric uses a zero marker and a leftward negative bar', () => {
  const {element, update} = ledger();
  update(stateSession(1, {}));
  const meter = find(element, el => el.attributes.role === 'meter');
  assert.equal(meter.attributes['aria-valuenow'], '-30');
  assert.equal(byClass(meter, 'story-state-meter-zero').style.left, '50%');
  assert.equal(byClass(meter, 'story-state-meter-fill').style.left, '35%');
  assert.equal(byClass(meter, 'story-state-meter-fill').style.width, '15%');
});

test('desktop preview shows two sections and the chosen default survives a new turn', () => {
  const {element, update, saved} = ledger();
  update(stateSession(1, { 铜钥匙: '旅人' }));
  find(element, el => el.tagName === 'button' && el.textContent === '世界状态').onclick();
  const sections = byClass(element, 'story-state-ledger__sections');
  assert.equal(sections.children.filter(el => el.tagName === 'section').length, 2);
  const mode = find(element, el => el.tagName === 'select');
  mode.value = 'expanded';
  mode.onchange();
  assert.equal(saved.get('lore.state-display.v1'), 'expanded');
  update(stateSession(2, { 铜钥匙: '旅人' }));
  assert.equal(sections.children.filter(el => el.tagName === 'section').length, 4);
});

test('mobile starts collapsed but keeps the latest committed change summary visible', () => {
  const {element, update} = ledger({mobile: true, initial: 'expanded'});
  update(stateSession(3, { 铜钥匙: '守门人' }, [{kind:'inventory', key:'铜钥匙', value:'守门人'}]));
  assert.equal(element.dataset.statePanelMode, 'collapsed');
  assert.equal(byClass(element, 'story-state-ledger__summary').hidden, false);
  assert.ok(find(byClass(element, 'story-state-ledger__summary'), el => el.textContent === '守门人'));
  byClass(element, 'story-state-collapse').onclick();
  assert.equal(element.dataset.statePanelMode, 'preview');
  update(stateSession(4, { 铜钥匙: '守门人' }));
  assert.equal(element.dataset.statePanelMode, 'collapsed');
});
