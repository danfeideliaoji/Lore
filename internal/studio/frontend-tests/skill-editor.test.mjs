import test from 'node:test';
import assert from 'node:assert/strict';
import {enabledSkillRunes, validSkillDrafts, skillSaveError} from '../assets/project-skills.mjs';
import {attachSkillEditor} from '../assets/skill-editor.mjs';

test('Skill drafts keep temporary empty fields and validate Unicode save boundaries', () => {
  const blank = {id: 'a', name: '', description: '', content: '', enabled: false};
  assert.equal(validSkillDrafts([blank]), true);
  assert.match(skillSaveError([blank]), /名称/);
  const skill = {...blank, name: '甲', description: '乙', content: '😀'.repeat(7998), enabled: true};
  assert.equal(enabledSkillRunes([skill]), 8000);
  const second = {...skill, id: 'b'};
  assert.equal(skillSaveError([skill, second]), '');
  assert.equal(skillSaveError([{...skill, name: '名'.repeat(100), description: '介'.repeat(300), content: '字'.repeat(20000)}, second]), '');
  assert.equal(skillSaveError([skill, {...second, enabled: false}]), '');
  assert.match(skillSaveError([skill, {...skill}]), /标识/);
});

function editorFixture() {
  function node(tagName = 'div') {
    return {
      tagName, children: [], attributes: {}, value: '', textContent: '', checked: false,
      disabled: false, className: '', hidden: false,
      append(...children) { this.children.push(...children); },
      replaceChildren(...children) { this.children = children; },
      setAttribute(name, value) { this.attributes[name] = value; },
      classList: {toggle() {}},
      focus() {},
    };
  }
  const nodes = new Map();
  const get = id => {
    if (!nodes.has(id)) nodes.set(id, node());
    return nodes.get(id);
  };
  const doc = {getElementById: get, createElement: node};
  let state = {document: {id: 'project-a'}, formVersion: 1, draft: {skills: []}};
  let editor;
  let nextID = 0;
  const model = {
    snapshot: () => structuredClone(state),
    edit(patch) { Object.assign(state.draft, structuredClone(patch)); editor.render(state, false); },
  };
  editor = attachSkillEditor(model, {document: doc, uuid: () => String(++nextID)});
  editor.render(state, false);
  return {get, editor, state: () => state, replace(value) { state = value; editor.render(state, false); }};
}

test('Skill page creates, edits and enables a full-text draft with safe text rendering', () => {
  const f = editorFixture();
  f.get('projectAddSkill').onclick();
  assert.equal(f.state().draft.skills.length, 1);
  assert.equal(f.state().draft.skills[0].enabled, false);
  f.get('projectSkillName').value = '<img src=x onerror=alert(1)>';
  f.get('projectSkillDescription').value = '调查时';
  f.get('projectSkillContent').value = '操作全文'.repeat(500) + '尾部';
  f.get('projectSkillContent').oninput();
  assert.ok(f.state().draft.skills[0].content.endsWith('尾部'));
  const row = f.get('projectSkills').children[0];
  assert.equal(row.children[1].textContent, '<img src=x onerror=alert(1)>');
  row.children[0].checked = true;
  row.children[0].onchange();
  assert.equal(f.state().draft.skills[0].enabled, true);
  assert.match(f.get('projectSkillUsage').textContent, /1/);
  f.editor.render(f.state(), true);
  assert.equal(f.get('projectSkillContent').disabled, true);
});

test('Skill deletion and project changes select the matching editor content', () => {
  const f = editorFixture();
  f.get('projectAddSkill').onclick();
  assert.equal(f.get('projectSkillContent').value, '');
  f.get('projectRemoveSkill').onclick();
  assert.equal(f.state().draft.skills.length, 0);
  assert.equal(f.get('projectSkillContent').value, '');
  f.replace({document: {id: 'project-b'}, formVersion: 1, draft: {skills: [
    {id: 'b', name: '乙技能', description: '', content: '乙作品的完整操作', enabled: true},
  ]}});
  assert.equal(f.get('projectSkillContent').value, '乙作品的完整操作');
  assert.equal(f.get('projectSkillName').value, '乙技能');
});
