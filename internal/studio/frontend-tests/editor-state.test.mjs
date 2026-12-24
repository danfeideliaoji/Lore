import test from 'node:test';
import assert from 'node:assert/strict';
import { canEditStory } from '../assets/editor-state.mjs';

test('editors share the story mutation gate for connection, pending actions and recovery', () => {
  const ready = {connected: true, session: {memory: {busy: false}}};
  assert.equal(canEditStory(ready), true);
  for (const state of [undefined, null, {}, {...ready, connected: false},
    {...ready, working: true}, {...ready, pending: {}}, {...ready, recoveryRequired: true},
    {...ready, session: {memory: {busy: true}}}]) {
    assert.equal(canEditStory(state), false);
  }
});
