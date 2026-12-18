import {
  MAX_BACKOFF_MS,
  MIN_BACKOFF_MS,
  buildEventsUrl,
  connectContractEvents,
  nextBackoff,
} from './contractEvents';

describe('contractEvents', () => {
  test('backoff starts at the minimum and doubles up to the cap', () => {
    expect(nextBackoff(0)).toBe(MIN_BACKOFF_MS);
    expect(nextBackoff(MIN_BACKOFF_MS)).toBe(MIN_BACKOFF_MS * 2);
    expect(nextBackoff(MAX_BACKOFF_MS)).toBe(MAX_BACKOFF_MS);
  });

  test('builds the URL with contract and cursor', () => {
    const url = buildEventsUrl('ws://api.test/ws/contract-events', {
      contractId: 'CABC',
      cursor: 'c42',
    });
    expect(url).toBe('ws://api.test/ws/contract-events?contract_id=CABC&cursor=c42');
  });

  test('reconnects and resumes from the last cursor', () => {
    jest.useFakeTimers();
    const sockets = [];
    class FakeSocket {
      constructor(url) {
        this.url = url;
        sockets.push(this);
      }
      close() {
        this.onclose && this.onclose();
      }
    }
    const events = [];
    const stream = connectContractEvents({
      url: 'ws://api.test/ws/contract-events',
      contractId: 'CABC',
      onEvent: (e) => events.push(e),
      WebSocketImpl: FakeSocket,
    });

    sockets[0].onmessage({ data: JSON.stringify({ type: 'event', event: { id: 'e1' } }) });
    sockets[0].onmessage({ data: JSON.stringify({ type: 'cursor', cursor: 'c1' }) });
    sockets[0].onclose();

    jest.advanceTimersByTime(MIN_BACKOFF_MS);
    expect(sockets).toHaveLength(2);
    expect(sockets[1].url).toContain('cursor=c1');
    expect(events.map((e) => e.id)).toEqual(['e1']);

    stream.close();
    jest.useRealTimers();
  });
});
