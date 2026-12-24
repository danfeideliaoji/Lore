package main

import (
	"fmt"
	"github.com/danfeideliaoji/Lore/internal/studio"
	"strconv"
)

func configureTurnEnvironment(cfg *studio.LLMConfig) error {
	cfg.MaxTurnCalls = studio.DefaultMaxTurnCalls
	if value := setting("LORE_MAX_TURN_CALLS"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 || limit > studio.MaxTurnCallsLimit {
			return fmt.Errorf("LORE_MAX_TURN_CALLS must be between 1 and %d", studio.MaxTurnCallsLimit)
		}
		cfg.MaxTurnCalls = limit
	}
	enabled := true
	if value := setting("LORE_PLANNING_ENABLED"); value != "" {
		var err error
		enabled, err = strconv.ParseBool(value)
		if err != nil {
			return fmt.Errorf("LORE_PLANNING_ENABLED must be true or false")
		}
	}
	cfg.PlanningEnabled = &enabled
	return nil
}
