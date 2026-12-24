// Document identity and draft lifecycle remain the responsibility of each editor.
export function canEditStory(state) {
  return Boolean(state?.connected && !state.working && !state.pending &&
    !state.recoveryRequired && !state.session?.memory?.busy);
}
