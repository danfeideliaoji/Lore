// Independent of canonical history. Never parses model text as HTML.
export function attachLiveTurn(container, scroller, { document = globalThis.document, frame = globalThis.requestAnimationFrame, afterRender = () => {} } = {}) {
  let pending, scheduled = false, execution = '', textNode, label, thinking, tools, notices, contextNode;
  const thoughtNodes = new Map(), toolNodes = new Map();
  const node = (tag, value = '', cls = '') => { const e = document.createElement(tag); e.textContent = value; e.className = cls; return e; };
  function render() {
    scheduled = false;
    const live = pending;
    const position = scroller.scrollTop, follow = scroller.scrollHeight - position - scroller.clientHeight < 160;
    container.hidden = !live;
    scroller.classList?.toggle('has-live-preview', Boolean(live));
    if (!live) { container.replaceChildren(); execution = ''; thoughtNodes.clear(); toolNodes.clear(); return; }
    if (!label || execution !== live.executionId || !container.children.length) {
      execution = live.executionId; thoughtNodes.clear(); toolNodes.clear();
      label = node('div', '', 'turn-label live-label'); label.setAttribute('role', 'status');
      textNode = node('div', '', 'prose-section live-prose');
      thinking = node('div', '', 'live-thinking'); tools = node('div', '', 'live-tools'); notices = node('p', '', 'muted-copy');
      contextNode = node('p', '', 'inspector-note');
      container.replaceChildren(label, contextNode, textNode, thinking, tools, notices);
    }
    const suffix = live.terminal === 'failed' ? '未保存' : live.terminal === 'unknown' ? '待确认' : live.terminal === 'committed' ? '已收到保存确认，读取中' : '生成中，尚未保存';
    label.textContent = `${suffix} · ${live.message}`; container.dataset.terminal = live.terminal;
    textNode.textContent = live.text || '正在等待正文…';
    contextNode.hidden = !live.context;
    if (live.context) contextNode.textContent = `世界书：扫描 ${live.context.entries_scanned} 条 · 命中 ${live.context.matched} 条 · 使用 ${live.context.used} 条 · 省略 ${live.context.omitted} 条${live.context.names.length ? `\n本轮使用：${live.context.names.join('、')}` : ''}`;
    for (const [call, value] of Object.entries(live.thinking)) {
      let target = thoughtNodes.get(call);
      if (!target) { const detail = node('details'); detail.append(node('summary', `模型思考 · 第 ${call} 次响应`)); target = node('pre'); detail.append(target); thinking.append(detail); thoughtNodes.set(call, target); }
      target.textContent = value;
    }
    for (const [key, tool] of Object.entries(live.tools)) {
      let target = toolNodes.get(key);
      if (!target) { const detail = node('details'); const summary = node('summary'), status = node('p'), args = node('pre'); detail.append(summary, status, args); tools.append(detail); target = { summary, status, args }; toolNodes.set(key, target); }
      target.summary.textContent = `工具 · 第 ${tool.call} 次响应 · ${tool.name || '接收调用中'}`;
      target.args.textContent = tool.args;
      target.status.textContent = !tool.result ? '参数接收中，尚未执行' : tool.result.kind === 'lore'
        ? `${tool.result.ok ? '查阅完成' : '查阅未成功'} · 返回 ${tool.result.count} 条${tool.result.names?.length ? '\n' + tool.result.names.join('、') : ''}${tool.result.error ? '\n' + tool.result.error : ''}`
        : `${tool.result.ready ? '校验通过，等待保存' : '需要补交'} · ${JSON.stringify(tool.result.module_status)}${tool.result.diagnostics?.length ? '\n' + tool.result.diagnostics.join('\n') : ''}`;
    }
    notices.textContent = live.previewTruncated.join('\n'); notices.hidden = !notices.textContent;
    scroller.scrollTop = follow ? scroller.scrollHeight : position; afterRender();
  }
  return live => { pending = live; if (!scheduled) { scheduled = true; frame(render); } };
}
