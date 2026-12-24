import { canEditStory } from './editor-state.mjs';
import { storageKey } from './storage-key.mjs';
// Same-origin story transport. The server journal remains the story authority.
import { readActionStream, newLiveAction, accumulateAction } from './action-stream.mjs';
const pendingKey = storageKey('pending.v1');
const playModeKey = storyID => storageKey(`play-mode.v1.${storyID}`);
const defaultPlayMode = () => ({ mode: 'world', character: '' });
const validRoleplayName = name => typeof name === 'string' && name === name.trim() &&
  Array.from(name).length <= 512 && !/\p{Cc}/u.test(name);
const validTargetChars = value => Number.isInteger(value) && value >= 1 && value <= 8000;

export class StoryClient {
  constructor({ fetch = globalThis.fetch.bind(globalThis), storage = globalThis.localStorage, uuid = () => globalThis.crypto.randomUUID(), timeout } = {}) {
    this.fetch = fetch; this.storage = storage; this.uuid = uuid; this.timeout = timeout;
    this.listeners = new Set(); this.controllers = new Set(); this.disposed = false;
    let pending = null;
    try {
      const candidate = JSON.parse(storage.getItem(pendingKey));
      if (candidate && typeof candidate.action === 'string' && Array.from(candidate.action).length <= 2000 &&
          typeof candidate.request_id === 'string' && candidate.request_id.length <= 128 && candidate.request_id &&
          typeof candidate.story_id === 'string' && candidate.story_id && candidate.story_id.length <= 128 &&
          Number.isInteger(candidate.expected_turn_id) && candidate.expected_turn_id >= 0 &&
          (candidate.roleplay_as === undefined || validRoleplayName(candidate.roleplay_as)) &&
          (candidate.target_chars === undefined || validTargetChars(candidate.target_chars))) pending = candidate;
    } catch { /* A failed read does not authorize an untracked write later. */ }
    this.value = { session: null, pending, live: null, working: false, connected: false, draft: pending?.action || '',
      playMode: defaultPlayMode(),
      status: '正在读取故事存档…', error: '', recoveryRequired: pending?.recovery_required === true };
  }

  snapshot() { return structuredClone(this.value); }
  subscribe(listener) { this.listeners.add(listener); listener(this.snapshot()); return () => this.listeners.delete(listener); }
  emit() { if (!this.disposed) for (const listener of this.listeners) listener(this.snapshot()); }

  setPlayMode(mode, character = this.value.playMode.character) {
    const storyID = this.value.session?.memory?.story_id;
    if (this.disposed || !storyID || (mode !== 'world' && mode !== 'roleplay') || typeof character !== 'string') return;
    this.value.playMode = { mode, character };
    try { this.storage.setItem(playModeKey(storyID), JSON.stringify(this.value.playMode)); }
    catch { /* Keep the selection in memory when browser storage is unavailable. */ }
    this.emit();
  }

  async json(path, options = {}) {
    const controller = new AbortController(); this.controllers.add(controller);
    const timer = setTimeout(() => controller.abort(), this.timeout ?? (path === '/api/action' ? 370000 : path.startsWith('/api/project/context?') ? 120000 : 15000));
    try {
      const response = await this.fetch(path, { ...options, signal: controller.signal });
      let data; try { data = await response.json(); } catch { throw Error('服务返回无法读取的内容，请检查连接后读取存档。'); }
      if (!response.ok) {
        const error = Error(data.error || `请求失败（${response.status}）`);
        error.status = response.status; error.commitUnknown = data.commit_unknown === true; throw error;
      }
      return data;
    } finally { clearTimeout(timer); this.controllers.delete(controller); }
  }

  persist(pending) {
    try { this.storage.setItem(pendingKey, JSON.stringify(pending)); }
    catch { throw Error('无法保存待确认行动，请允许浏览器本地存储后再发送。'); }
  }

