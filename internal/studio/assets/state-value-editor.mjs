import { storageKey } from './storage-key.mjs';
import { canEditStory } from './editor-state.mjs';

export function attachStateValueEditor(story, {document: doc = document, storage = localStorage, confirm = globalThis.confirm} = {}) {
  const id = name => doc.getElementById(name), dialog = id('stateValueDialog');
  let original = null, busy = false, dirty = false, serial = 0;
  const identity = () => ({project_id:story.snapshot().session?.project?.id, story_id:story.snapshot().session?.memory?.story_id});
  const sameStory = item => { const current = identity(); return item?.project_id === current.project_id && item?.story_id === current.story_id; };
  const key = item => storageKey(`state-value.v1.${item.project_id}.${item.story_id}`);
  const selected = () => original?.state?.schema?.fields?.[Number(id('stateValueField').value)];
  const draft = () => ({field:id('stateValueField').value, actor:id('stateValueActor').value, input:id('stateValueInput').value, remove:id('stateValueRemove').checked});
  function persist() { if (original && dirty) try { storage.setItem(key(original), JSON.stringify({original, draft:draft()})); } catch { id('stateValueStatus').textContent = '无法保存浏览器草稿，请及时保存。'; } }
  function changed() { dirty = true; persist(); }
  function render() {
    const field = selected();
    id('stateValueActorLabel').hidden = field?.scope !== 'actor';
    id('stateValueInput').disabled = busy || id('stateValueRemove').checked;
    id('stateValueField').disabled = busy; id('stateValueActor').disabled = busy;
    id('stateValueRemove').disabled = busy;
    id('stateValueHint').textContent = field ? ({string:'直接输入文本。', number:`输入数字${field.min !== undefined ? `，最小 ${field.min}` : ''}${field.max !== undefined ? `，最大 ${field.max}` : ''}。`, bool:'输入“是”或“否”。', enum:`输入以下选项之一：${(field.options || []).join('、')}。`, object:'输入 JSON 对象，例如 {"地点":"城门"}。', list:'输入 JSON 列表，例如 ["钥匙","信"]。'})[field.type] : '请先配置状态字段。';
    id('stateValueSave').disabled = busy || !field || !sameStory(original) || !canEditStory(story.snapshot());
    id('stateValueReload').disabled = busy || !original || !sameStory(original);
    id('stateValueOpen').disabled = busy || !story.snapshot().session?.has_card || !canEditStory(story.snapshot());
  }
  function populate() {
    const select = id('stateValueField'); select.replaceChildren();
    for (const [index, field] of (original?.state?.schema?.fields || []).entries()) {
      const opt = doc.createElement('option'); opt.value = String(index); opt.textContent = `${field.scope === 'actor' ? '人物' : '世界'} · ${field.name}`; select.append(opt);
    }
  }
  async function open() {
    if (busy || !canEditStory(story.snapshot())) return;
    const who = identity(), token = ++serial; if (!who.project_id || !who.story_id) return;
    dialog.showModal(); busy = true; id('stateValueStatus').textContent = '正在读取状态…'; render();
    try {
      const current = await story.json('/api/story/state-value?' + new URLSearchParams(who));
      if (token !== serial || !sameStory(current)) return;
      let saved; try { saved = JSON.parse(storage.getItem(key(current))); } catch { /* no draft */ }
      original = saved && sameStory(saved.original) ? saved.original : current; populate();
      const d = saved && sameStory(saved.original) ? saved.draft : null;
      id('stateValueField').value = d?.field ?? '0'; id('stateValueActor').value = d?.actor ?? story.snapshot().session?.card?.name ?? '';
      id('stateValueInput').value = d?.input ?? ''; id('stateValueRemove').checked = d?.remove ?? false; dirty = Boolean(d);
      id('stateValueStatus').textContent = d ? '已恢复未保存的状态草稿。' : '选择字段并填写需要保存的值。';
    } catch (error) { id('stateValueStatus').textContent = error.message; }
    finally { if (token === serial) { busy = false; render(); } }
  }
  function close() { if (busy) return; persist(); ++serial; dialog.close(); original = null; dirty = false; render(); }
  id('stateValueOpen').onclick = open; id('stateValueClose').onclick = close;
  dialog.addEventListener('cancel', event => {event.preventDefault(); close();});
  for (const name of ['stateValueField','stateValueActor','stateValueInput','stateValueRemove']) {
    id(name).oninput = () => { changed(); render(); };
  }
  id('stateValueReload').onclick = () => {
    if (busy || !original || !sameStory(original) || (dirty && !confirm('放弃状态草稿并重新读取吗？'))) return;
    try { storage.removeItem(key(original)); } catch { id('stateValueStatus').textContent = '无法清除浏览器草稿。'; return; }
    dirty = false; original = null; dialog.close(); void open();
  };
  id('stateValueForm').onsubmit = async event => {
    event.preventDefault(); const field = selected();
    if (busy || !field || !sameStory(original) || !canEditStory(story.snapshot())) return;
    const actor = field.scope === 'actor' ? id('stateValueActor').value.trim() : '';
    if (field.scope === 'actor' && !actor) { id('stateValueStatus').textContent = '请填写人物名称。'; return; }
    let value = '';
    if (!id('stateValueRemove').checked) {
      const input = id('stateValueInput').value;
      try {
        let parsed;
        if (field.type === 'string' || field.type === 'enum') parsed = input;
        else if (field.type === 'bool') { if (!['是','否','true','false'].includes(input.trim())) throw Error('请输入“是”或“否”。'); parsed = ['是','true'].includes(input.trim()); }
        else if (field.type === 'number') { if (!input.trim() || !Number.isFinite(Number(input))) throw Error('请输入有效数字。'); parsed = Number(input); }
        else parsed = JSON.parse(input);
        value = JSON.stringify(parsed);
      } catch (error) { id('stateValueStatus').textContent = `状态值无效：${error.message}`; return; }
    }
    const candidate = {project_id:original.project_id, story_id:original.story_id, expected_turn_id:original.expected_turn_id, revision:original.revision, change:{kind:field.scope === 'actor' ? 'actor_field' : 'world_field', key:field.name, actor, value}};
    busy = true; id('stateValueStatus').textContent = '正在保存状态…'; render();
    try {
      try { await story.json('/api/story/state-value', {method:'PUT', headers:{'Content-Type':'application/json'}, body:JSON.stringify(candidate)}); }
      catch (error) {
        if (sameStory(candidate)) try {
          const read = await story.json('/api/story/state-value?' + new URLSearchParams({project_id:candidate.project_id,story_id:candidate.story_id}));
          const current = field.scope === 'actor' ? read.state.actor_fields?.[actor]?.[field.name] : read.state.world_fields?.[field.name];
          if (sameStory(read) && (value === '' ? current === undefined : JSON.stringify(current) === JSON.stringify(JSON.parse(value)))) error = null;
        } catch { /* leave unconfirmed draft intact */ }
        if (error) throw error;
      }
      if (!sameStory(candidate)) { id('stateValueStatus').textContent = '故事已切换，原草稿保留。'; return; }
      try { storage.removeItem(key(candidate)); } catch { /* exact retry is safe */ }
      original = null; dirty = false; dialog.close(); await story.refresh();
    } catch (error) { id('stateValueStatus').textContent = `保存未确认：${error.message}。草稿已保留。`; }
    finally { busy = false; render(); }
  };
  story.subscribe(() => { if (original && !sameStory(original)) id('stateValueStatus').textContent = '作品或故事已切换，原草稿保留。'; render(); });
  return {open, close};
}
