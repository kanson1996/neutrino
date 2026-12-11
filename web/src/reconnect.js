// Reconnect backoff for the session terminal WebSocket.
//
// The delay doubles from 1s and is capped at 15s, with ±20% jitter so that a
// restarting hub does not get every open tab reconnecting on the same tick.
// The cap applies to the nominal delay; the jittered result may be up to 20%
// above it. `attempt` is zero-based: 0 -> 1s, 1 -> 2s, 2 -> 4s, 3 -> 8s,
// 4+ -> 15s.
export function nextReconnectDelay(attempt, opts = {}) {
  const baseMs = opts.baseMs ?? 1000;
  const maxMs = opts.maxMs ?? 15000;
  const factor = opts.factor ?? 2;
  const jitter = opts.jitter ?? 0.2;
  const random = opts.random ?? Math.random;

  const n = Math.max(0, Math.floor(Number(attempt) || 0));
  const nominal = Math.min(maxMs, baseMs * Math.pow(factor, n));
  const spread = nominal * jitter;
  const delay = nominal - spread + random() * spread * 2;
  return Math.round(delay);
}
