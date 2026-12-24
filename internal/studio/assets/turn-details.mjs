const titles = { location: '当前位置', inventory: '物品归属', relation: '人物关系', goal: '当前目标' };

export function stateChangeLabel(change) {
  const title = change.kind === 'knowledge' ? `${change.actor} · 已知信息` : change.kind === 'actor_field' ? `${change.actor} · 人物状态` : change.kind === 'world_field' ? '世界状态' : titles[change.kind] || change.kind;
  return [title, change.key].filter(Boolean).join(' · ');
}

// Read-only presentation of a committed turn's changes; never renders model text as HTML.
export function renderTurnDetails(turn, doc = globalThis.document) {
  const node = (tag, value = '', className = '') => {
    const element = doc.createElement(tag);
    element.textContent = value;
    element.className = className;
    return element;
  };
  const changes = turn.state_changes || [];
  const detail = node(changes.length ? 'details' : 'div', '', changes.length ? 'turn-state-details' : 'turn-tools');
  const summary = changes.length ? node('summary', '', 'turn-tools') : detail;
  summary.append(node('span', '已保存'));
  summary.append(node('span', '·'), node('span', changes.length ? `${changes.length} 项状态变化` : '本轮无状态变化'));
  if (turn.execution?.model_calls) summary.append(node('span', '·'), node('span', `模型调用 ${turn.execution.model_calls} 次`));
  if (!changes.length) return detail;

  detail.dataset.turnId = String(turn.id);
  summary.append(node('span', '展开查看', 'turn-expand-label'), node('span', '收起详情', 'turn-collapse-label'));
  const body = node('div', '', 'turn-change-body');
  body.append(node('h3', `第 ${turn.id} 回合 · 已保存的状态变化`));
  const rows = node('dl', '', 'turn-change-list');
  for (const change of changes) {
    const removed = change.value === '';
    const row = node('div', '', 'turn-change-row');
    row.append(node('dt', stateChangeLabel(change)), node('dd', removed ? '移除记录' : change.value, removed ? 'turn-change-removed' : ''));
    rows.append(row);
  }
  body.append(rows, node('p', '这里显示本回合保存的修改。最新状态可在最新正文下方查看。', 'turn-change-caption'));
  detail.append(summary, body);
  return detail;
}
