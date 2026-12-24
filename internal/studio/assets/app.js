import { attachBranches } from './branches.mjs';
import { storageKey } from './storage-key.mjs';
import { StoryClient, bindPageLifecycle } from './story-client.mjs';
import { canEditStory } from './editor-state.mjs';
import { attachWorldBookEditor } from './worldbook-editor.js';
import { renderPlan } from './plan-view.mjs';
import { attachProjectEditor } from './project-editor.js';
import { attachWorkbench } from './workbench.mjs';
import { attachLiveTurn } from './live-turn.mjs';
import { attachOpeningPicker } from './opening-picker.mjs';
import { attachCharacterEditor } from './character-editor.mjs';
import { renderTurnDetails } from './turn-details.mjs';
import { renderTurnInspector } from './turn-inspector.mjs';
import { attachStateSchemaEditor } from './state-schema-editor.mjs';
import { attachStateValueEditor } from './state-value-editor.mjs';
import { createStoryStateLedger, formatStateValue } from './story-state-ledger.mjs';
import { renderLoreGroups } from './lore-groups.mjs';

const byId = id => document.getElementById(id);
const client = new StoryClient();
const branches = attachBranches(client);
const branchDrafts = new Map();
attachWorldBookEditor(client);
attachProjectEditor(client);
attachCharacterEditor(client);
attachOpeningPicker(client);
attachStateSchemaEditor(client);
attachStateValueEditor(client);
const input = byId('composerInput');
const playMode = byId('playMode'), roleplayCharacter = byId('roleplayCharacter');
const targetChars = byId('targetChars');
let previousSignature = '', previousConsoleSignature='', lastDraft = '', currentState;
let displayedStoryId = '';
const workbench = attachWorkbench();
const storyState = createStoryStateLedger(() => workbench.refreshScroll());
const renderLive = attachLiveTurn(byId('liveTurn'), byId('storyScroll'), { afterRender: () => workbench.refreshScroll() });
const text = (tag, content, className) => { const node = document.createElement(tag); node.textContent = content; if (className) node.className = className; return node; };

