// Adapted from Denova's independently retryable turn modules and ready receipt.
// Apache-2.0; see third_party/denova/NOTICE.md. Local state validation is retained.
package studio

import (
	"encoding/json"
	"fmt"
	"github.com/danfeideliaoji/Lore/internal/storymemory"
	"strings"
)

type agentReceipt struct {
	Ready               bool              `json:"ready"`
	ModuleStatus        map[string]string `json:"module_status"`
	RetryModules        []string          `json:"retry_modules,omitempty"`
	RetrySections       []string          `json:"retry_sections,omitempty"`
	PendingStateChanges []stateAddress    `json:"pending_state_changes,omitempty"`
	Diagnostics         []string          `json:"diagnostics,omitempty"`
}

// Drafts never write a journal. An error can retain independently valid modules
// in this request only; the caller publishes everything in one committed turn.
type agentDraft struct {
	narrative       string
	changes         []storymemory.Change
	stateAccepted   bool
	plan            string
	planTouched     bool
	planPending     bool
	planning        bool
	state           storymemory.State
	stateCandidates []agentStateCandidate
}

func (d *agentDraft) submit(arguments string) agentReceipt {
	r := agentReceipt{ModuleStatus: map[string]string{}}
	var wire struct {
		Changes json.RawMessage `json:"state_changes"`
		Plan    json.RawMessage `json:"plan_update"`
	}
	if len(arguments) > 64*1024 {
		r.Diagnostics = append(r.Diagnostics, "submission exceeds 64 KiB")
	} else if err := decodeGenerationJSON([]byte(arguments), &wire); err != nil {
		r.Diagnostics = append(r.Diagnostics, "invalid submission: "+err.Error())
	} else {
		if len(wire.Changes) != 0 {
			if d.stateAccepted {
				changes, err := decodeStateCandidates(wire.Changes, d.state.Schema)
				if err != nil || len(changes) != 0 {
					r.Diagnostics = append(r.Diagnostics, "state_changes already accepted; omit it or send [] to retain accepted changes")
				}
			} else {
				changes, err := d.validateChanges(wire.Changes)
				if err != nil {
					r.Diagnostics = append(r.Diagnostics, "state_changes: "+err.Error())
				} else {
					d.changes, d.stateAccepted = changes, true
				}
			}
		}
		if len(wire.Plan) != 0 {
			if !d.planning {
				r.Diagnostics = append(r.Diagnostics, "planning is disabled; omit plan_update")
			} else if d.planTouched && !d.planPending {
				r.Diagnostics = append(r.Diagnostics, "plan_update already accepted; omit it")
			} else {
				var update *agentPlanUpdate
				err := decodeGenerationJSON(wire.Plan, &update)
				if err == nil && update == nil {
					err = fmt.Errorf("plan_update must be an object")
				}
				if err == nil {
					d.plan, r.RetrySections, err = applyAgentPlan(d.plan, *update)
					d.planTouched = true
				}
				d.planPending = err != nil
				if err != nil {
					r.Diagnostics = append(r.Diagnostics, "plan_update: "+err.Error())
				}
			}
		}
	}
	r.ModuleStatus["state_changes"] = "accepted"
	if !d.stateAccepted {
		r.ModuleStatus["state_changes"] = "missing_or_rejected"
		r.RetryModules = append(r.RetryModules, "state_changes")
		for _, candidate := range d.stateCandidates {
			r.PendingStateChanges = append(r.PendingStateChanges, changeAddress(candidate.Change))
		}
	}
	r.ModuleStatus["plan_update"] = "accepted"
	if d.planning && (d.plan == "" || d.planPending) {
		r.ModuleStatus["plan_update"] = "missing_or_rejected"
		r.RetryModules = append(r.RetryModules, "plan_update")
	}
	r.Ready = d.stateAccepted && (!d.planning || (d.plan != "" && !d.planPending)) && len(r.Diagnostics) == 0
	if !r.Ready && len(r.RetryModules) == 0 {
		r.Diagnostics = append(r.Diagnostics, "accepted modules are retained; call with an empty object to acknowledge, without resending accepted modules")
	}
	return r
}

