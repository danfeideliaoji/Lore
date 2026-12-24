import test from 'node:test';
import assert from 'node:assert/strict';
import { renderTurnInspector } from '../assets/turn-inspector.mjs';

class Element {
  constructor(tag) { this.tag = tag; this.children = []; this.textContent = ''; this.dataset = {}; }
  append(...children) { this.children.push(...children); }
  set innerHTML(_) { throw Error('unsafe HTML rendering'); }
}
const doc = { createElement: tag => new Element(tag) };
const texts = node => [node.textContent, ...node.children.flatMap(texts)];

test('turn inspector shows public thought, individual responses, tool receipt and actual lore', () => {
  const detail = renderTurnInspector({ id: 2, execution: {model_calls:2}, budget:{lore_entries_matched:2,lore_entries_used:1,lore_omitted_count:1,total_runes:789},
    matched_lore:[{name:'旧屋',matched_keys:['铜钥匙'],content:'<script>只作原文</script>'}], trace:{model:'mock',planning_enabled:true,entries_scanned:356,lore_query:'钥匙 旧屋',calls:[
      {kind:'turn',index:1,outcome:'等待提交工具',thinking:'接口公开内容一',response:'柳寒衣接过钥匙。',request:'{"model":"mock"}',tools:[]},
      {kind:'turn',index:2,outcome:'校验通过',thinking:'',response:'',request:'request-preview',request_truncated:true,tools:[{name:'submit_interactive_turn',arguments:'{"state_changes":[]}',result:'{"ready":true}'}]},
    ]}}, doc);
  assert.equal(detail.tag,'details');assert.equal(detail.children[0].tag,'summary');
  for(const expected of ['本轮详情','接口公开内容一','第 1 次响应 · 等待提交工具','第 2 次响应 · 校验通过','接口未返回公开思考。','旧屋','触发词：铜钥匙','<script>只作原文</script>','召回查询','钥匙 旧屋','request-preview','预览达到保存上限，以下内容已截断；实际请求未被截断。','submit_interactive_turn','上下文用量（字符）']) assert.ok(texts(detail).includes(expected),expected);
  assert.ok(texts(detail).some(text=>text.includes('扫描 356 条')));
});

test('old turns expose saved lore and budget without fabricating model thinking or request history', () => {
  const detail=renderTurnInspector({id:1,matched_lore:[],budget:{lore_entries_used:0,lore_entries_matched:0,lore_omitted_count:0},execution:{model_calls:2}},doc);
  const all=texts(detail);
  assert.ok(all.includes('此旧回合未保存思考和逐次请求过程；从新生成的回合开始记录。'));
  assert.ok(all.includes('本轮没有使用世界书条目。'));
  assert.ok(!all.some(text=>text.includes('第 1 次响应')));
});

test('agent lore pages are distinguished from automatic matches and never labeled as complete canon', () => {
  const detail=renderTurnInspector({id:1,matched_lore:[{name:'雾港',source:'agent_read',entry_id:'entry-000001',content:'正文片段',offset:6,total_runes:30,rune_length:4}],budget:{agent_lore_entries:1,agent_lore_runes:4,lore_catalog_runes:300},trace:{calls:[{index:1,kind:'turn',tools:[{name:'read_lore_items',result:'{"ok":true}'}]}]}},doc);
  const all=texts(detail);
  assert.ok(all.includes('来源：Agent 主动查阅 · entry-000001'));
  assert.ok(all.includes('正文范围：第 7–10 字符 / 共 30 字符（片段）'));
  assert.ok(all.includes('工具返回结果'));
  assert.ok(all.includes('Agent 主动读取正文'));
  assert.ok(all.some(text=>text.includes('主动读取 1 条')));
});

test('summary fallback exposes full retained history budget without calling it a successful summary', () => {
  const detail=renderTurnInspector({id:2,matched_lore:[],budget:{pending_history_runes:2500},trace:{calls:[{kind:'summary',index:0,outcome:'摘要未采用，附完整原文继续',response:'不完整摘要'}]}},doc);
  const all=texts(detail);
  assert.ok(all.includes('待摘要的完整历史原文'));
  assert.ok(all.includes('2500'));
  assert.ok(all.some(text=>text.includes('摘要未采用，附完整原文继续')));
});
