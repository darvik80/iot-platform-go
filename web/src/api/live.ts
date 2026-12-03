import { useEffect } from 'react';
import { platformWS } from './ws';

// useLiveReload keeps a page's data fresh.
//
// It calls load() on mount, whenever load changes, and whenever one of the
// WebSocket events in `events` arrives (debounced, so a burst of events causes
// one request). While the WebSocket is disconnected it also polls every
// `fallbackMs`, so a page does not go stale just because the socket dropped.
//
// load must be stable (wrap it in useCallback with its filter dependencies):
// a new function identity triggers an immediate reload.
export function useLiveReload(load: () => unknown, events: readonly string[], fallbackMs = 15000, debounceMs = 300) {
  // Depend on the event names by value so callers can pass a literal array.
  const eventKey = events.join('|');

  useEffect(() => {
    const names = new Set(eventKey.split('|'));
    const run = () => {
      void load();
    };
    run();

    let debounce: number | undefined;
    const unsubscribe = platformWS.subscribe((msg) => {
      if (!msg.event || !names.has(msg.event)) return;
      window.clearTimeout(debounce);
      debounce = window.setTimeout(run, debounceMs);
    });

    const poll = window.setInterval(() => {
      if (!platformWS.isOpen()) run();
    }, fallbackMs);

    return () => {
      window.clearTimeout(debounce);
      window.clearInterval(poll);
      unsubscribe();
    };
  }, [load, eventKey, fallbackMs, debounceMs]);
}
