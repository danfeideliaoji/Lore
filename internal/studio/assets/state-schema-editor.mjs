import { storageKey } from './storage-key.mjs';
import { canEditStory } from './editor-state.mjs';
import { addStatePreset } from './state-presets.mjs';

// Drafts retain the version from which they were edited; a stale draft can
// never silently replace another story or a newer journal revision.
export function attachStateSchemaEditor(story, { document: doc = document, storage = localStorage, confirm = globalThis.confirm } = {}) {
  const id = name => doc.getElementById(name);
  const dialog = id('stateSchemaDialog'), list = id('stateSchemaFields'), status = id('stateSchemaStatus');
  let original = null, fields = [], busy = false, serial = 0, dirty = false;
  const identity = () => ({ project_id: story.snapshot().session?.project?.id, story_id: story.snapshot().session?.memory?.story_id });
  const sameStory = a => { const b = identity(); return a?.project_id === b.project_id && a?.story_id === b.story_id; };
  const key = a => storageKey(`state-schema.v1.${a.project_id}.${a.story_id}`);
  const saveDraft = () => { if (original && dirty) { try { storage.setItem(key(original), JSON.stringify({ original, fields })); } catch { status.textContent = '无法保存浏览器草稿，请及时保存字段。'; } } };
  const changed = () => { dirty = true; saveDraft(); };
  const normalized = schema => JSON.stringify((schema.fields || []).map(f => [f.scope, f.name, f.type, f.min ?? null, f.max ?? null, f.options || [], f.description || '', f.update_instruction || '']));
  function text(tag, content) { const n = doc.createElement(tag); n.textContent = content; return n; }
  function control(label, input) { const box = doc.createElement('label'); box.append(text('span', label), input); return box; }
  function render() {
    list.replaceChildren();
    fields.forEach((field, index) => {
      const section = doc.createElement('section'); section.className = 'console-card';
      const scope = doc.createElement('select');
      for (const [value, title] of [['actor','人物'], ['world','世界']]) { const opt = text('option', title); opt.value = value; scope.append(opt); }
      scope.value = field.scope;
      const name = doc.createElement('input'); name.type = 'text'; name.maxLength = 80; name.value = field.name; name.className = 'form-input';
      const type = doc.createElement('select');
      for (const [value, title] of [['string','文本'],['number','数字'],['bool','是 / 否'],['enum','单选'],['object','对象'],['list','列表']]) { const opt = text('option', title); opt.value = value; type.append(opt); }
      type.value = field.type;
      const min = doc.createElement('input'); min.type = 'number'; min.step = 'any'; min.value = field.min ?? ''; min.className = 'form-input';
      const max = doc.createElement('input'); max.type = 'number'; max.step = 'any'; max.value = field.max ?? ''; max.className = 'form-input';
      const options = doc.createElement('textarea'); options.value = (field.options || []).join('\n'); options.className = 'form-input';
      const description = doc.createElement('textarea'); description.value = field.description || ''; description.maxLength = 1000; description.className = 'form-input';
      const instruction = doc.createElement('textarea'); instruction.value = field.update_instruction || ''; instruction.maxLength = 1000; instruction.className = 'form-input';
      const numberBox = doc.createElement('div'); numberBox.append(control('最小值（可空）', min), control('最大值（可空）', max));
      const enumBox = control('选项（每行一项）', options);
      numberBox.hidden = field.type !== 'number'; enumBox.hidden = field.type !== 'enum';
      scope.onchange = () => { field.scope = scope.value; changed(); };
      name.oninput = () => { field.name = name.value; changed(); };
      type.onchange = () => { field.type = type.value; delete field.min; delete field.max; delete field.options; changed(); render(); };
      const numberUpdate = () => { if (min.value === '') delete field.min; else field.min = Number(min.value); if (max.value === '') delete field.max; else field.max = Number(max.value); changed(); };
      min.oninput = max.oninput = numberUpdate;
      options.oninput = () => { field.options = options.value.split('\n').map(v => v.trim()).filter(Boolean); changed(); };
      description.oninput = () => { field.description = description.value; changed(); };
      instruction.oninput = () => { field.update_instruction = instruction.value; changed(); };
      const remove = text('button', '移除字段'); remove.type = 'button'; remove.className = 'quiet-button';
      remove.onclick = () => { fields.splice(index, 1); changed(); render(); };
      section.append(control('范围', scope), control('字段名称', name), control('类型', type), numberBox, enumBox, control('字段说明', description), control('何时更新', instruction), remove);
      list.append(section);
    });
    id('stateSchemaSave').disabled = busy || !original || !sameStory(original) || !canEditStory(story.snapshot());
    id('stateSchemaAdd').disabled = busy || fields.length >= 128;
    id('stateSchemaReload').disabled = busy || !original || !sameStory(original);
    id('stateSchemaApplyPreset').disabled = busy || !original || !sameStory(original);
    id('stateSchemaOpen').disabled = busy || !story.snapshot().session?.has_card || !canEditStory(story.snapshot());
  }
  async function open() {
    if (busy || !canEditStory(story.snapshot())) return;
    const who = identity(), token = ++serial;
    if (!who.project_id || !who.story_id) return;
    dialog.showModal(); busy = true; status.textContent = '正在读取字段…'; render();
    try {
      const current = await story.json('/api/story/state-schema?' + new URLSearchParams(who));
      if (token !== serial || !sameStory(current)) return;
      let draft; try { draft = JSON.parse(storage.getItem(key(current))); } catch { /* no draft */ }
      if (draft && sameStory(draft.original) && Array.isArray(draft.fields)) { original = draft.original; fields = draft.fields; dirty = true; status.textContent = '已恢复未保存的字段草稿。'; }
      else { original = current; fields = structuredClone(current.schema.fields || []); dirty = false; status.textContent = '修改后点击保存。'; }
    } catch (error) { status.textContent = error.message; }
    finally { if (token === serial) { busy = false; render(); } }
  }
  function close() { if (busy) return; saveDraft(); ++serial; dialog.close(); original = null; fields = []; render(); }
  id('stateSchemaOpen').onclick = open;
  id('stateSchemaClose').onclick = close;
  dialog.addEventListener('cancel', event => { event.preventDefault(); close(); });
  id('stateSchemaAdd').onclick = () => { if (busy || !original) return; fields.push({scope:'actor',name:'',type:'string'}); changed(); render(); };
  id('stateSchemaApplyPreset').onclick = () => {
    if (busy || !original) return;
    const preset = id('stateSchemaPreset').value;
    if (!preset) { status.textContent = '请先选择题材预设。'; return; }
    try { const before = fields.length; fields = addStatePreset(fields, preset); if (fields.length !== before) changed(); status.textContent = `已添加 ${fields.length - before} 项预设字段；相同名称保留原设置。`; render(); }
    catch (error) { status.textContent = error.message; }
  };
  id('stateSchemaReload').onclick = () => {
    if (busy || !original || !sameStory(original) || (dirty && !confirm('放弃这份字段草稿并重新读取吗？'))) return;
    try { storage.removeItem(key(original)); } catch { status.textContent = '无法清除浏览器草稿。'; return; }
    dirty = false; original = null; fields = []; dialog.close(); void open();
  };
  id('stateSchemaForm').onsubmit = async event => {
    event.preventDefault();
    if (busy || !original || !sameStory(original) || !canEditStory(story.snapshot())) return;
    const candidate = { ...original, schema: { fields: structuredClone(fields) } };
    busy = true; status.textContent = '正在保存字段…'; render();
    try {
      try {
        await story.json('/api/story/state-schema', {method:'PUT', headers:{'Content-Type':'application/json'}, body:JSON.stringify(candidate)});
      } catch (error) {
        if (sameStory(candidate)) {
          try {
            const read = await story.json('/api/story/state-schema?' + new URLSearchParams({project_id:candidate.project_id, story_id:candidate.story_id}));
            if (sameStory(read) && normalized(read.schema) === normalized(candidate.schema)) error = null;
          } catch { /* keep the draft until the result can be confirmed */ }
        }
        if (error) throw error;
      }
      if (!sameStory(candidate)) { status.textContent = '故事已切换，原草稿已保留。'; return; }
      try { storage.removeItem(key(candidate)); } catch { /* a repeated save is harmless */ }
      original = null; fields = []; dirty = false; dialog.close(); await story.refresh();
    } catch (error) { status.textContent = `保存未确认：${error.message}。草稿已保留，请重新读取后确认。`; }
    finally { busy = false; render(); }
  };
  story.subscribe(() => { if (original && !sameStory(original)) status.textContent = '作品或故事已切换，原草稿保留；请关闭后返回原故事。'; render(); });
  return { open, close };
}