function renderStory(session) {
  const scroller = byId('storyScroll'), oldPosition = scroller.scrollTop;
  const expandedTurns = displayedStoryId === session?.memory?.story_id
    ? new Set([...byId('storyCanvas').querySelectorAll('.turn-state-details[open]')].map(node => node.dataset.turnId)) : new Set();
  const expandedInspectors = displayedStoryId === session?.memory?.story_id
    ? new Set([...byId('storyCanvas').querySelectorAll('.turn-inspector[open]')].map(node => node.dataset.turnId)) : new Set();
  const followLatest = displayedStoryId !== session?.memory?.story_id || scroller.scrollHeight - oldPosition - scroller.clientHeight < 160;
  displayedStoryId = session?.memory?.story_id;
  const navigation = byId('turnNavigation'); navigation.replaceChildren();
  for (const turn of (session?.history || []).slice(-8)) {
    const jump = text('button', '', 'turn-nav-item'); jump.type = 'button';
    jump.append(text('b', String(turn.id).padStart(2, '0')), text('span', turn.player_input));
    jump.title = `第 ${turn.id} 回合：${turn.player_input}`;
    jump.onclick = () => {
      const section = [...byId('storyCanvas').children].find(node => node.dataset.turnId === String(turn.id));
      section?.scrollIntoView({ block: 'start', behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' });
    };
    navigation.append(jump);
  }
  if (!navigation.children.length) navigation.append(text('p', '故事开始后，在这里回看足迹。', 'sidebar-empty'));
  const canvas = byId('storyCanvas'); canvas.replaceChildren();
  if (!session?.has_card) {
    const empty = text('section', '', 'empty-story'); empty.append(text('div', '序', 'empty-mark'), text('div', '你的下一个世界', 'story-kicker'), text('h2', '故事，从一个角色开始。'), text('p', '导入角色卡，带上人物与世界设定。\n写下一次相遇，让故事随你的行动展开。'));
    const actions = text('div', '', 'empty-actions');
    const choose = text('button', '＋ 导入角色卡', 'primary-button'); choose.id='emptyChooseCardBtn'; choose.type = 'button'; choose.onclick = chooseCard;
    const settings = text('button', '模型设置', 'quiet-button'); settings.type = 'button'; settings.onclick = openConfig;
    actions.append(choose, settings); empty.append(actions); canvas.append(empty); workbench.refreshScroll(); return;
  }
  const card = session.card;
  const heading = text('header', '', 'story-heading');
  heading.append(text('div', '正在继续的故事', 'story-kicker'), text('h1', card.name), text('p', `${card.world_book_name || '角色设定'} · ${card.world_book_entries} 条世界设定`)); canvas.append(heading);
  if (card.first_message) {
    const opening = text('section', '', 'story-turn'); opening.append(text('div', '故事开场', 'turn-label'), text('div', card.first_message, 'prose-section')); canvas.append(opening);
  }
  const history = session.history || [];
  for (const turn of history) {
    const section = text('section', '', 'story-turn'); section.dataset.turnId = turn.id;
    const label = text('div', `第 ${turn.id} 回合`, 'turn-label');
    if (turn.roleplay_as) {
      const perspective = text('span', `扮演 ${turn.roleplay_as}`, 'turn-perspective');
      perspective.title = turn.roleplay_as;
      label.append(perspective);
    }
    const copy = text('button', '复制正文', 'subtle-button'); copy.type = 'button'; copy.onclick = async () => { try { await navigator.clipboard.writeText(turn.model_output); copy.textContent = '已复制'; } catch { copy.textContent = '复制不可用'; } }; label.append(copy);
    if (session.branches?.length) {
      const fork = text('button', '从此处分支', 'subtle-button turn-fork');
      fork.type = 'button';
      fork.onclick = () => branches.open(turn.id);
      label.append(fork);
    }
    section.append(label, text('div', turn.player_input, 'turn-action'), text('div', turn.model_output, 'prose-section'));
    if (turn === history.at(-1)) section.append(storyState.element);
    const details = renderTurnDetails(turn);
    if (turn.state_changes?.length) {
      details.open = expandedTurns.has(String(turn.id));
      details.addEventListener('toggle', () => workbench.refreshScroll());
    }
    section.append(details);
    const inspector = renderTurnInspector(turn);
    inspector.open = expandedInspectors.has(String(turn.id));
    inspector.addEventListener('toggle', () => workbench.refreshScroll());
    section.append(inspector);
    canvas.append(section);
  }
  if (!history.length) canvas.append(storyState.element);
  requestAnimationFrame(() => { scroller.scrollTop = followLatest ? scroller.scrollHeight : oldPosition; workbench.refreshScroll(); });
}

function stateGroup(title, entries) {
  const group = text('section', '', 'state-group'); group.append(text('h3', title)); const rows = document.createElement('dl');
  for (const [key, value] of entries) { const row = text('div', '', 'state-row'); row.append(text('dt', key), text('dd', String(value))); rows.append(row); }
  group.append(rows); return group;
}

function typedStateGroup(title, entries, scope, schema, storyID, actor = '') {
  const group = document.createElement('details'); group.className = 'state-group'; group.open = true;
  group.append(text('summary', title));
  const rows = document.createElement('dl');
  const layoutKey = storageKey(`state-layout.v1.${storyID}.${scope}.${actor}`);
  let order = [];
  try { const saved = JSON.parse(localStorage.getItem(layoutKey)); if (Array.isArray(saved)) order = saved.filter(x => typeof x === 'string'); } catch { /* use schema order */ }
  const rank = key => { const n = order.indexOf(key); return n < 0 ? Number.MAX_SAFE_INTEGER : n; };
  entries = [...entries].sort((a,b) => rank(a[0]) - rank(b[0]));
  const persistOrder = () => { try { localStorage.setItem(layoutKey, JSON.stringify([...rows.children].map(row => row.dataset.field))); } catch { /* display still works in this session */ } };
  let dragged = null;
  for (const [key, value] of entries) {
    const row = text('div', '', 'state-row'), detail = document.createElement('dd');
    row.dataset.field = key; row.draggable = true;
    const field = schema.find(item => item.scope === scope && item.name === key);
    detail.append(text('span', formatStateValue(value)));
    if (typeof value === 'number' && Number.isFinite(field?.min) && Number.isFinite(field?.max) && field.max > field.min) {
      const meter = document.createElement('meter'); meter.min = field.min; meter.max = field.max; meter.value = value;
      meter.setAttribute('aria-label', `${key}，${value}，范围 ${field.min} 至 ${field.max}`); detail.append(meter);
    }
    const controls = document.createElement('span'); controls.className = 'state-order-controls';
    const up = text('button', '↑'); up.type = 'button'; up.setAttribute('aria-label', `上移${key}`);
    const down = text('button', '↓'); down.type = 'button'; down.setAttribute('aria-label', `下移${key}`);
    up.onclick = () => { if (row.previousElementSibling) { rows.insertBefore(row, row.previousElementSibling); persistOrder(); } };
    down.onclick = () => { if (row.nextElementSibling) { rows.insertBefore(row.nextElementSibling, row); persistOrder(); } };
    row.ondragstart = () => { dragged = row; }; row.ondragend = () => { dragged = null; };
    row.ondragover = event => { if (dragged && dragged !== row) event.preventDefault(); };
    row.ondrop = event => { event.preventDefault(); if (dragged && dragged !== row) { rows.insertBefore(dragged, row); persistOrder(); } };
    controls.append(up, down); detail.append(controls);
    row.append(text('dt', key), detail); rows.append(row);
  }
  group.append(rows); return group;
}

function renderConsole(session) {
  const memory = session?.memory || {}, state = memory.state || {};
  byId('stateContent').replaceChildren(); const target = byId('stateContent');
  if (state.location) target.append(stateGroup('当前位置', [['地点', state.location]]));
  for (const [key, title] of [['inventory', '物品归属'], ['relations', '人物关系'], ['goals', '当前目标']]) {
    if (Object.keys(state[key] || {}).length) target.append(stateGroup(title, Object.entries(state[key])));
  }
  const schema = state.schema?.fields || [];
  if (Object.keys(state.world_fields || {}).length) target.append(typedStateGroup('世界状态', Object.entries(state.world_fields), 'world', schema, memory.story_id));
  for (const [actor, fields] of Object.entries(state.actor_fields || {})) target.append(typedStateGroup(`${actor} · 人物状态`, Object.entries(fields), 'actor', schema, memory.story_id, actor));
  if (!target.children.length) target.append(text('p', '随着剧情推进，地点、物品、关系和其他状态会记录在这里。', 'muted-copy'));
  byId('stateCaption').textContent = memory.turn_id ? `当前状态 · 已有 ${memory.turn_id} 个回合` : target.querySelector('dl') ? '当前状态 · 故事初始阶段' : '尚未记录剧情状态';
  byId('summaryText').textContent = memory.summary?.text || '较早剧情需要压缩时，会在这里保留重要事件与未解决的线索。';
  byId('summaryCaption').textContent = memory.summary?.covered_turn ? `覆盖到第 ${memory.summary.covered_turn} 回合 · 原文保留` : '最近剧情仍以完整回合提供';
  const lore = byId('loreContent');
  const last = session?.history?.at(-1);
  byId('overviewLocation').textContent = state.location || (session?.has_card ? '故事刚刚开始' : '等待故事开始');
  byId('overviewTurn').textContent = memory.turn_id || 0;
  byId('overviewLore').textContent = last?.matched_lore?.length || 0;
  byId('overviewCalls').textContent = last?.execution?.model_calls || '—';
  renderPlan(byId('planContent'), last, document, memory.plan);
  renderLoreGroups(lore, last?.matched_lore || [], [memory.story_id, last?.id], document);
  byId('cardName').textContent = session?.card?.name || '尚未选择角色卡';
  byId('cardDescription').textContent = session?.card?.description_preview || '载入角色卡后，可查看人物与背景设定。';
  const warnings = [...(session?.card?.warnings || []).map(w => w.message), ...(session?.card?.unsupported_scripts || []).map(name => `未执行卡片脚本：${name}`)];
  byId('cardWarnings').textContent = warnings.join('\n');
}

client.subscribe(state => {
  const oldID = currentState?.session?.memory?.story_id;
  const newID = state.session?.memory?.story_id;
  if (oldID && oldID !== newID && state.session?.branches?.some(b => b.id === oldID)) {
    for (const key of branchDrafts.keys()) {
      if (!state.session.branches.some(b => b.id === key)) branchDrafts.delete(key);
    }
    if (input.value) branchDrafts.set(oldID, input.value);
    else branchDrafts.delete(oldID);
    input.value = branchDrafts.get(newID) || '';
  }
  currentState = state;
  branches.update(state);
  renderLive(state.live);
  const session = state.session;
  const signature = JSON.stringify([session?.memory?.story_id, session?.memory?.turn_id, session?.has_card, session?.card?.name, session?.card?.first_message]);
  if (signature !== previousSignature) { renderStory(session); previousSignature = signature; }
  const consoleSignature=JSON.stringify([session?.card,session?.memory,session?.history?.at(-1)?.matched_lore,session?.history?.at(-1)?.director]);
  if(consoleSignature!==previousConsoleSignature){storyState.update(session);renderConsole(session);previousConsoleSignature=consoleSignature;}
  if (state.draft !== lastDraft) { input.value = state.draft; lastDraft = state.draft; }
  byId('bookName').textContent = session?.card?.name || '选择角色卡';
  byId('characterInitial').textContent = Array.from(session?.card?.name || '人')[0];
  byId('sidebarProjectName').textContent = session?.project?.title || '我的作品';
  byId('sidebarTurnCount').textContent = session?.memory?.turn_id || 0;
  byId('storyProgress').textContent = session?.memory?.turn_id ? `已保存 ${session.memory.turn_id} 回合` : '尚未开始';
  byId('modelStatusDot').classList.toggle('connected', Boolean(session?.is_configured));
  byId('planningBadge').textContent = session?.llm?.planning_enabled !== false ? '故事计划开启' : '故事计划关闭';
  byId('storyName').textContent = session?.card?.name || '新故事';
  byId('modelName').textContent = session?.llm?.model || '模型设置';
  byId('modelState').textContent = session?.is_configured ? '模型已配置' : '请配置模型';
  byId('saveState').textContent = !state.connected ? '连接待恢复' : session?.memory?.persistent ? '本地存档' : '内存故事';
  byId('composerStatus').textContent = state.status;
  byId('playModeControls').hidden = !session?.has_card || !session?.memory?.persistent;
  playMode.value = state.playMode.mode;
  roleplayCharacter.hidden = state.playMode.mode !== 'roleplay';
  if (roleplayCharacter.value !== state.playMode.character) roleplayCharacter.value = state.playMode.character;
  byId('errorNotice').hidden = !state.error; byId('errorNotice').textContent = state.error;
  byId('pendingNotice').hidden = !state.pending;
  byId('pendingLabel').textContent = state.recoveryRequired ? '上次行动的存档待恢复' : '上次行动尚待确认';
  updateSendButton(); input.disabled = state.working || Boolean(state.pending);
  workbench.updateComposer();
  byId('composerSendBtn').textContent = state.working && state.pending ? '生成中' : '发送';
  const mutationBlocked=!canEditStory(state);
  for (const button of byId('storyCanvas').getElementsByClassName('turn-fork')) {
    if (button.disabled !== mutationBlocked) button.disabled = mutationBlocked;
  }
  for (const id of ['chooseCardBtn', 'mobileCardBtn', 'restartBtn']) byId(id).disabled = mutationBlocked;
  if(byId('emptyChooseCardBtn'))byId('emptyChooseCardBtn').disabled=mutationBlocked;
  byId('restartBtn').disabled ||= !session?.has_card || !state.connected;
  byId('retryBtn').disabled = state.working || !state.connected || Boolean(session?.memory?.busy);
  byId('checkReplyBtn').disabled = state.working;
  byId('refreshBtn').disabled = state.working; byId('configSaveBtn').disabled = state.working;
  byId('syncBtn').disabled=state.working;
  for (const button of document.querySelectorAll('[data-project-page]')) button.disabled = !state.connected || !session?.project;
  if (session?.llm && !byId('configDialog').open) {
    byId('apiBase').value = session.llm.api_base || ''; byId('modelInput').value = session.llm.model || '';
    byId('planningEnabled').checked = session.llm.planning_enabled !== false;
    byId('maxTurnCalls').value = session.llm.max_turn_calls || 5;
  }
});

function updateSendButton() {
  const state = currentState, session = state?.session;
  const blocked = !canEditStory(state) || !session?.has_card || !session?.is_configured;
  const missingRole = state?.playMode.mode === 'roleplay' && !state.playMode.character.trim();
  byId('composerSendBtn').disabled = Boolean(blocked) || missingRole || !targetChars.validity.valid || !input.value.trim() || Array.from(input.value).length > 2000;
}
targetChars.addEventListener('input', updateSendButton);
playMode.addEventListener('change', () => {
  const character = roleplayCharacter.value.trim() || currentState.session?.card?.name || '';
  client.setPlayMode(playMode.value, character);
});
roleplayCharacter.addEventListener('input', () => client.setPlayMode('roleplay', roleplayCharacter.value));
roleplayCharacter.addEventListener('keydown', event => {
  if (event.key === 'Enter' && !event.isComposing) event.preventDefault();
});
input.addEventListener('input', () => { updateSendButton(); workbench.updateComposer(); });

function chooseCard() {
  if (currentState.working || !currentState.connected || currentState.pending || currentState.recoveryRequired) return;
  if (currentState.session?.has_card && !confirm('换卡会重置整棵剧情树，包括所有分支。旧日志保留。继续吗？')) return;
  byId('cardFile').click();
}
for (const id of ['chooseCardBtn', 'mobileCardBtn']) byId(id).onclick = chooseCard;
byId('cardFile').onchange = async event => { const file = event.target.files[0]; if (file) await client.upload(file); event.target.value = ''; };
byId('actionForm').onsubmit = event => { event.preventDefault(); void client.send(input.value, Number(targetChars.value)); };
input.addEventListener('keydown', event => { if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) { event.preventDefault(); if (!byId('composerSendBtn').disabled) byId('actionForm').requestSubmit(); } });
byId('retryBtn').onclick = () => client.retry(); byId('checkReplyBtn').onclick = () => client.refresh();
byId('refreshBtn').onclick = () => client.refresh();
byId('syncBtn').onclick=()=>client.refresh();
byId('restartBtn').onclick = () => { if (confirm('从角色开场重新开始会重置整棵剧情树，包括所有分支。旧日志保留。继续吗？')) void client.restart(); };
function openConfig() { byId('configDialog').showModal(); byId('apiKey').value = ''; byId('clearKey').checked = false; byId('configError').textContent=''; }
byId('modelName').onclick = openConfig; byId('settingsBtn').onclick = openConfig;
byId('closeConfigBtn').onclick = () => byId('configDialog').close();
byId('configForm').onsubmit = async event => {
  event.preventDefault(); const key = byId('apiKey').value;
  const ok = await client.configure({ api_base: byId('apiBase').value, model: byId('modelInput').value, api_key: key, clear_api_key: byId('clearKey').checked,
    planning_enabled: byId('planningEnabled').checked, max_turn_calls: Number(byId('maxTurnCalls').value) });
  if (ok) byId('configDialog').close(); else byId('configError').textContent = client.snapshot().error;
};
byId('configDialog').addEventListener('close',()=>{byId('apiKey').value='';});
window.addEventListener('online', () => client.refresh());
window.addEventListener('focus', () => { if (client.snapshot().pending || !client.snapshot().connected) void client.refresh(); });
bindPageLifecycle(client,window);
void client.refresh();