  clearPending(keepPreview = false) {
    try {
      const saved = JSON.parse(this.storage.getItem(pendingKey));
      if (!saved || saved.request_id === this.value.pending?.request_id) this.storage.removeItem(pendingKey);
    } catch { /* The live snapshot still resolves the action if removal fails. */ }
    this.value.pending = null;
    if (!keepPreview) this.value.live = null;
    this.value.recoveryRequired = false;
  }

  async observe() {
    const session = await this.json('/api/session');
    if (this.disposed) return false;
    if (!session.memory || !Array.isArray(session.history ?? []) || !Number.isInteger(session.memory.turn_id) ||
        (session.history?.length || 0) !== session.memory.turn_id) throw Error('故事存档版本不一致，请重新读取。');
    const previousMemory = this.value.session?.memory;
    if (!this.value.pending && (previousMemory?.story_id !== session.memory.story_id ||
        previousMemory?.turn_id !== session.memory.turn_id)) this.value.live = null;
    if (previousMemory?.story_id !== session.memory.story_id) {
      this.value.playMode = defaultPlayMode();
      try {
        const saved = JSON.parse(this.storage.getItem(playModeKey(session.memory.story_id)));
        if (saved && (saved.mode === 'world' || saved.mode === 'roleplay') &&
            typeof saved.character === 'string' && validRoleplayName(saved.character.trim())) {
          this.value.playMode = { mode: saved.mode, character: saved.character };
        }
      } catch { /* Use the default for this story. */ }
    }
    this.value.session = session; this.value.connected = true;
    const wasRecoveryRequired=this.value.recoveryRequired;
    this.value.recoveryRequired=session.memory.recovery_required===true || this.value.pending?.recovery_required===true;
    const pending = this.value.pending;
    if (pending) {
      const done = (session.history || []).find(turn => turn.request_id === pending.request_id &&
        turn.player_input === pending.action && (turn.roleplay_as || '') === (pending.roleplay_as || '') &&
        (turn.target_chars || 0) === (pending.target_chars || 0));
      if (session.memory.story_id === pending.story_id && done) {
        this.clearPending(); this.value.draft = ''; this.value.error = ''; this.value.status = '回复已确认，故事已保存。';
      } else if (session.memory.story_id !== pending.story_id || session.memory.turn_id !== pending.expected_turn_id) {
        this.clearPending(); this.value.draft = pending.action;
        this.value.error = '故事已发生变化。请查看最新内容，再决定是否重新发送这段行动。';
        this.value.status = '已读取最新故事。';
      } else { this.value.status = session.memory.busy ? '故事仍在生成，稍后检查回复。' : '上次行动尚待确认，可检查回复或重试原行动。'; }
    } else {
      this.value.status = session.has_card ? '故事存档已加载，可以继续。' : '选择一张角色卡，开始你的故事。';
      if(this.value.recoveryRequired){this.value.error='存档需要恢复。请重启故事服务，然后检查存档。';this.value.status='存档待恢复，已暂停新的故事操作。';}
      else if(wasRecoveryRequired){this.value.error='';}
    }
    return true;
  }

  async refresh() {
    if (this.disposed || this.value.working) return false;
    this.value.working = true; this.emit();
    try { await this.observe(); }
    catch (error) { this.value.connected = false; this.value.error = '无法读取故事存档。检查服务连接后重试。'; }
    finally { this.value.working = false; this.emit(); }
    return this.value.connected;
  }

