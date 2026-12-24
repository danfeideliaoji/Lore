export function attachOpeningPicker(client, { document: doc = document, confirm: ask = message => globalThis.confirm(message) } = {}) {
  const panel = doc.getElementById('openingPanel'), select = doc.getElementById('openingSelect');
  const button = doc.getElementById('openingApplyBtn'), notice = doc.getElementById('openingNotice');
  let current, signature = '';
  function update(state) {
    current = state;
    const card = state.session?.card, presets = card?.openings || [];
    panel.hidden = !state.session?.has_card || (presets.length < 2 && !card?.opening_notice);
    const next = JSON.stringify([state.session?.memory?.story_id, card?.opening_id, presets]);
    if (next !== signature) {
      select.replaceChildren();
      for (const preset of presets) {
        const option = doc.createElement('option'); option.value = preset.id;
        option.textContent = `${preset.title} · ${Array.from(preset.content).slice(0, 24).join('')}`;
        select.append(option);
      }
      select.value = card?.opening_id || '';
      signature = next;
    }
    notice.textContent = card?.opening_notice || '';
    notice.hidden = !notice.textContent;
    select.hidden = button.hidden = presets.length < 2;
    const blocked = state.working || !state.connected || state.pending || state.recoveryRequired || state.session?.memory?.busy;
    select.disabled = Boolean(blocked);
    button.disabled = Boolean(blocked) || !presets.some(p => p.id === select.value) || select.value === card?.opening_id;
  }
  select.onchange = () => update(current);
  button.onclick = () => {
    if (button.disabled || !ask('切换开场会开始一个新故事，重置整棵剧情树，包括所有分支、回合、状态和计划。原日志保留。继续吗？')) return;
    void client.restart(select.value);
  };
  return client.subscribe(update);
}
