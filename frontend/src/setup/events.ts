// The set-up checklist and the timezone banner each load on their own; a
// change made through one tells the others to look again. The one that
// made the change already has the answer and passes itself as the source.
const EVENT = 'cos:setup-changed'

export function notifySetupChanged(source?: object): void {
  window.dispatchEvent(new CustomEvent(EVENT, { detail: source }))
}

export function onSetupChanged(fn: () => void, self?: object): () => void {
  const listener = (e: Event) => { if (!self || (e as CustomEvent).detail !== self) fn() }
  window.addEventListener(EVENT, listener)
  return () => window.removeEventListener(EVENT, listener)
}
