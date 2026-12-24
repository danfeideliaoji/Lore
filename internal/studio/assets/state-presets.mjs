// Genre-specific field suggestions informed by Denova. They are copied into
// a local draft, so subsequent edits do not change existing stories.
export const statePresets = {
  cultivation: [
    {scope:'actor',name:'当前境界',type:'string',description:'当前境界或小境界称谓。',update_instruction:'正式突破、跌境或境界设定明确变化时更新。'},
    {scope:'actor',name:'境界进度',type:'number',min:0,max:100,description:'当前境界的相对修行进度。',update_instruction:'只在修炼、机缘、损伤或突破明确影响进度时更新。'},
    {scope:'actor',name:'持续状态',type:'list',description:'仍在生效的伤势、封印和增益。',update_instruction:'记录影响与解除条件；结束后移除。'},
    {scope:'world',name:'修行世界状态',type:'string',description:'影响多地的修行秩序与天地异变。',update_instruction:'仅记录剧情中明确建立或发生变化的局势。'},
  ],
  fantasy: [
    {scope:'actor',name:'职业',type:'string',description:'当前职业或成长道路。',update_instruction:'职业正式变化时更新。'},
    {scope:'actor',name:'等级',type:'number',min:1,max:20,description:'作品规则下的有效等级。',update_instruction:'正式升级或降级时更新，不自行推算。'},
    {scope:'actor',name:'生命',type:'string',description:'当前生命及上限。',update_instruction:'受伤、治疗或上限变化时更新。'},
    {scope:'actor',name:'持续效果',type:'list',description:'仍在生效的伤势、祝福和异常。',update_instruction:'效果解除后移除。'},
    {scope:'world',name:'世界秩序',type:'string',description:'当前魔法、信仰和政治局势。',update_instruction:'只记录已确定且持续影响世界的变化。'},
  ],
  apocalypse: [
    {scope:'actor',name:'生存状态',type:'string',description:'影响行动的伤势、疲劳、饥渴和感染。',update_instruction:'压力或伤势实际影响行动时更新。'},
    {scope:'actor',name:'持续效果',type:'list',description:'正在作用的异常、药物或变异。',update_instruction:'记录影响及解除条件，结束后移除。'},
    {scope:'world',name:'灾变局势',type:'string',description:'灾变扩散、污染和区域资源压力。',update_instruction:'按已确认变化更新，不推测未知区域。'},
    {scope:'world',name:'基地状态',type:'object',description:'已建立基地的位置、资源与威胁。',update_instruction:'没有基地时保持未设置；只记录已知信息。'},
  ],
};

export function addStatePreset(fields, preset) {
  const existing = new Set(fields.map(f => `${f.scope}\u0000${f.name}`));
  const additions = (statePresets[preset] || []).filter(f => !existing.has(`${f.scope}\u0000${f.name}`));
  if (fields.length + additions.length > 128) throw Error('字段总数不能超过 128 项。');
  return [...fields, ...structuredClone(additions)];
}
