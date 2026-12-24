import { canEditStory } from './editor-state.mjs';

const byId = id => document.getElementById(id);
const node = (tag, text, className) => {
  const el = document.createElement(tag);
  if (className) el.className = className;
  el.textContent = text;
  return el;
};
const action = (label, handler) => {
  const button = node('button', label, 'subtle-button');
  button.type = 'button';
  button.onclick = handler;
  return button;
};
const position = turn => turn ? '第 ' + turn + ' 回合后' : '故事开场';

export function attachBranches(client) {
  const dialog = byId('branchDialog'), trigger = byId('branchBtn'), tree = byId('branchTree');
  const turn = byId('branchTurn'), name = byId('branchName'), submit = byId('branchSubmit');
  const cancel = byId('cancelRename'), error = byId('branchError');
  let state, renaming, revision, saving = false;

  function message(value = '') {
    error.hidden = !value;
    error.textContent = value;
  }

  function edit(line) {
    renaming = line?.id;
    name.value = line?.name || '';
    byId('branchTitle').textContent = line ? '重命名分支' : '新建分支';
    byId('branchPoint').hidden = Boolean(line);
    cancel.hidden = !line;
    submit.textContent = line ? '保存名称' : '创建并进入';
    message();
    if (dialog.open) { name.focus(); name.select(); }
  }

  function render(selected) {
    const { branches, history, memory, branch_revision } = state.session;
    revision = branch_revision;
    byId('branchCount').textContent = branches.length + ' 条故事线';
    const children = new Map();
    for (const line of branches) {
      if (!children.has(line.parent_id)) children.set(line.parent_id, []);
      children.get(line.parent_id).push(line);
    }
    function group(parent) {
      const list = node('ol', '');
      for (const line of children.get(parent)) {
        const active = line.id === memory.story_id;
        const item = node('li', ''), row = node('div', '', 'branch-row');
        const info = node('div', '', 'branch-info'), title = node('strong', line.name);
        const origin = line.parent_id ? position(line.fork_turn) + '分出' : '起点';
        info.append(title, node('small', origin + ' · 已保存 ' + line.turn_count + ' 回合'));
        row.append(info);
        if (active) {
          row.setAttribute('aria-current', 'true');
          row.append(node('span', '当前', 'branch-current'));
        } else {
          const enter = action('切换', () => save({ op: 'switch', id: line.id }));
          enter.classList.add('branch-switch');
          row.append(enter);
        }
        row.append(action('重命名', () => edit(line)));
        if (line.parent_id && !active && !children.has(line.id)) {
          const remove = action('删除', () => {
            if (confirm('删除分支「' + line.name + '」？这条线将无法再打开，其他路线不受影响。')) {
              void save({ op: 'delete', id: line.id });
            }
          });
          remove.classList.add('branch-remove');
          row.append(remove);
        }
        item.append(row);
        if (children.has(line.id)) item.append(group(line.id));
        list.append(item);
      }
      return list;
    }
    tree.replaceChildren(group(undefined));
    turn.replaceChildren(new Option('故事开场', '0'));
    for (const t of history || []) {
      const preview = Array.from(t.player_input.replace(/\s+/g, ' ')).slice(0, 26).join('');
      turn.add(new Option(position(t.id) + ' · ' + preview, String(t.id)));
    }
    turn.value = String(selected ?? memory.turn_id);
    edit();
  }

  async function save(change) {
    if (saving || !canEditStory(state)) return;
    if (revision !== state.session.branch_revision) {
      render();
      message('剧情已更新，请重新选择。');
      return;
    }
    saving = true;
    byId('branchForm').inert = tree.inert = true;
    message();
    try {
      const ok = await client.branch(change);
      if (!dialog.open) return;
      if (ok && ['switch', 'fork'].includes(change.op)) dialog.close();
      else {
        if (state.session?.branches?.length && revision !== state.session.branch_revision) render();
        if (!ok) message(state.error || '操作未确认，请刷新后检查剧情树。');
      }
    } finally {
      saving = false;
      byId('branchForm').inert = tree.inert = false;
    }
  }

  function open(selected) {
    if (trigger.disabled || trigger.hidden || saving) return;
    render(selected);
    dialog.showModal();
    tree.querySelector('[aria-current]')?.scrollIntoView({ block: 'nearest' });
    if (selected !== undefined) name.focus();
  }

  trigger.onclick = () => open();
  byId('closeBranches').onclick = () => dialog.close();
  cancel.onclick = () => edit();
  byId('branchForm').onsubmit = event => {
    event.preventDefault();
    const value = name.value.trim(), lines = state.session.branches;
    if (!value || Array.from(value).length > 40 || /\p{Cc}/u.test(value)) return message('请输入 1 至 40 个字符的名称。');
    if (lines.some(b => b.name === value)) return message('已有同名故事线，请换个名称。');
    if (!renaming && lines.length >= 128) return message('已达 128 条故事线上限，请先删除不需要的末端分支。');
    void save(renaming ? { op: 'rename', id: renaming, name: value } : { op: 'fork', turn: Number(turn.value), name: value });
  };
  return { open, update(next) {
    state = next;
    const line = state.session?.branches?.find(b => b.id === state.session.memory.story_id);
    trigger.hidden = !line;
    trigger.disabled = !canEditStory(state);
    byId('branchActive').textContent = line?.name || '';
    trigger.title = line ? '当前故事线 · ' + line.name : '';
    if (!line && dialog.open) dialog.close();
  } };
}
