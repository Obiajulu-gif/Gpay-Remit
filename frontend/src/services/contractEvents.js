// Real-time contract events over WebSocket (#535).
//
// The backend streams events from /ws/contract-events. This client reconnects
// with exponential backoff and resumes from the last cursor it saw, so a
// dropped connection neither replays nor skips events.

export const MIN_BACKOFF_MS = 1000;
export const MAX_BACKOFF_MS = 30000;

export function nextBackoff(current) {
  if (!current || current < MIN_BACKOFF_MS) return MIN_BACKOFF_MS;
  return Math.min(current * 2, MAX_BACKOFF_MS);
}

export function buildEventsUrl(base, { contractId, cursor } = {}) {
  const url = new URL(base);
  if (contractId) url.searchParams.set('contract_id', contractId);
  if (cursor) url.searchParams.set('cursor', cursor);
  return url.toString();
}

/**
 * Opens the stream and keeps it open until `close()` is called.
 *
 * Callbacks:
 *  - onEvent(event): a contract event, as returned by the backend
 *  - onStatus(status): 'connecting' | 'open' | 'reconnecting' | 'closed'
 *  - onError(message): an upstream error the server reported
 *
 * `WebSocketImpl` is injectable for tests.
 */
export function connectContractEvents({
  url,
  contractId,
  cursor: initialCursor = '',
  onEvent,
  onStatus = () => {},
  onError = () => {},
  WebSocketImpl = typeof WebSocket !== 'undefined' ? WebSocket : undefined,
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (id) => clearTimeout(id),
}) {
  let cursor = initialCursor;
  let socket = null;
  let timer = null;
  let backoff = 0;
  let closed = false;

  const open = () => {
    if (closed) return;
    onStatus(backoff === 0 ? 'connecting' : 'reconnecting');
    socket = new WebSocketImpl(buildEventsUrl(url, { contractId, cursor }));

    socket.onopen = () => {
      backoff = 0;
      onStatus('open');
    };

    socket.onmessage = (message) => {
      let data;
      try {
        data = JSON.parse(message.data);
      } catch {
        return;
      }
      if (data.type === 'event' && data.event) {
        onEvent(data.event);
      } else if (data.type === 'cursor' && data.cursor) {
        cursor = data.cursor;
      } else if (data.type === 'error') {
        onError(data.message || 'Upstream error');
      }
    };

    socket.onclose = () => {
      socket = null;
      if (closed) return;
      backoff = nextBackoff(backoff);
      timer = setTimer(open, backoff);
    };
  };

  open();

  return {
    close() {
      closed = true;
      if (timer) clearTimer(timer);
      if (socket) socket.close();
      onStatus('closed');
    },
    getCursor() {
      return cursor;
    },
  };
}
