import test from 'node:test';
import assert from 'node:assert/strict';
import { renderLoreGroups } from '../assets/lore-groups.mjs';

class Element {
  constructor(tag) { this.tag = tag; this.children = []; this.textContent = ''; this.open = false; }
  append(...children) { this.children.push(...children); }
  replaceChildren(...children) { this.children = children; }
  set innerHTML(_) { throw Error('HTML must remain literal'); }
}
const doc = { createElement: tag => new Element(tag) };
const texts = node => [node.textContent, ...node.children.flatMap(texts)];

test('groups actual lore into constant and triggered with readable source and content', () => {
  const box = new Element('div');
  renderLoreGroups(box, [
    {name:'天地规则', source:'always_on', content:'不可更改'},
    {name:'城门', matched_keys:['城门'], content:'<script>原文</script>'},
    {name:'山庄', source:'agent_read', content:'片段', offset:3, rune_length:2, total_runes:9},
  ], 'story:1', doc);
  assert.equal(box.children.length, 2);
  const [always, triggered] = box.children;
  assert.equal(always.tag, 'details'); assert.equal(triggered.tag, 'details');
  assert.equal(always.children[0].textContent, '常驻 · 1');
  assert.equal(triggered.children[0].textContent, '本次触发 · 2');
  assert.ok(texts(always).includes('天地规则')); assert.ok(texts(always).includes('不可更改'));
  assert.ok(texts(triggered).includes('城门')); assert.ok(texts(triggered).includes('<script>原文</script>'));
  assert.ok(texts(triggered).includes('Agent 主动查阅 · 片段'));
  assert.ok(texts(triggered).includes('片段'));
  assert.equal(triggered.children[1].tag, 'details');
});

test('empty groups are shown and unchanged data preserves open disclosures', () => {
  const box = new Element('div');
  renderLoreGroups(box, [], 'story:0', doc);
  assert.deepEqual(box.children.map(x => x.children[0].textContent), ['常驻 · 0', '本次触发 · 0']);
  assert.ok(texts(box).includes('本轮没有常驻条目。'));
  assert.ok(texts(box).includes('本轮没有触发或主动查阅的条目。'));
  const original = box.children[0]; original.open = true;
  renderLoreGroups(box, [], 'story:0', doc);
  assert.equal(box.children[0], original); assert.equal(box.children[0].open, true);
  renderLoreGroups(box, [], 'story:1', doc);
  assert.notEqual(box.children[0], original);
});