  async send(action, targetChars) {
    if (this.disposed || this.value.working || this.value.pending) return false;
    action = action.trim(); const session = this.value.session;
    if(this.value.recoveryRequired){this.value.error='请重启故事服务并检查存档后再发送。';this.emit();return false;}
    if (!this.value.connected || !session?.has_card) { this.value.error = '请先读取存档并选择角色卡。'; this.emit(); return false; }
    if (!session.is_configured) { this.value.error = '请先在模型设置中配置模型。'; this.emit(); return false; }
    if (!action || Array.from(action).length > 2000) { this.value.error = '行动需为 1–2000 个字符。'; this.emit(); return false; }
    if (targetChars !== undefined && !validTargetChars(targetChars)) { this.value.error = '生成字数需为 1–8000 的整数。'; this.emit(); return false; }
    const pending = { action, request_id: this.uuid(), story_id: session.memory.story_id, expected_turn_id: session.memory.turn_id };
    if (targetChars !== undefined) pending.target_chars = targetChars;
    if (this.value.playMode.mode === 'roleplay') {
      const role = this.value.playMode.character.trim();
      if (!role || !validRoleplayName(role)) {
        this.value.error = '请输入 1–512 个字符的角色名。'; this.emit(); return false;
      }
      pending.roleplay_as = role;
    }
    try { this.persist(pending); } catch (error) { this.value.error = error.message; this.emit(); return false; }
    this.value.pending = pending; this.value.draft = action;
    return this.performAction();
  }

  async retry() {
    if (this.disposed || this.value.working || !this.value.pending || !this.value.connected) return false;
    return this.performAction();
  }

  async performAction() {
    const pending = this.value.pending;
    this.value.live = newLiveAction();
    this.value.working = true; this.value.error = ''; this.value.status = '故事正在生成…'; this.emit();
    const body = { action: pending.action, request_id: pending.request_id, story_id: pending.story_id, expected_turn_id: pending.expected_turn_id };
    if (pending.roleplay_as) body.roleplay_as = pending.roleplay_as;
    if (pending.target_chars !== undefined) body.target_chars = pending.target_chars;
    try {
      await this.streamAction(body);
      if (!this.disposed) await this.observe();
    } catch (error) {
      if (!this.disposed) {
        if (this.value.live && !this.value.live.terminal) { this.value.live.terminal = 'unknown'; this.value.live.message = '连接中断，保存结果待确认'; }
        this.value.error = error.name === 'AbortError' ? '等待回复超时。先检查存档，或重试原行动。' : error.message;
        const definitelyNotSaved = !error.commitUnknown && (error.confirmedFailure || error.status === 422);
        if (error.commitUnknown) {
          this.value.recoveryRequired = true;
          this.value.pending = { ...pending, recovery_required: true };
          try { this.persist(this.value.pending); } catch { /* Original pending request was already saved. */ }
          this.value.error = '存档写入结果待确认。请重启故事服务，再检查回复；不要另发一遍行动。';
        }
        let observed = false;
        try { observed = await this.observe(); } catch { this.value.connected = false; }
        const recoveryRequired = observed ? this.value.session.memory.recovery_required === true : this.value.recoveryRequired;
        if (definitelyNotSaved && this.value.pending === pending && !recoveryRequired) {
          this.clearPending(this.value.live?.terminal === 'failed');
          this.value.status = '本轮未保存，可以修改行动后重发。';
          return false;
        }
      }
    } finally { this.value.working = false; this.emit(); }
    return !this.value.pending;
  }

