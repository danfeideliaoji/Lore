export function projectDeleteConfirmation(doc = document) {
  const get = id => doc.getElementById(id), dialog = get('projectDeleteDialog');
  return state => new Promise(resolve => {
    const work = state.document;
    get('projectDeleteName').textContent = work.primary_character?.name ? `${work.title}（角色：${work.primary_character.name}）` : work.title;
    get('projectDeleteDraftWarning').hidden = !state.dirty;
    let finished = false;
    const finish = value => { if (finished) return; finished = true; dialog.close(); resolve(value); };
    get('keepProjectBtn').onclick = () => finish(false);
    get('confirmProjectDeleteBtn').onclick = () => finish(true);
    dialog.oncancel = event => { event.preventDefault(); finish(false); };
    dialog.showModal(); get('keepProjectBtn').focus();
  });
}
