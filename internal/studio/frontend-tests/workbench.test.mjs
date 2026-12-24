import test from 'node:test';
import assert from 'node:assert/strict';
import { bindTabs, readDisplayPreferences } from '../assets/workbench.mjs';

test('keyboard tab navigation preserves edited fields and exposes one panel', () => {
  const scrollParent = { scrollTop: 0 };
  const panels = new Map(['library', 'outline', 'world'].map(name => [name, { hidden: false, value: '', parentElement: scrollParent }]));
  const buttons = [...panels.keys()].map(name => ({
    id: `tab-${name}`, attributes: { 'aria-controls': name }, events: {}, focused: false,
    getAttribute(name) { return this.attributes[name]; },
    setAttribute(name, value) { this.attributes[name] = value; },
    addEventListener(name, callback) { this.events[name] = callback; },
    focus() { this.focused = true; },
  }));
  buttons[0].attributes['aria-selected'] = 'true';
  const list = { ownerDocument: { getElementById: name => panels.get(name) },
    querySelectorAll: () => buttons, getAttribute: () => 'horizontal' };
  const tabs = bindTabs(list);
  tabs.select('outline'); panels.get('outline').value = '未保存的大纲';
  scrollParent.scrollTop = 600;
  let prevented = false;
  buttons[1].events.keydown({ key: 'ArrowRight', preventDefault() { prevented = true; } });
  assert.ok(prevented); assert.ok(buttons[2].focused);
  assert.equal(buttons[2].attributes['aria-selected'], 'true');
  assert.equal(buttons[2].tabIndex, 0);
  assert.equal(panels.get('outline').hidden, true);
  assert.equal(panels.get('world').hidden, false);
  assert.equal(scrollParent.scrollTop, 0);
  tabs.select('outline');
  assert.equal(panels.get('outline').value, '未保存的大纲');
  assert.equal([...panels.values()].filter(p => !p.hidden).length, 1);
});

test('display preferences tolerate unavailable storage and accept only display fields', () => {
  const defaults = readDisplayPreferences({ getItem() { throw Error('disabled'); } });
  assert.equal(defaults.theme, 'dark'); assert.equal(defaults.size, 'medium');
  assert.deepEqual(readDisplayPreferences({ getItem: () => 'invalid JSON' }), defaults);
  assert.deepEqual(readDisplayPreferences({ getItem: () => 'null' }), defaults);
  const saved = readDisplayPreferences({ getItem: () => JSON.stringify({
    theme: 'light', size: 'large', font: 'serif', sidebar: false, console: false, api_key: 'must-not-copy',
  }) });
  assert.deepEqual(saved, { theme: 'light', size: 'large', font: 'serif', sidebar: false, console: false });
  assert.deepEqual(readDisplayPreferences({ getItem: () => '{"theme":"unknown","size":"900px","sidebar":"false"}' }), defaults);
});