  async streamAction(body) {
    const controller = new AbortController(); this.controllers.add(controller);
    const timer = setTimeout(() => controller.abort(), this.timeout ?? 370000);
    let failure;
    try {
      const response = await this.fetch('/api/action', { method: 'POST', headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' }, body: JSON.stringify(body), signal: controller.signal });
      if (!response.ok || !response.headers?.get('content-type')?.startsWith('text/event-stream')) {
        let data; try { data = await response.json(); } catch { throw Error('服务返回无法读取的内容，请检查存档。'); }
        if (!response.ok) {
          const error = Error(data.error || `请求失败（${response.status}）`);
          error.status = response.status;
          error.commitUnknown = data.commit_unknown === true;
          // A pre-admission conflict can be another tab executing this same action.
          error.confirmedFailure = response.status !== 409 && data.commit_unknown === false && data.recovery_required === false;
          throw error;
        }
        // Older same-origin servers may still return JSON. observe() is mandatory.
        this.value.live.message = '已收到响应，正在读取存档'; return;
      }
      await readActionStream(response, body, event => {
        if (this.disposed || this.value.pending?.request_id !== body.request_id) return;
        accumulateAction(this.value.live, event);
        this.value.status = this.value.live.message;
        if (event.type === 'failed') {
          failure = Error(event.data.error || '本轮未确认');
          failure.commitUnknown = event.data.commit_unknown === true;
          failure.confirmedFailure = event.data.commit_unknown === false && event.data.recovery_required === false;
          failure.status = event.data.status;
        }
        this.emit();
      });
      if (failure) throw failure;
    } catch (error) {
      // A received storage-unknown flag must survive a later broken socket.
      throw failure || error;
    } finally { clearTimeout(timer); this.controllers.delete(controller); }
  }

  async mutate(path, options) {
    if (this.disposed || this.value.working) return false;
    if ((path === '/api/restart' || path === '/api/card/upload') &&
        (this.value.pending || this.value.recoveryRequired || !this.value.connected)) return false;
    this.value.working = true; this.value.error = ''; this.emit();
    try {
      await this.json(path, options);
      await this.observe();
      this.value.draft = (path === '/api/config' || path === '/api/branches') ? this.value.draft : '';
      return true;
    } catch (error) {
      if (!this.disposed) {
        this.value.error = error.commitUnknown ? '存档写入结果待确认。请重启故事服务后检查当前故事。' : error.message;
        // A failed mutation response may follow a successful server commit.
        // Read once, then require a fresh snapshot before any further writes.
        try { await this.observe(); } catch { this.value.connected = false; }
      }
      return false;
    } finally { this.value.working = false; this.emit(); }
  }

  upload(file) { const body = new FormData(); body.append('card', file); if(this.value.session?.project){body.append('project_id',this.value.session.project.id);body.append('story_id',this.value.session.memory.story_id);body.append('expected_turn_id',String(this.value.session.memory.turn_id));} return this.mutate('/api/card/upload', { method: 'POST', body }); }
  branch({ op, id, name, turn }) {
    const session = this.value.session;
    if (!canEditStory(this.value) || !session?.project || !session.has_card || !session.branch_revision) return Promise.resolve(false);
    const body = { project_id: session.project.id, story_id: session.memory.story_id,
      revision: session.branch_revision, op, id, name, turn };
    return this.mutate('/api/branches', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  }

  restart(openingId) {
    const project=this.value.session?.project;
    const body={...(project?{project_id:project.id}:{}),story_id:this.value.session?.memory?.story_id};
    if(openingId!==undefined)body.opening_id=openingId;
    return this.mutate('/api/restart', project||openingId!==undefined?{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(body)}:{method:'POST'});
  }
  configure(config) {
    const body = { api_base: config.api_base.trim(), model: config.model.trim() };
    if (config.api_key?.trim()) body.api_key = config.api_key.trim();
    if (config.clear_api_key) body.clear_api_key = true;
    if (config.planning_enabled !== undefined) body.planning_enabled = config.planning_enabled;
    if (config.max_turn_calls !== undefined) body.max_turn_calls = config.max_turn_calls;
    return this.mutate('/api/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  }
  dispose() { this.disposed = true; for (const controller of this.controllers) controller.abort(); this.listeners.clear(); }
}

// BFCache preserves this document and its subscriptions. Observe fresh server
// state on return; only a real document teardown permanently disposes it.
export function bindPageLifecycle(client, view) {
  const hide = event => { if (!event.persisted) client.dispose(); };
  const show = event => { if (event.persisted) void client.refresh(); };
  view.addEventListener('pagehide',hide);view.addEventListener('pageshow',show);
  return () => {view.removeEventListener('pagehide',hide);view.removeEventListener('pageshow',show);};
}
