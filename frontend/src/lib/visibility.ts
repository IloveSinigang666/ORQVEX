// Whether the app window is visible to the user right now. On desktop the
// window can be hidden to the tray; a hidden (or unfocused) window means
// the user is not looking, which is when OS toasts should fire.
export function isDocumentVisible(): boolean {
  if (typeof document === 'undefined') return true
  return document.visibilityState === 'visible' && document.hasFocus()
}
