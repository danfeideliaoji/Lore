import test from 'node:test';
import assert from 'node:assert/strict';
import { storageKey } from '../assets/storage-key.mjs';

test('Lore prefers current data and retains old drafts without copying them', () => {
  const data = new Map();
  const view = { localStorage: { getItem: key => data.get(key) ?? null } };
  for (const suffix of ['pending.v1', 'project-draft.v1.p_1', 'display.v1']) {
    const old = 'story-demo.' + suffix, current = 'lore.' + suffix;
    assert.equal(storageKey(suffix, view), current);
    data.set(old, 'draft');
    assert.equal(storageKey(suffix, view), old);
    assert.equal(data.has(current), false);
    const previous = 'story-studio.' + suffix;
    data.set(previous, 'existing');
    assert.equal(storageKey(suffix, view), previous);
    assert.equal(data.has(current), false);
    data.set(current, 'new');
    assert.equal(storageKey(suffix, view), current);
  }
  assert.equal(storageKey('pending.v1', { get localStorage() { throw new Error(); } }), 'lore.pending.v1');
});
