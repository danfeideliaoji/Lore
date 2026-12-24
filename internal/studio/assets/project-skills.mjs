export const skillLimits = Object.freeze({count: 16});

const bounded = (value, max) => typeof value === 'string' && Array.from(value).length <= max;

export function validSkillDrafts(skills) {
  return Array.isArray(skills) && skills.length <= skillLimits.count && skills.every(skill =>
    skill && bounded(skill.id, 80) && skill.id.trim() &&
    typeof skill.name === 'string' && typeof skill.description === 'string' &&
    typeof skill.content === 'string' && typeof skill.enabled === 'boolean');
}

export function enabledSkillRunes(skills) {
  return skills.reduce((total, skill) => total + (skill.enabled ?
    Array.from(skill.name + skill.description + skill.content).length : 0), 0);
}

export function skillSaveError(skills) {
  if (!validSkillDrafts(skills)) return 'Skill 字段无效，每部作品最多 16 个。';
  const ids = new Set();
  for (const [index, skill] of skills.entries()) {
    if (ids.has(skill.id)) return 'Skill 标识重复，请为不同 Skill 使用独立标识。';
    ids.add(skill.id);
    if (!skill.name.trim()) return `Skill ${index + 1} 的名称不能为空。`;
    if (!skill.content.trim()) return `Skill ${index + 1} 的文风说明不能为空。`;
  }
  return '';
}

