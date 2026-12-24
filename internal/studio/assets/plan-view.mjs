// Show committed planning as future intent; program validation is not model review.
export function renderPlan(target, turn, doc = target.ownerDocument, plan = turn?.plan || '') {
 target.replaceChildren();
 const text = (tag, value, className) => {
  const node = doc.createElement(tag); node.textContent = value;
  if (className) node.className = className;
  return node;
 };
 const note = turn?.director;
 if (turn?.execution?.mode === 'agent') {
  target.append(text('p', `第 ${turn.id} 回合 · 已保存 · 模型调用 ${turn.execution.model_calls} 次`, 'console-caption'));
  target.append(text('p', '后续故事计划', 'section-title'));
  if (plan) {
   const copy = doc.createElement('div'); copy.className = 'plan-copy';
   let paragraph = [], list = null;
   const flush = () => { if (paragraph.length) copy.append(text('p', paragraph.join('\n'))); paragraph = []; };
   for (const line of plan.split(/\r?\n/)) {
    const heading = /^(#{1,6})\s+(.+)$/.exec(line), item = /^\s*[-*+]\s+(.+)$/.exec(line);
    if (heading) { flush(); list = null; copy.append(text(heading[1].length <= 2 ? 'h3' : 'h4', heading[2])); }
    else if (item) {
     flush(); if (!list) { list = doc.createElement('ul'); copy.append(list); }
     list.append(text('li', item[1]));
    } else if (!line.trim()) { flush(); list = null; }
    else { list = null; paragraph.push(line); }
   }
   flush(); target.append(copy);
  } else target.append(text('p', '本轮没有启用或更新故事计划。', 'muted-copy'));
  target.append(text('p', '计划用于后续创作，可跨回合沿用；已发生的事件以剧情和当前状态为准。本轮完成程序校验，未进行独立模型复核。', 'form-hint'));
  return;
 }
 if (!note?.checked) {
  target.append(text('p', '完成下一轮后，会显示后续计划和实际调用次数。', 'muted-copy'));
  return;
 }
 target.append(text('p', `第 ${turn.id} 回合 · 已检查${note.revisions ? ` · 修正 ${note.revisions} 次` : ''}`, 'console-caption'));
 const rows = doc.createElement('dl'); rows.className = 'state-group';
 const row = (label, value) => {
  const node = doc.createElement('div'); node.className = 'state-row';
  node.append(text('dt', label), text('dd', value)); rows.append(node);
 };
 row('本轮目标', note.goal);
 row('行动理解', note.intent);
 row('规划时待确认', note.pending_outcomes?.join('；') || '没有额外待确认结果');
 row('依据设定', note.lore?.join('；') || '角色与当前剧情');
 row('待推进线索', note.threads?.join('；') || '暂无引用的未解决线索');
 if (note.npc_reactions?.length) row('人物反应安排', note.npc_reactions.join('；'));
 target.append(rows);
 target.append(text('p', '以上是生成前的规划；本轮实际发生的事件以剧情与当前状态为准。', 'form-hint'));
}
