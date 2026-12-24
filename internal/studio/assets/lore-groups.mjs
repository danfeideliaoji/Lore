const rendered = new WeakMap();

export function renderLoreGroups(container, entries, identity, doc = document) {
  const signature = JSON.stringify([identity, entries]);
  if (rendered.get(container) === signature) return;
  const node = (tag, value, className) => {
    const element = doc.createElement(tag);
    element.textContent = value;
    if (className) element.className = className;
    return element;
  };
  const constant = entries.filter(item => item.source === 'always_on');
  const triggered = entries.filter(item => item.source !== 'always_on');
  const group = (label, items, empty) => {
    const detail = doc.createElement('details');
    detail.className = 'lore-group';
    detail.append(node('summary', `${label} · ${items.length}`));
    if (!items.length) detail.append(node('p', empty, 'lore-group-empty'));
    for (const item of items) {
      const entry = doc.createElement('details');
      entry.className = 'lore-item';
      entry.append(node('summary', item.name || '世界设定'));
      if (item.source === 'agent_read') {
        const start = item.offset || 0, size = item.rune_length || 0, total = item.total_runes || 0;
        const partial = total > 0 && (start > 0 || start + size < total);
        entry.append(node('p', `Agent 主动查阅${partial ? ' · 片段' : ''}`, 'lore-source'));
      } else if (item.source !== 'always_on' && item.matched_keys?.length) {
        entry.append(node('p', `触发词：${item.matched_keys.join('、')}`, 'lore-source'));
      }
      entry.append(node('p', item.content || '（该条目没有正文）', 'lore-text'));
      detail.append(entry);
    }
    return detail;
  };
  container.replaceChildren(
    group('常驻', constant, '本轮没有常驻条目。'),
    group('本次触发', triggered, '本轮没有触发或主动查阅的条目。'),
  );
  rendered.set(container, signature);
}
