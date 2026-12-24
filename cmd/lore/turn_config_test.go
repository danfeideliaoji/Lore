package main

import (
	"github.com/danfeideliaoji/Lore/internal/studio"
	"testing"
)

func TestTurnEnvironmentDefaultsAndValidation(t *testing.T) {
	for _, name := range []string{"LORE_MAX_TURN_CALLS", "LORE_PLANNING_ENABLED"} {
		t.Setenv(name, "")
	}
	var cfg studio.LLMConfig
	if err := configureTurnEnvironment(&cfg); err != nil || cfg.MaxTurnCalls != 5 || !*cfg.PlanningEnabled {
		t.Fatalf("bad defaults: %+v %v", cfg, err)
	}
	for _, sample := range [][2]string{{"LORE_MAX_TURN_CALLS", "0"}, {"LORE_MAX_TURN_CALLS", "13"}, {"LORE_MAX_TURN_CALLS", "no"}, {"LORE_PLANNING_ENABLED", "no"}} {
		t.Run(sample[0]+sample[1], func(t *testing.T) {
			t.Setenv(sample[0], sample[1])
			if err := configureTurnEnvironment(&cfg); err == nil {
				t.Fatal("accepted invalid environment")
			}
		})
	}
}

func TestSettingCompatibility(t *testing.T) {
	const key = "LORE_TEST_SETTING"
	t.Setenv("DEMO_TEST_SETTING", "old")
	if setting(key) != "old" {
		t.Fatal("legacy setting not read")
	}
	t.Setenv("STORY_STUDIO_TEST_SETTING", "previous")
	if setting(key) != "previous" {
		t.Fatal("previous setting lost precedence over legacy setting")
	}
	t.Setenv("STORY_STUDIO_TEST_SETTING", "")
	if setting(key) != "" {
		t.Fatal("previous explicit reset ignored")
	}
	t.Setenv("STORY_STUDIO_TEST_SETTING", "previous")
	t.Setenv(key, "new")
	if setting(key) != "new" {
		t.Fatal("new setting lost precedence")
	}
	t.Setenv(key, "")
	if setting(key) != "" {
		t.Fatal("explicit reset ignored")
	}
}
