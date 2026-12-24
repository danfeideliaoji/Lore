package studio

import "fmt"

const (
	DefaultMaxTurnCalls = 5
	MaxTurnCallsLimit   = 12
)

func copyLLMConfig(cfg LLMConfig) LLMConfig {
	if cfg.PlanningEnabled != nil {
		enabled := *cfg.PlanningEnabled
		cfg.PlanningEnabled = &enabled
	}
	return cfg
}

func (c LLMConfig) planningEnabled() bool { return c.PlanningEnabled == nil || *c.PlanningEnabled }

func (c LLMConfig) maxTurnCalls() int {
	if c.MaxTurnCalls == 0 {
		return DefaultMaxTurnCalls
	}
	return c.MaxTurnCalls
}

func validateTurnConfig(c LLMConfig) error {
	if c.maxTurnCalls() < 1 || c.maxTurnCalls() > MaxTurnCallsLimit {
		return fmt.Errorf("每轮模型调用上限需为1至%d", MaxTurnCallsLimit)
	}
	return nil
}
