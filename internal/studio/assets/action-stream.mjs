// Strict request-bound SSE reader. EOF alone is never a successful action.
const types = new Set(['accepted','phase','context_ready','thinking_delta','text_delta','tool_call','tool_args_delta','tool_result','preview_truncated','heartbeat','committed','failed']);
export async function readActionStream(response, identity, onEvent) {
  if (!response.body?.getReader) throw Error('浏览器无法读取事件流，请检查存档。');
  const reader = response.body.getReader(), decoder = new TextDecoder('utf-8', { fatal: true });
  const encoder = new TextEncoder();
  let buffer = '', eventType = '', lines = [], frameBytes = 0, total = 0, execution = '', seq = 0, terminal = false;
  function line(value) {
    frameBytes += encoder.encode(value).length + 1;
    if (frameBytes > 65536) throw Error('流事件超过容量，请检查存档。');
    if (value === '') {
      frameBytes = 0;
      if (!lines.length) { eventType = ''; return; }
      const event = JSON.parse(lines.join('\n')); lines = [];
      if (terminal || !types.has(eventType) || event.type !== eventType || event.story_id !== identity.story_id || event.request_id !== identity.request_id ||
          typeof event.execution_id !== 'string' || !event.execution_id || event.execution_id.length > 128 ||
          !Number.isSafeInteger(event.seq) || event.seq !== seq + 1 || !Number.isInteger(event.model_call) || event.model_call < 0 || event.model_call > 12 ||
          !event.data || typeof event.data !== 'object' || Array.isArray(event.data)) throw Error('流事件身份或顺序无效，请检查存档。');
      if (!execution) { if (event.type !== 'accepted') throw Error('缺少行动准入事件。'); execution = event.execution_id; }
      else if (event.execution_id !== execution || event.type === 'accepted') throw Error('收到旧执行的事件，请检查存档。');
      seq = event.seq; terminal = event.type === 'committed' || event.type === 'failed'; eventType = '';
      onEvent(event); return;
    }
    if (value.startsWith(':')) return;
    const colon = value.indexOf(':'), field = colon < 0 ? value : value.slice(0, colon);
    let data = colon < 0 ? '' : value.slice(colon + 1); if (data.startsWith(' ')) data = data.slice(1);
    if (field === 'event') eventType = data;
    if (field === 'data') lines.push(data);
  }
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (value) { total += value.byteLength; if (total > 16 * 1024 * 1024) throw Error('事件流超过容量。'); }
      buffer += done ? decoder.decode() : decoder.decode(value, { stream: true });
      let i;
      while ((i = buffer.indexOf('\n')) >= 0) { let value = buffer.slice(0, i); buffer = buffer.slice(i + 1); if (value.endsWith('\r')) value = value.slice(0, -1); line(value); }
      if (buffer.length > 65536) throw Error('流事件超过容量。');
      if (done) break;
    }
    if (buffer || lines.length || !terminal) throw Error('连接结束但保存结果未确认，请检查存档。');
  } finally { await reader.cancel().catch(() => {}); reader.releaseLock(); }
}

export function newLiveAction() { return { executionId: '', phase: 'preparing', message: '准备上下文', context: null, text: '', textParts: {}, thinking: {}, tools: {}, previewTruncated: [], terminal: '', bytes: { text: 0, thinking: 0, tool_args: 0 } }; }
export function accumulateAction(live, event) {
  const d = event.data, call = event.model_call;
  live.executionId = event.execution_id;
  const append = (channel, value, apply) => {
    if (typeof value !== 'string') throw Error('流增量格式无效。');
    live.bytes[channel] += new TextEncoder().encode(value).length;
    if (live.bytes[channel] > (channel === 'text' ? 32000 : 65536)) throw Error('预览超过容量。');
    apply(value);
  };
  const tool = () => {
    if (!Number.isInteger(d.tool_index) || d.tool_index !== 0 || call < 1) throw Error('工具片段标识无效。');
    return live.tools[`${call}:${d.tool_index}`] ||= { call, id: '', name: '', args: '', result: null };
  };
  switch (event.type) {
    case 'phase': live.phase = d.name; live.message = d.message; break;
    case 'context_ready': {
      if (!['entries_scanned','matched','used','omitted'].every(key => Number.isInteger(d[key]) && d[key] >= 0) || !Array.isArray(d.names) || d.names.length > 5 || d.names.some(name => typeof name !== 'string' || Array.from(name).length > 120)) throw Error('世界书检索信息无效。');
      live.context = d; break;
    }
    case 'thinking_delta': append('thinking', d.delta, v => { live.thinking[call] = (live.thinking[call] || '') + v; }); break;
    case 'text_delta': append('text', d.delta, v => { live.textParts[call] = (live.textParts[call] || '') + v; live.text = Object.values(live.textParts).map(part => part.trim()).filter(Boolean).join('\n\n'); }); break;
    case 'tool_call': { const t = tool(); t.id = d.call_id || t.id; t.name = d.name || t.name; break; }
    case 'tool_args_delta': { const t = tool(); t.id = d.call_id || t.id; append('tool_args', d.delta, v => { t.args += v; }); break; }
    case 'tool_result': { const t = tool(); t.id = d.call_id || t.id; t.result = d; break; }
    case 'preview_truncated': live.previewTruncated.push(d.message); break;
    case 'committed': live.terminal = 'committed'; live.message = '已收到保存确认，读取中'; break;
    case 'failed': live.terminal = d.commit_unknown ? 'unknown' : 'failed'; live.message = d.commit_unknown ? '保存结果待确认' : '本次未保存'; break;
  }
}
