import { storageKey } from './storage-key.mjs';
// Ported from Denova's StoryStateLedger, ChangesSummary, ledger-fields and number-meter
// at 1e2191c2fdfd524b7757118755b4123b24b5c71a (Apache-2.0).
// Uses the native DOM and this project's committed session. See third_party/denova/NOTICE.md.
import { stateChangeLabel } from './turn-details.mjs';

const WORLD = Symbol('world');
const DISPLAY_KEY = storageKey('state-display.v1');
const DISPLAY_MODES = [['preview', '预览'], ['expanded', '展开'], ['collapsed', '折叠']];

export function formatStateValue(value) {
  if (typeof value === 'boolean') return value ? '是' : '否';
  if (value !== null && typeof value === 'object') return JSON.stringify(value);
  return String(value);
}

function resolveNumberMeter(field, value) {
  if (!field || !Number.isFinite(value) || !Number.isFinite(field.min) ||
      !Number.isFinite(field.max) || field.max <= field.min) return null;
  const {min, max} = field;
  const position = numberPosition(value, min, max);
  if (min < 0 && max > 0) {
    const zero = numberPosition(0, min, max);
    if (value < 0) return {start: position, width: zero - position, zero, tone: 'negative'};
    if (value > 0) return {start: zero, width: position - zero, zero, tone: 'positive'};
    return {start: zero, width: 0, zero, tone: 'neutral'};
  }
  return {start: 0, width: position, tone: 'standard'};
}

function numberPosition(value, min, max) {
  return Math.min(100, Math.max(0, ((value - min) / (max - min)) * 100));
}

function ledgerViews(state) {
  const inventory = Object.entries(state.inventory || {});
  const actorFields = state.actor_fields || {};
  const byScope = scope => (state.schema?.fields || []).filter(field => field.scope === scope);
  const actorDefinitions = byScope('actor');
  const heldByActor = new Map();
  for (const entry of inventory) {
    const [, holder] = entry;
    if (!holder) continue;
    if (!heldByActor.has(holder)) heldByActor.set(holder, []);
    heldByActor.get(holder).push(entry);
  }
  const groups = (...items) => items.filter(([, , , entries]) => entries.length);
  const views = new Map();
  for (const actor of new Set([...Object.keys(actorFields), ...heldByActor.keys()])) {
    const actorGroups = groups(
      ['人物状态', 'overview', 'actor_field', Object.entries(actorFields[actor] || {}), actorDefinitions],
      ['持有物品', 'holdings', 'inventory', heldByActor.get(actor) || []],
    );
    if (actorGroups.length) views.set(actor, actorGroups);
  }
  const worldGroups = groups(
    ['当前位置', 'overview', 'location', state.location ? [['地点', state.location]] : []],
    ['物品归属', 'holdings', 'inventory', inventory],
    ['当前目标', 'details', 'goal', Object.entries(state.goals || {})],
    ['人物关系', 'details', 'relation', Object.entries(state.relations || {})],
    ['世界状态', 'overview', 'world_field', Object.entries(state.world_fields || {}), byScope('world')],
  );
  if (worldGroups.length) views.set(WORLD, worldGroups);
  return views;
}

const changeKey = (kind, key, actor) => JSON.stringify([kind, key || '', actor || '']);

function sameSavedValue(change, value) {
  if (!change || change.value === '') return false;
  if (change.kind !== 'actor_field' && change.kind !== 'world_field') return change.value === value;
  try { return JSON.stringify(JSON.parse(change.value)) === JSON.stringify(value); }
  catch { return false; }
}

function displayPreference(view) {
  try {
    const mode = view?.localStorage.getItem(DISPLAY_KEY);
    return DISPLAY_MODES.some(([id]) => id === mode) ? mode : 'preview';
  } catch { return 'preview'; }
}

