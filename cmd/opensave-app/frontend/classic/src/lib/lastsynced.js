// When each paired device was last synced with.
//
// The list of devices is sent when one of them comes, goes or changes, and
// the games after every sync. The sync button's panel and the Devices page
// read the device's own time, so they said "8 min ago" beside a game that was
// synced just now, until some device went offline or came back.

/**
 * The devices, each with the latest time any of the games says; the same
 * object when no game knows a later one.
 * @param {Record<string, {lastSynced?: string|null}>} peers
 * @param {Record<string, {lastSyncedWith?: Record<string, string>|null}>} games
 */
export function withLastSynced(peers, games) {
  let out = peers;
  for (const g of Object.values(games ?? {}))
    for (const [id, at] of Object.entries(g?.lastSyncedWith ?? {})) {
      const peer = out[id];
      if (!peer || !(Date.parse(at) > (Date.parse(peer.lastSynced ?? '') || 0))) continue;
      if (out === peers) out = { ...peers };
      out[id] = { ...peer, lastSynced: at };
    }
  return out;
}
