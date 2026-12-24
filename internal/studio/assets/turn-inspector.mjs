// Bounded, committed API observations. All provider and card content stays literal text.
export function renderTurnInspector(turn, doc = globalThis.document) {
  const node = (tag, value = '', className = '') => {
    const element = doc.createElement(tag); element.textContent = value; element.className = className; return element;
  };
  const disclosure = (title, open = false) => {
    const detail = node('details', '', 'inspector-section'); detail.open = open; detail.append(node('summary', title)); return detail;
  };
  const note = value => node('p', value, 'inspector-note');
  const preview = (title, value, truncated = false, request = false) => {
    const detail = disclosure(title);
    if (truncated) detail.append(note(request ? '预览达到保存上限，以下内容已截断；实际请求未被截断。' : '预览达到保存上限，以下内容已截断。'));
    let content = value || '无内容。';
    if (!truncated) { try { content = JSON.stringify(JSON.parse(content), null, 2); } catch { /* Plain provider text. */ } }
    detail.append(node('pre', content, 'inspector-pre')); return detail;
  };
  const inspector = node('details', '', 'turn-inspector'); inspector.dataset.turnId = String(turn.id);
  const summary = node('summary', '', 'inspector-heading');
  summary.append(node('span', '本轮详情'), node('span', '模型思考 · 世界书 · 请求', 'inspector-heading-hint'));
  inspector.append(summary);
  const body = node('div', '', 'inspector-body'), trace = turn.trace;
  body.append(note(`第 ${turn.id} 回合${trace?.model ? ` · ${trace.model}` : ''} · 回合模型调用 ${turn.execution?.model_calls ?? '未记录'} 次`));

  const responses = disclosure('模型响应与公开思考', true);
  if (!trace?.calls?.length) responses.append(note('此旧回合未保存思考和逐次请求过程；从新生成的回合开始记录。'));
  for (const call of trace?.calls || []) {
    const label = call.kind === 'summary' ? '历史摘要请求' : `第 ${call.index} 次响应`;
    const detail = disclosure(`${label} · ${call.outcome || '已记录'}`);
    detail.append(node('h4', '接口返回的公开思考'));
    if (call.thinking) {
      if (call.thinking_truncated) detail.append(note('公开思考达到保存上限，以下内容已截断。'));
      detail.append(node('pre', call.thinking, 'inspector-pre inspector-thinking'));
    } else detail.append(note(call.thinking_truncated ? '公开思考预览已达到保存上限。' : '接口未返回公开思考。'));
    detail.append(preview('本次响应正文', call.response, call.response_truncated));
    for (const tool of call.tools || []) {
      const toolDetail = disclosure(tool.name);
      const isLore = tool.name === 'list_lore_items' || tool.name === 'read_lore_items';
      toolDetail.append(preview('工具提交参数', tool.arguments, tool.arguments_truncated), preview(isLore ? '工具返回结果' : '程序校验结果', tool.result, tool.result_truncated));
      detail.append(toolDetail);
    }
    detail.append(preview('实际请求正文（不含鉴权信息）', call.request, call.request_truncated, true));
    responses.append(detail);
  }
  body.append(responses);

  const lore = disclosure('世界书检索与使用情况', true), budget = turn.budget || {};
  const count = value => Number.isInteger(value) && value >= 0 ? String(value) : '未记录';
  lore.append(note(`${trace ? `扫描 ${count(trace.entries_scanned)} 条 · ` : ''}命中 ${count(budget.lore_entries_matched)} 条 · 使用 ${count(budget.lore_entries_used)} 条 · 因预算省略 ${count(budget.lore_omitted_count)} 条`));
  if (budget.lore_catalog_runes != null || budget.agent_lore_entries != null) lore.append(note(`自动召回统计见上；Agent 主动读取 ${budget.agent_lore_entries || 0} 条 · 正文 ${budget.agent_lore_runes || 0} 字符。目录仅供选择，读取正文也不表示叙事引用了每一项。`));
  if (!turn.matched_lore?.length) lore.append(note('本轮没有使用世界书条目。'));
  for (const item of turn.matched_lore || []) {
    const entry = disclosure(item.name || '未命名设定');
    if (item.source === 'agent_read') {
      entry.append(note(`来源：Agent 主动查阅 · ${item.entry_id}`));
      const start = item.offset || 0, size = item.rune_length || 0, total = item.total_runes || 0;
      entry.append(note(size ? `正文范围：第 ${start + 1}–${start + size} 字符 / 共 ${total} 字符${start > 0 || start + size < total ? '（片段）' : '（完整）'}` : '该条目正文为空。'));
      if (item.matched_keys?.length) entry.append(note(`查询词：${item.matched_keys.join('、')}`));
    } else if (item.source === 'always_on') entry.append(note('常驻 · 本轮已注入'));
    else entry.append(note(`触发词：${item.matched_keys?.join('、') || '未记录'}`));
    entry.append(node('pre', item.content, 'inspector-pre'));
    lore.append(entry);
  }
  if (trace) lore.append(preview('召回查询', trace.lore_query, trace.lore_query_truncated));
  else lore.append(note('此旧回合未记录召回查询；上方显示当时保存的使用条目。'));
  lore.append(note('常驻条目在每轮生成时注入。关键词召回按行动、当前状态、摘要和近期行动匹配。新回合的 Agent 还可在正文前主动搜索和读取当前世界书；查阅共用本轮调用预算，长正文会分段并标明范围。旧回合没有主动读取记录时仅展示当时的自动召回。'));
  body.append(lore);

  const usage = disclosure('上下文用量（字符）');
  const rows = node('dl', '', 'turn-change-list');
  for (const [key, label] of [['character_runes','角色设定'],['first_message_runes','故事开场'],['lore_runes','世界书自动召回'],['lore_catalog_runes','世界书目录'],['agent_lore_runes','Agent 主动读取正文'],['history_runes','近期回合正文'],['pending_history_runes','待摘要的完整历史原文'],['state_runes','当前状态'],['summary_runes','历史摘要'],['action_runes','本次行动'],['total_runes','最后一次回合上下文（含工具协议）']]) {
    const row = node('div', '', 'turn-change-row'); row.append(node('dt', label), node('dd', count(budget[key]))); rows.append(row);
  }
  usage.append(rows, note(`角色设定${budget.character_truncated ? '已按预算截断' : '未标记截断'}；开场${budget.first_message_truncated ? '已按预算截断' : '未标记截断'}。以上为字符统计，不是 token；最后一次请求包含续接内容，不能将各项简单相加。`));
  if (trace) usage.append(note(`故事计划${trace.planning_enabled ? '开启' : '关闭'}；${turn.plan != null ? '本回合更新了后续计划。' : '本回合未更新后续计划。'}`));
  body.append(usage); inspector.append(body); return inspector;
}
