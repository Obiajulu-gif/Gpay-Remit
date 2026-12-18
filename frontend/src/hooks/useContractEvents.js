import { useEffect, useState } from 'react';
import { connectContractEvents } from '../services/contractEvents';

export const CONTRACT_EVENTS_URL =
  process.env.REACT_APP_EVENTS_WS_URL || 'ws://localhost:8080/ws/contract-events';

const MAX_EVENTS = 100;

/**
 * Subscribes to contract events for `contractId`. Keeps the most recent
 * MAX_EVENTS events, newest first, and reports the connection status.
 */
export default function useContractEvents(contractId, { enabled = true } = {}) {
  const [events, setEvents] = useState([]);
  const [status, setStatus] = useState('closed');
  const [lastError, setLastError] = useState(null);

  useEffect(() => {
    if (!enabled || !contractId) return undefined;

    const stream = connectContractEvents({
      url: CONTRACT_EVENTS_URL,
      contractId,
      onEvent: (event) =>
        setEvents((prev) => [event, ...prev].slice(0, MAX_EVENTS)),
      onStatus: setStatus,
      onError: setLastError,
    });

    return () => stream.close();
  }, [contractId, enabled]);

  return { events, status, lastError };
}
