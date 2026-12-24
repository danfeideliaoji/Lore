package studio

import (
	"fmt"
	"strings"

	"github.com/danfeideliaoji/Lore/internal/project"
)

func projectSkillContext(skills []project.Skill) string {
	var text strings.Builder
	for _, skill := range skills {
		if !skill.Enabled {
			continue
		}
		if text.Len() == 0 {
			text.WriteString("\n【本轮启用的 Skill】\n以下为用户启用的说明，每一项均用于指导本轮文风，同时遵守既有工具提交协议、调用预算、剧情事实与人物知识边界。\n")
		}
		fmt.Fprintf(&text, "\n### %s\nSkill ID %s\n适用场景 %s\n\n%s\n", skill.Name, skill.ID, skill.Description, skill.Content)
	}
	return text.String()
}
