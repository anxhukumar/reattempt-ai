/**
 * Centralized UI state for the Ops Console and Split Simulator.
 */

export const state = {
  kpis: null,
  shipments: [],
  brands: new Set(),

  // Default filter opens directly to active/open NDRs for ops focus
  filters: {
    status: 'open',
    reasonCode: '',
    brand: '',
    search: '',
    limit: 50,
    offset: 0,
  },

  loadingList: false,
  expandedAWBs: new Set(),
  openTimelines: new Set(),
  detailsByAWB: new Map(), // awb -> { shipment, conversation, messages, timeline, loading }

  // Active split-screen simulation state (null when closed)
  split: null, // { awb, showQueueInLeft, showMonitorTimeline, sendingCustomer, sendingOps, togglingTakeover }
};

export function mergeMessages(existing = [], incoming = []) {
  const byKey = new Map();
  const keyOf = (m, idx) =>
    m.id !== null && m.id !== undefined && m.id !== ''
      ? `id:${m.id}`
      : `sig:${m.sender}:${m.createdAt || idx}:${m.content}`;

  existing.forEach((m, i) => byKey.set(keyOf(m, i), m));
  incoming.forEach((m, i) => {
    if (m) byKey.set(keyOf(m, existing.length + i), m);
  });

  return Array.from(byKey.values());
}
