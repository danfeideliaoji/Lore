import test from 'node:test';
import assert from 'node:assert/strict';
import { renderPlan } from '../assets/plan-view.mjs';

class Element {
 constructor(tag='') {this.tag=tag; this.children=[]; this.textContent='';}
 append(...items) {this.children.push(...items);}
 replaceChildren(...items) {this.children=items;}
 get innerHTML() {throw Error('unsafe HTML access');}
 set innerHTML(value) {throw Error('unsafe HTML assignment');}
}
const doc={createElement:tag=>new Element(tag)};
const texts=node=>[node.textContent,...node.children.flatMap(texts)];
test('legacy journal notes remain readable as text and clear on restart',()=>{
 const target=new Element();
 renderPlan(target,{id:2,director:{checked:true,revisions:1,intent:'询问',goal:'<script>剧情</script>',pending_outcomes:['尚未获得钥匙'],lore:['后山'],threads:['归还玉佩'],npc_reactions:['等待解释']}},doc);
 const all=texts(target);
 for (const value of ['本轮目标','依据设定','待推进线索','<script>剧情</script>','归还玉佩','第 2 回合 · 已检查 · 修正 1 次']) assert.ok(all.includes(value),value);
 renderPlan(target,null,doc);
 assert.ok(!texts(target).includes('归还玉佩'));
 assert.ok(texts(target).includes('完成下一轮后，会显示后续计划和实际调用次数。'));
});

test('agent displays reusable plan without claiming independent checking',()=>{
 const target=new Element();
 renderPlan(target,{id:3,execution:{mode:'agent',model_calls:1}},doc,'## 近期安排\n<script>保留线索</script>');
 const all=texts(target);
 assert.ok(all.includes('第 3 回合 · 已保存 · 模型调用 1 次'));
 assert.ok(all.includes('近期安排'));
 assert.ok(all.includes('<script>保留线索</script>'));
 assert.ok(!all.includes('## 近期安排\n<script>保留线索</script>'));
 assert.ok(!all.some(value=>value.includes('已检查')));
});
