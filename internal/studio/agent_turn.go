package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"strings"
	"unicode/utf8"
)

const maxTurnContextRunes = 100000

var errTurnContextBudget = errors.New("回合上下文超过容量，本轮未保存")

// agentTurn adapts Denova's submit/ready stop boundary without importing its
// runtime. Lore tools only read the snapshot; submission mutates a local draft.
func (s *Service) agentTurn(ctx context.Context, cfg LLMConfig, messages []ChatMessage, budget ContextBudget, snap storymemory.Snapshot, lore *agentLore) (string, []storymemory.Change, *string, int, ContextBudget, error) {
	observer := observerFrom(ctx)
	messages = append([]ChatMessage(nil), messages...)
	messages[0].Content += agentPlanContext(snap.Plan, cfg.planningEnabled())
	draft := agentDraft{state: snap.State, plan: snap.Plan, planning: cfg.planningEnabled()}
	toolIDs := map[string]bool{}
	submitted := false
	rateRetried := false
	for calls := 1; calls <= cfg.maxTurnCalls(); calls++ {
		if err := ctx.Err(); err != nil {
			return "", nil, nil, calls - 1, budget, err
		}
		tools := turnTools(draft.narrative == "" && !submitted)
		schema, _ := json.Marshal(tools)
		wire, _ := json.Marshal(messages)
		count := utf8.RuneCount(wire) + utf8.RuneCount(schema)
		if count > maxTurnContextRunes {
			return "", nil, nil, calls - 1, budget, errTurnContextBudget
		}
		budget.TotalRunes = count
		var response ChatMessage
		var err error
		requestCtx := traceCallContext(ctx, "turn", calls)
		if observer != nil {
			observer.call = calls
			if err = observer.phase("generating", "等待模型 / 生成正文"); err != nil {
				return "", nil, nil, calls - 1, budget, err
			}
			response, err = s.llmClient.callToolStream(requestCtx, cfg, messages, observer.delta, tools...)
		} else {
			response, err = s.llmClient.callToolCompletion(requestCtx, cfg, messages, tools...)
		}
		if err != nil {
			var limited *modelRateLimit
			if errors.As(err, &limited) && !rateRetried && calls < cfg.maxTurnCalls() {
				recordTraceOutcome(ctx, "接口限流，随后重试")
				rateRetried = true
				if err = waitModelRateLimit(ctx, limited.delay); err == nil {
					continue
				}
			}
			return "", nil, nil, calls, budget, err
		}
		recordTraceResponse(ctx, response)
		body := strings.TrimSpace(response.Content)
		if body != "" {
			if submitted {
				return "", nil, nil, calls, budget, fmt.Errorf("提交后模型重写正文，本轮未保存")
			}
			if draft.narrative != "" {
				draft.narrative += "\n\n"
			}
			draft.narrative += body
			if !validGeneratedNarrative(draft.narrative) {
				return "", nil, nil, calls, budget, fmt.Errorf("叙事超过容量，本轮未保存")
			}
		}
		if len(response.ToolCalls) > 1 {
			return "", nil, nil, calls, budget, fmt.Errorf("每次响应只能调用一个工具")
		}
		messages = append(messages, response)
		if len(response.ToolCalls) == 0 {
			recordTraceOutcome(ctx, "等待提交工具")
			prompt := "Finish the turn with submit_interactive_turn. Prose is already retained; do not repeat it. Submit missing modules only."
			if draft.narrative == "" {
				prompt = "Write the player-visible story first as assistant prose. Then call submit_interactive_turn."
			}
			messages = append(messages, ChatMessage{Role: "user", Content: prompt})
			continue
		}
		tool := response.ToolCalls[0]
		isLore := tool.Function.Name == "list_lore_items" || tool.Function.Name == "read_lore_items"
		if tool.Type != "function" || (!isLore && tool.Function.Name != "submit_interactive_turn") || strings.TrimSpace(tool.ID) == "" || len(tool.ID) > 128 || toolIDs[tool.ID] {
			return "", nil, nil, calls, budget, fmt.Errorf("模型工具或调用标识无效，本轮未保存")
		}
		toolIDs[tool.ID] = true
		if isLore {
			if submitted || draft.narrative != "" {
				return "", nil, nil, calls, budget, fmt.Errorf("世界书查阅必须在正文前完成，本轮未保存")
			}
			if err := observer.phase("retrieving", "Agent 正在查阅世界书"); err != nil {
				return "", nil, nil, calls, budget, err
			}
			result := lore.execute(ctx, tool.Function.Name, tool.Function.Arguments)
			lore.updateBudget(&budget)
			recordTraceLoreResult(ctx, tool.ID, result)
			if err := observer.loreResult(tool.ID, result); err != nil {
				return "", nil, nil, calls, budget, err
			}
			data, _ := json.Marshal(result)
			messages = append(messages, ChatMessage{Role: "tool", ToolCallID: tool.ID, Content: string(data)})
			continue
		}
		if err := observer.phase("validating", "校验提交"); err != nil {
			return "", nil, nil, calls, budget, err
		}
		if !validGeneratedNarrative(draft.narrative) {
			receipt := agentReceipt{Ready: false, ModuleStatus: map[string]string{"narrative": "missing"}, RetryModules: []string{"narrative", "state_changes", "plan_update"}, Diagnostics: []string{"No narrative was provided. Write the prose before resubmitting; no modules have been accepted."}}
			recordTraceReceipt(ctx, tool.ID, receipt)
			if err := observer.receipt(tool.ID, receipt); err != nil {
				return "", nil, nil, calls, budget, err
			}
			data, _ := json.Marshal(receipt)
			messages = append(messages, ChatMessage{Role: "tool", ToolCallID: tool.ID, Content: string(data)})
			continue
		}
		submitted = true
		receipt := draft.submit(tool.Function.Arguments)
		recordTraceReceipt(ctx, tool.ID, receipt)
		if err := observer.receipt(tool.ID, receipt); err != nil {
			return "", nil, nil, calls, budget, err
		}
		if receipt.Ready {
			var plan *string
			if draft.planTouched {
				value := draft.plan
				plan = &value
			}
			return draft.narrative, draft.changes, plan, calls, budget, nil
		}
		data, _ := json.Marshal(receipt)
		messages = append(messages, ChatMessage{Role: "tool", ToolCallID: tool.ID, Content: string(data)})
	}
	return "", nil, nil, cfg.maxTurnCalls(), budget, fmt.Errorf("已达到本轮%d次模型调用上限，未保存候选回合", cfg.maxTurnCalls())
}