export function createStoryStateLedger(onResize, { doc = globalThis.document, view = globalThis.window } = {}) {
  const node = (tag, text = '', className = '') => Object.assign(doc.createElement(tag), {textContent: text, className});
  const button = (label, className, click) => Object.assign(node('button', label, className), {type: 'button', onclick: click});
  const mobile = view?.matchMedia('(max-width: 600px)');
  let preference = displayPreference(view), mode = 'preview', currentTurn, selected, views = new Map(), delta = [];
  let changesByField = new Map();

  const element = node('section', '', 'story-state-ledger');
  const header = node('header', '', 'story-state-header');
  const caption = node('span', '', 'story-state-caption');
  const indicator = node('span', '✓', 'story-state-ready');
  indicator.setAttribute('aria-hidden', 'true');
  const options = node('select', '', 'story-state-display');
  options.setAttribute('aria-label', '状态栏默认显示');
  for (const [value, label] of DISPLAY_MODES) options.append(Object.assign(node('option', label), {value}));
  options.value = preference;
  options.onchange = () => {
    preference = options.value;
    try { view.localStorage.setItem(DISPLAY_KEY, preference); } catch { /* Keep the current choice. */ }
    setMode(preference);
  };
  const collapse = button('', 'story-state-collapse', () => setMode(mode === 'collapsed' ? 'preview' : 'collapsed'));
  const changes = node('div', '', 'story-state-ledger__summary');
  const body = node('div', '', 'story-state-body');
  const tabScroll = node('div', '', 'story-state-ledger__tabs-scroll');
  const tabs = node('div', '', 'story-state-ledger__tabs-list');
  const sections = node('div', '', 'story-state-ledger__sections');

  element.setAttribute('aria-label', '当前状态');
  body.id = 'storyStateBody';
  tabs.setAttribute('role', 'group');
  tabs.setAttribute('aria-label', '角色与世界状态');
  collapse.setAttribute('aria-controls', body.id);
  header.append(indicator, node('h2', '当前状态'), caption, options, collapse);
  tabScroll.append(tabs);
  body.append(tabScroll, sections);
  element.append(header, changes, body);

  function setMode(next) {
    mode = next;
    render();
    onResize();
  }

  mobile?.addEventListener('change', () => setMode(mobile.matches ? 'collapsed' : preference));

  function renderField(name, value, definition, change) {
    const field = node('div', '', 'story-state-ledger__field');
    const label = node('dt', '', 'story-state-field-head');
    label.append(node('span', name, 'story-state-ledger__field-label'));
    if (sameSavedValue(change, value)) label.append(node('span', '本轮更新', 'story-state-ledger__change-chip story-state-ledger__change-chip--neutral'));
    field.append(label);
    const detail = node('dd', '', 'story-state-ledger__block-text');
    const meter = resolveNumberMeter(definition, value);
    if (meter) {
      const signed = meter.zero !== undefined;
      const valueLabel = signed ? formatStateValue(value) : value + ' / ' + definition.max;
      label.append(node('span', valueLabel, 'story-state-meter-value'));
      const track = node('div', '', 'story-state-meter');
      track.setAttribute('role', 'meter');
      track.setAttribute('aria-label', name);
      track.setAttribute('aria-valuemin', definition.min);
      track.setAttribute('aria-valuemax', definition.max);
      track.setAttribute('aria-valuenow', value);
      track.setAttribute('aria-valuetext', valueLabel);
      const fill = node('span', '', 'story-state-meter-fill');
      fill.dataset.tone = meter.tone;
      fill.style.left = meter.start + '%';
      fill.style.width = meter.width + '%';
      track.append(fill);
      if (signed) {
        const zero = node('span', '', 'story-state-meter-zero');
        zero.style.left = meter.zero + '%';
        track.append(zero);
      }
      detail.append(track);
    } else if (Array.isArray(value) && value.length) {
      const list = node('ul', '', 'story-state-ledger__item-list');
      for (const item of value) list.append(node('li', formatStateValue(item), 'story-state-ledger__item-row'));
      detail.append(list);
    } else if (value && typeof value === 'object' && Object.keys(value).length) {
      const list = node('dl', '', 'story-state-object');
      for (const [key, item] of Object.entries(value)) list.append(node('dt', key), node('dd', formatStateValue(item)));
      detail.append(list);
    } else {
      detail.textContent = formatStateValue(value);
    }
    field.append(detail);
    return field;
  }

  function renderGroups() {
    const groups = views.get(selected) || [];
    const visible = mode === 'expanded' ? groups : groups.slice(0, 2);
    sections.replaceChildren();
    for (const [title, category, kind, entries, definitions] of visible) {
      const group = node('section', '', 'story-state-ledger__section');
      group.setAttribute('aria-label', title);
      group.dataset.decorated = 'true';
      const groupHeader = node('header', '', 'story-state-ledger__section-header');
      groupHeader.append(node('h3', title, 'story-state-ledger__section-title'), node('span', String(entries.length), 'story-state-ledger__section-count'));
      const grid = node('dl', '', 'story-state-ledger__grid');
      grid.dataset.group = category;
      for (const [name, value] of entries) {
        const key = changeKey(kind, kind === 'location' ? '' : name, kind === 'actor_field' ? selected : '');
        grid.append(renderField(name, value, definitions?.find(field => field.name === name), changesByField.get(key)));
      }
      group.append(groupHeader, grid);
      sections.append(group);
    }
    if (groups.length > 2) {
      const expanded = mode === 'expanded';
      const more = button(expanded ? '⌃ 收起到预览' : '⌄ 展开全部 · 另有 ' + (groups.length - 2) + ' 组',
        'story-state-ledger__mode-toggle', () => setMode(expanded ? 'preview' : 'expanded'));
      more.setAttribute('aria-expanded', String(expanded));
      sections.append(more);
    }
  }

  function render() {
    element.dataset.statePanelMode = mode;
    const collapsed = mode === 'collapsed';
    body.hidden = collapsed;
    changes.hidden = !delta.length || (collapsed && !mobile?.matches);
    collapse.textContent = collapsed ? '展开 ⌄' : '收起 ⌃';
    collapse.setAttribute('aria-expanded', String(!collapsed));
    options.hidden = Boolean(mobile?.matches);
    let index = 0;
    for (const key of views.keys()) tabs.children[index++].setAttribute('aria-pressed', String(key === selected));
    if (!collapsed) renderGroups();
  }

  function update(session) {
    if (!session?.has_card) return;
    const {memory} = session;
    const last = session.history?.at(-1);
    const turn = JSON.stringify([memory.story_id, last?.id]);
    const storyChanged = currentTurn?.story !== memory.story_id;
    if (currentTurn?.key !== turn) mode = mobile?.matches ? 'collapsed' : preference;
    currentTurn = {key: turn, story: memory.story_id};
    views = ledgerViews(memory.state || {});
    if (storyChanged || !views.has(selected)) selected = views.has(session.card?.name) ? session.card.name : views.keys().next().value;
    delta = last?.state_changes || [];
    changesByField = new Map(delta.map(change => [changeKey(change.kind, change.key, change.actor), change]));
    element.hidden = !views.size && !delta.length;
    caption.textContent = last ? '第 ' + last.id + ' 回合后' : '故事开场';
    changes.replaceChildren(node('span', delta.length + ' 项变化', 'story-state-ledger__summary-title'));
    const digest = node('span', '', 'story-state-summary-items');
    for (const [index, change] of delta.slice(0, 4).entries()) {
      if (index) digest.append(node('span', ' · '));
      const label = stateChangeLabel(change);
      const value = change.value === '' ? '已移除' : change.value;
      const compact = Array.from(value);
      const item = node('span', '', 'story-state-summary-item');
      item.title = label + ' · ' + value;
      item.append(node('span', label + ' '), node('strong', compact.length > 16 ? compact.slice(0, 16).join('') + '…' : value));
      digest.append(item);
    }
    if (delta.length > 4) digest.append(node('span', ' · 另有 ' + (delta.length - 4) + ' 项'));
    changes.append(digest);
    tabs.replaceChildren();
    for (const key of views.keys()) {
      const tab = button(key === WORLD ? '世界状态' : key, 'story-state-tab', () => {
        selected = key;
        render();
        onResize();
      });
      tabs.append(tab);
    }
    tabScroll.hidden = views.size < 2;
    render();
  }

  return {element, update};
}
