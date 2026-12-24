import test from 'node:test';
import assert from 'node:assert/strict';
import { renderTurnDetails } from '../assets/turn-details.mjs';

class Element {
  constructor(tag = '') { this.tag = tag; this.children = []; this.textContent = ''; this.dataset = {}; }
  append(...nodes) { this.children.push(...nodes); }
  set innerHTML(_) { throw Error('unsafe HTML assignment'); }
}
const doc = { createElement: tag => new Element(tag) };
const texts = node => [node.textContent, ...node.children.flatMap(texts)];

test('saved state count is a native disclosure showing this turn and every scoped change', () => {
  const turn = { id: 1, execution: { model_calls: 2 }, state_changes: [
    { kind: 'location', value: '落霞渡' },
    { kind: 'inventory', key: '铜钥匙', value: '柳寒衣' },
    { kind: 'relation', key: '陈五与主角', value: '戒备' },
    { kind: 'goal', key: '渡江', value: '等待开船' },
    { kind: 'knowledge', actor: '主角', key: '暗号', value: '雨夜渡江' },
    { kind: 'knowledge', actor: '陈五', key: '暗号', value: '尚不知情' },
  ] };
  const original = JSON.stringify(turn);
  const detail = renderTurnDetails(turn, doc);
  assert.equal(detail.tag, 'details');
  assert.equal(detail.children[0].tag, 'summary');
  assert.equal(detail.dataset.turnId, '1');
  for (const value of ['6 项状态变化', '展开查看', '模型调用 2 次', '第 1 回合 · 已保存的状态变化', '当前位置', '落霞渡', '物品归属 · 铜钥匙', '柳寒衣', '人物关系 · 陈五与主角', '当前目标 · 渡江', '主角 · 已知信息 · 暗号', '陈五 · 已知信息 · 暗号']) {
    assert.ok(texts(detail).includes(value), value);
  }
  assert.equal(JSON.stringify(turn), original);
});

test('empty change values are explicitly removed records and all text stays literal', () => {
  const detail = renderTurnDetails({ id: 2, state_changes: [
    { kind: 'inventory', key: '<img src=x onerror=alert(1)>', value: '' },
    { kind: 'knowledge', actor: '主角', key: '线索', value: '<script>原文</script>\n完整尾部' },
  ] }, doc);
  assert.ok(texts(detail).includes('移除记录'));
  assert.ok(texts(detail).includes('物品归属 · <img src=x onerror=alert(1)>'));
  assert.ok(texts(detail).includes('<script>原文</script>\n完整尾部'));
});

test('turns without state changes show a clear static message rather than an empty disclosure', () => {
  for (const turn of [{ id: 1 }, { id: 2, state_changes: [], execution: { model_calls: 1 } }]) {
    const detail = renderTurnDetails(turn, doc);
    assert.equal(detail.tag, 'div');
    assert.ok(texts(detail).includes('本轮无状态变化'));
    assert.ok(!detail.children.some(child => child.tag === 'summary'));
  }
});
