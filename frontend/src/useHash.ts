import { useSyncExternalStore } from 'react'

function subscribe(onChange: () => void) {
  window.addEventListener('hashchange', onChange)
  return () => window.removeEventListener('hashchange', onChange)
}

/** The part of the address after "#". With two pages, a router is not needed. */
export function useHash(): string {
  return useSyncExternalStore(subscribe, () => window.location.hash)
}