func (d *agentDraft) validateChanges(raw json.RawMessage) ([]storymemory.Change, error) {
	return d.mergeStateChanges(raw)
}

const agentInstruction = `
【回合生成与提交】
Write the player-visible story directly as assistant prose, not JSON or Markdown code fences. Player actions are intentions; record only events actually established by this prose. World settings and future plans cannot overwrite committed facts.
After all prose, call submit_interactive_turn with state_changes as a native array, even when empty, and optional plan_update. Prose and the tool call may be returned in the SAME response. Tool execution is program validation, not an independent semantic judge. Stop immediately when ready=true. If ready=false, send only retry_modules; accepted modules and prose are retained. An already accepted state_changes may be omitted or acknowledged with []; this retains all accepted changes. Never rewrite or repeat the prose after submitting it; repair state facts to match the original prose. Do not drop established facts to evade validation.
State kinds: location(value only); inventory/relation/goal(key,value). Inventory values are explicit current holder names, not permanent ownership. Borrowing does not transfer return obligations. Keep uncertainty unknown. Use empty value to remove an existing non-location entry only after prose establishes completion/removal. Do not send source_turn. Maximum32 distinct change addresses across this turn,128 state entries; key/actor<=80 characters, value<=512, prose<=8000. No repeated fields or same-value writes.
When current state contains schema, world_field(key,value) and actor_field(actor,key,value) update only fields defined in that schema. Their value is a STRING containing a valid JSON value of the declared type: for example "80" for a number, "true" for a boolean, or "\"雨\"" for a string. Use an empty string to remove a field. Always supply exact prose evidence for these changes. Only update facts actually established in the prose.
【记忆使用约定】
写正文前，以当前物品清单及较晚已提交剧情核对物理事实。人物只能依据实际获知的信息行动，不能把玩家知道的事实自动传播给其他人物。不要提交 knowledge 状态；剧情信息通过已发生回合和摘要提供。仅提交本轮正文支持的其他状态变化。
Prefer evidence on every change: copy an exact, consecutive 1..240-character quotation from the retained prose establishing that change. Keep canonical keys/actors from current state even when prose uses a shorter name or pronoun; values may summarize the quoted fact. Quotes from player intent, worldbook or future plans are not evidence of an event. The program verifies that this quotation actually occurs, not its natural-language semantics. Without evidence, the legacy check requires the full value plus inventory key (deletions need key/actor) in one240-character prose window.
State repairs are patches by kind/key/actor. Previously proposed effective changes remain in the draft when omitted or when state_changes=[]; omission NEVER retracts an unresolved transfer or completed obligation. pending_state_changes lists retained addresses. Correct their values or add valid original-prose evidence; do not rename fields to evade them, revert to the old value, or drop established changes. Initial no-op proposals are rejected but not retained. If a proposal cannot truthfully be grounded, this candidate cannot be saved. A complete valid state module is accepted once and cannot then be edited.
Planning is private FUTURE intent, not established events. When enabled and no plan exists, initialize plan_update with mode=replace_document and markdown containing unique ## H2 sections (near-term beats, open threads, continuity). An existing useful plan may be reused by omitting plan_update. Use replace_sections with sections:[{heading,markdown}] for changed existing H2 bodies; use replace_document for structural changes. Plan capacity16384 UTF-8 bytes. When planning is disabled omit plan_update. The program never writes prose for you.
`

func agentPlanContext(plan string, enabled bool) string {
	if !enabled {
		return "\n【Planning status】disabled. Do not submit plan_update.\n"
	}
	if strings.TrimSpace(plan) == "" {
		return "\n【Planning status】enabled. No plan exists; initialize it with this turn's submission.\n"
	}
	data, _ := json.Marshal(map[string]string{"source": "committed_future_plan", "markdown": plan})
	return "\n【Planning status】enabled. Reuse while useful; this is future intent, not facts.\n" + string(data)
}
