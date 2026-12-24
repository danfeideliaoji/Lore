// Keep existing drafts and unconfirmed actions in place. Copying them would
// risk reviving a cleared action or exceeding the origin's storage quota.
export function storageKey(suffix, view = globalThis) {
  const current = 'lore.' + suffix;
  try {
    const storage = view.localStorage;
    if (storage && storage.getItem(current) === null) {
      for (const prefix of ['story-studio.', 'story-demo.']) {
        if (storage.getItem(prefix + suffix) !== null) return prefix + suffix;
      }
    }
  } catch { /* Clients handle unavailable storage when they read or write. */ }
  return current;
}
