import {enabledSkillRunes, skillLimits, skillSaveError} from './project-skills.mjs';

export function attachSkillEditor(model, {document: doc = globalThis.document, uuid = () => globalThis.crypto.randomUUID()} = {}) {
  const get = name => doc.getElementById(name);
  const nameField = get('projectSkillName');
  const descriptionField = get('projectSkillDescription');
  const contentField = get('projectSkillContent');
  let selectedID = '';
  let projectID = '';
  let formSignature = '';
  let listSignature = '';
  let blocked = true;

  function add() {
    if (blocked) return;
    const skills = model.snapshot().draft.skills;
    if (skills.length >= skillLimits.count) return;
    const id = 'skill-' + uuid();
    const skill = {
      id, name: `Skill ${skills.length + 1}`, description: '', content: '', enabled: false,
    };
    selectedID = id;
    model.edit({skills: [...skills, skill]});
    nameField.focus();
  }

  get('projectAddSkill').onclick = () => add();
  get('projectRemoveSkill').onclick = () => {
    if (blocked) return;
    const skills = model.snapshot().draft.skills;
    model.edit({skills: skills.filter(skill => skill.id !== selectedID)});
  };
  const editFields = () => {
    if (blocked) return;
    const skills = model.snapshot().draft.skills.map(skill => skill.id === selectedID ? {
      ...skill, name: nameField.value, description: descriptionField.value, content: contentField.value,
    } : skill);
    model.edit({skills});
  };
  nameField.oninput = descriptionField.oninput = contentField.oninput = editFields;

  function render(state, unavailable) {
    blocked = unavailable;
    const skills = state.draft?.skills || [];
    if (projectID !== state.document?.id) {
      projectID = state.document?.id;
      selectedID = '';
      formSignature = '';
    }
    if (!skills.some(skill => skill.id === selectedID)) selectedID = skills[0]?.id || '';
    const selected = skills.find(skill => skill.id === selectedID);
    const listKey = JSON.stringify([projectID, skills.map(skill => [skill.id, skill.name, skill.enabled]), selectedID, blocked]);
    if (listKey !== listSignature) {
      const list = get('projectSkills');
      list.replaceChildren();
      for (const skill of skills) {
        const row = doc.createElement('div');
        row.className = skill.id === selectedID ? 'skill-row selected' : 'skill-row';
        const enabled = doc.createElement('input');
        enabled.type = 'checkbox';
        enabled.checked = skill.enabled;
        enabled.disabled = blocked;
        enabled.setAttribute('aria-label', `启用 ${skill.name || '未命名 Skill'}`);
        enabled.onchange = () => {
          if (blocked) return;
          model.edit({skills: model.snapshot().draft.skills.map(item => item.id === skill.id ? {...item, enabled: enabled.checked} : item)});
        };
        const choose = doc.createElement('button');
        choose.type = 'button';
        choose.className = 'project-row';
        choose.textContent = skill.name || '未命名 Skill';
        choose.disabled = blocked;
        choose.setAttribute('aria-pressed', String(skill.id === selectedID));
        choose.onclick = () => { selectedID = skill.id; render(model.snapshot(), blocked); };
        row.append(enabled, choose);
        list.append(row);
      }
      listSignature = listKey;
    }
    const formKey = JSON.stringify([projectID, state.formVersion, selectedID]);
    if (formKey !== formSignature) {
      nameField.value = selected?.name || '';
      descriptionField.value = selected?.description || '';
      contentField.value = selected?.content || '';
      formSignature = formKey;
    }
    nameField.disabled = descriptionField.disabled = contentField.disabled = blocked || !selected;
    get('projectRemoveSkill').disabled = blocked || !selected;
    get('projectAddSkill').disabled = blocked || skills.length >= skillLimits.count;
    const enabledCount = skills.filter(skill => skill.enabled).length;
    const runes = enabledSkillRunes(skills);
    get('projectSkillUsage').textContent = `已启用 ${enabledCount} / 共 ${skills.length} 个，全文 ${runes} 字符`;
    get('projectSkillHint').textContent = selected ? skillSaveError(skills) || '修改与启用选择在保存作品资料后生效。' : '从左侧选择 Skill，或新增一份文风说明。';
  }

  return {render};
}
