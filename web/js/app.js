import {
  fetchKPIs,
  fetchShipments,
  fetchShipmentDetail,
  fetchBrands,
  startSimulation,
  sendCustomerMessage,
  sendOpsMessage,
  toggleTakeover,
  triggerNoReply,
  resetSimulation,
  createDemoNDR,
  openEventStream,
} from './api.js';
import { state, mergeMessages } from './state.js';
import {
  renderKPIs,
  renderShipmentList,
  renderOpsMonitor,
  renderCustomerPane,
} from './render.js';

const BRAND_STORAGE_KEY = 'ndr_console_brand_name';

const dom = {
  brandLogo: document.getElementById('brandLogo'),
  sseStatus: document.getElementById('sseStatus'),
  workspace: document.getElementById('workspace'),
  kpiGrid: document.getElementById('kpiGrid'),
  statusTabs: document.getElementById('statusTabs'),
  filterReason: document.getElementById('filterReason'),
  filterBrand: document.getElementById('filterBrand'),
  filterSearch: document.getElementById('filterSearch'),
  ndrList: document.getElementById('ndrList'),
  resultMeta: document.getElementById('resultMeta'),
  btnPrevPage: document.getElementById('btnPrevPage'),
  btnNextPage: document.getElementById('btnNextPage'),
  btnRefresh: document.getElementById('btnRefresh'),
  btnDemoNdr: document.getElementById('btnDemoNdr'),
  opsQueueView: document.getElementById('opsQueueView'),
  opsMonitorView: document.getElementById('opsMonitorView'),
  opsPovSub: document.getElementById('opsPovSub'),
  btnOpsQueueToggle: document.getElementById('btnOpsQueueToggle'),
  btnCloseSplit: document.getElementById('btnCloseSplit'),
  customerPane: document.getElementById('customerPane'),
  customerPovSub: document.getElementById('customerPovSub'),
  customerChatRoot: document.getElementById('customerChatRoot'),
  btnCloseCustomerPane: document.getElementById('btnCloseCustomerPane'),
  demoNdrDialog: document.getElementById('demoNdrDialog'),
  demoNdrForm: document.getElementById('demoNdrForm'),
  btnCancelDemo: document.getElementById('btnCancelDemo'),
  btnModalCancel: document.getElementById('btnModalCancel'),
  toast: document.getElementById('toast'),
};

let closeGlobalStream = null;
let closeConvStream = null;
let toastTimer = null;
let globalRefreshTimer = null;
let searchTimer = null;

function showToast(message) {
  dom.toast.textContent = message;
  dom.toast.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    dom.toast.hidden = true;
  }, 3200);
}

function initEditableBrandLogo() {
  const saved = localStorage.getItem(BRAND_STORAGE_KEY);
  if (saved && saved.trim()) {
    dom.brandLogo.textContent = saved.trim();
  }

  dom.brandLogo.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      dom.brandLogo.blur();
    }
  });

  dom.brandLogo.addEventListener('blur', () => {
    const cleaned = dom.brandLogo.textContent.replace(/\s+/g, ' ').trim() || 'Dellivery';
    dom.brandLogo.textContent = cleaned;
    localStorage.setItem(BRAND_STORAGE_KEY, cleaned);
  });
}

function syncBrandFilterOptions() {
  const current = state.filters.brand;
  const sorted = Array.from(state.brands).sort((a, b) => a.localeCompare(b));
  dom.filterBrand.replaceChildren(
    new Option('All Brands', ''),
    ...sorted.map((b) => new Option(b, b)),
  );
  dom.filterBrand.value = sorted.includes(current) ? current : '';
}

async function loadKPIs() {
  try {
    state.kpis = await fetchKPIs();
    renderKPIs(dom.kpiGrid, state.kpis);
  } catch (err) {
    showToast(`KPI load error: ${err.message}`);
  }
}

async function loadBrands() {
  try {
    const list = await fetchBrands();
    list.forEach((b) => state.brands.add(b));
    syncBrandFilterOptions();
  } catch {
    // Non-blocking: brands are also collected from loaded shipments
  }
}

async function loadShipments() {
  state.loadingList = true;
  renderAll();

  try {
    const rows = await fetchShipments(state.filters);
    state.shipments = rows;
    rows.forEach((r) => {
      if (r.brand) state.brands.add(r.brand);
    });
    syncBrandFilterOptions();
  } catch (err) {
    showToast(`Failed loading NDRs: ${err.message}`);
  } finally {
    state.loadingList = false;
    renderAll();
  }
}

async function loadDetail(awb, { silent = false } = {}) {
  const existing = state.detailsByAWB.get(awb);
  if (!silent && !existing) {
    state.detailsByAWB.set(awb, { loading: true, messages: [], timeline: [] });
    renderAll();
  }

  try {
    const detail = await fetchShipmentDetail(awb);
    state.detailsByAWB.set(awb, { ...detail, loading: false });

    // Keep summary list row in sync with latest status / takeover flag
    const idx = state.shipments.findIndex((s) => s.awb === awb);
    if (idx >= 0 && detail.shipment) {
      state.shipments[idx] = detail.shipment;
    }
    return detail;
  } catch (err) {
    if (!silent) showToast(`Could not load ${awb}: ${err.message}`);
    state.detailsByAWB.delete(awb);
    return null;
  } finally {
    renderAll();
  }
}

function subscribeConversation(convId, awb) {
  if (closeConvStream) {
    closeConvStream();
    closeConvStream = null;
  }
  if (!convId) return;

  closeConvStream = openEventStream(`/api/conversations/${encodeURIComponent(convId)}/stream`, {
    onMessage: () => {
      // Refresh authoritative shipment detail, timeline, and KPIs on any SSE push
      loadDetail(awb, { silent: true });
      loadKPIs();
    },
  });
}

function closeSplitView() {
  if (closeConvStream) {
    closeConvStream();
    closeConvStream = null;
  }
  state.split = null;
  dom.workspace.classList.remove('is-split');
  dom.customerPane.setAttribute('aria-hidden', 'true');
  renderAll();
}

async function openSimulation(awb) {
  state.expandedAWBs.add(awb);
  state.split = {
    awb,
    showQueueInLeft: false,
    showMonitorTimeline: false,
    sendingCustomer: false,
    sendingOps: false,
    togglingTakeover: false,
  };

  dom.workspace.classList.add('is-split');
  dom.customerPane.setAttribute('aria-hidden', 'false');
  renderAll();

  let detail = await loadDetail(awb);
  if (!detail) {
    closeSplitView();
    return;
  }

  // Start AI outreach on demand if this NDR has no active conversation yet
  if (!detail.conversation) {
    try {
      const started = await startSimulation(awb);
      detail.conversation = started.conversation;
      detail.messages = mergeMessages(detail.messages, started.messages);
      state.detailsByAWB.set(awb, { ...detail, loading: false });
      renderAll();
      // Pull updated timeline after opener is logged
      detail = (await loadDetail(awb, { silent: true })) || detail;
    } catch (err) {
      showToast(`Simulation failed: ${err.message}`);
      return;
    }
  }

  if (detail.conversation?.id) {
    subscribeConversation(detail.conversation.id, awb);
  }
}

const handlers = {
  onToggleExpand(awb) {
    if (state.expandedAWBs.has(awb)) {
      state.expandedAWBs.delete(awb);
      renderAll();
      return;
    }
    state.expandedAWBs.add(awb);
    loadDetail(awb);
  },

  onToggleTimeline(awb) {
    if (state.openTimelines.has(awb)) {
      state.openTimelines.delete(awb);
    } else {
      state.openTimelines.add(awb);
      loadDetail(awb, { silent: true });
    }
    renderAll();
  },

  onOpenSimulation(awb) {
    openSimulation(awb);
  },

  onToggleMonitorTimeline() {
    if (!state.split) return;
    state.split.showMonitorTimeline = !state.split.showMonitorTimeline;
    if (state.split.showMonitorTimeline) {
      loadDetail(state.split.awb, { silent: true });
    }
    renderAll();
  },

  async onSendCustomerMessage(convId, text) {
    if (!state.split) return;
    const awb = state.split.awb;
    const detail = state.detailsByAWB.get(awb);
    if (!detail) return;

    // Optimistic append so customer sees their message immediately
    detail.messages = mergeMessages(detail.messages, [
      { id: `local-${Date.now()}`, sender: 'customer', content: text, createdAt: new Date().toISOString() },
    ]);
    state.split.sendingCustomer = true;
    renderAll();

    try {
      const res = await sendCustomerMessage(convId, text);
      if (res.conversation) detail.conversation = res.conversation;
      if (res.messages.length) {
        detail.messages = res.messages;
      }
      await loadDetail(awb, { silent: true });
      await Promise.all([loadKPIs(), loadShipments()]);
    } catch (err) {
      showToast(err.message);
      await loadDetail(awb, { silent: true });
    } finally {
      if (state.split) state.split.sendingCustomer = false;
      renderAll();
    }
  },

  async onSendOpsMessage(convId, text) {
    if (!state.split) return;
    const awb = state.split.awb;
    state.split.sendingOps = true;
    renderAll();

    try {
      const msg = await sendOpsMessage(convId, text);
      const detail = state.detailsByAWB.get(awb);
      if (detail && msg) {
        detail.messages = mergeMessages(detail.messages, [msg]);
      }
      await loadDetail(awb, { silent: true });
    } catch (err) {
      showToast(err.message);
    } finally {
      if (state.split) state.split.sendingOps = false;
      renderAll();
    }
  },

  async onToggleTakeover(awb, enabled) {
    if (!state.split) return;
    state.split.togglingTakeover = true;
    renderAll();

    try {
      await toggleTakeover(awb, enabled);
      showToast(enabled ? 'Ops took control — AI paused' : 'Handed control back to AI');
      await loadDetail(awb, { silent: true });
      await loadShipments();
    } catch (err) {
      showToast(`Takeover failed: ${err.message}`);
    } finally {
      if (state.split) state.split.togglingTakeover = false;
      renderAll();
    }
  },

  async onTriggerNoReply(awb) {
    try {
      const res = await triggerNoReply(awb);
      showToast(`No-reply check: ${res.outcome || 'processed'}`);
      await loadDetail(awb, { silent: true });
      await Promise.all([loadKPIs(), loadShipments()]);
    } catch (err) {
      showToast(err.message);
    }
  },

  async onResetSimulation(awb) {
    try {
      await resetSimulation(awb);
      showToast(`Simulation reset for ${awb}`);
      if (state.split?.awb === awb) {
        closeSplitView();
      }
      state.detailsByAWB.delete(awb);
      await Promise.all([loadKPIs(), loadShipments()]);
      if (state.expandedAWBs.has(awb)) {
        await loadDetail(awb);
      }
    } catch (err) {
      showToast(`Reset failed: ${err.message}`);
    }
  },
};

function renderAll() {
  const isSplit = Boolean(state.split);
  const showMonitor = isSplit && !state.split.showQueueInLeft;

  dom.opsQueueView.hidden = showMonitor;
  dom.opsMonitorView.hidden = !showMonitor;

  if (isSplit) {
    const detail = state.detailsByAWB.get(state.split.awb);
    dom.opsPovSub.textContent = showMonitor
      ? `Monitoring ${state.split.awb}`
      : 'Queue View (Simulation Active)';
    dom.customerPovSub.textContent = `${state.split.awb} · Customer Thread`;
    dom.btnOpsQueueToggle.textContent = showMonitor ? '← Queue' : 'Monitor';

    if (showMonitor) {
      renderOpsMonitor(dom.opsMonitorView, state.split, detail, handlers);
    }
    renderCustomerPane(dom.customerChatRoot, state.split, detail, handlers);
  }

  renderShipmentList(dom.ndrList, state, handlers);

  const count = state.shipments.length;
  const start = count ? state.filters.offset + 1 : 0;
  const end = state.filters.offset + count;
  const statusLabel = state.filters.status || 'all';
  dom.resultMeta.textContent = count
    ? `Showing ${start}–${end} (${statusLabel})`
    : `0 NDRs (${statusLabel})`;
  dom.btnPrevPage.disabled = state.filters.offset === 0;
  dom.btnNextPage.disabled = count < state.filters.limit;
}

function wireUIEvents() {
  dom.statusTabs.addEventListener('click', (e) => {
    const btn = e.target.closest('.status-tab');
    if (!btn) return;
    dom.statusTabs.querySelectorAll('.status-tab').forEach((t) => {
      const active = t === btn;
      t.classList.toggle('is-active', active);
      t.setAttribute('aria-selected', String(active));
    });
    state.filters.status = btn.dataset.status || '';
    state.filters.offset = 0;
    loadShipments();
  });

  dom.filterReason.addEventListener('change', () => {
    state.filters.reasonCode = dom.filterReason.value;
    state.filters.offset = 0;
    loadShipments();
  });

  dom.filterBrand.addEventListener('change', () => {
    state.filters.brand = dom.filterBrand.value;
    state.filters.offset = 0;
    loadShipments();
  });

  dom.filterSearch.addEventListener('input', () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      state.filters.search = dom.filterSearch.value.trim();
      state.filters.offset = 0;
      loadShipments();
    }, 240);
  });

  dom.btnPrevPage.addEventListener('click', () => {
    state.filters.offset = Math.max(0, state.filters.offset - state.filters.limit);
    loadShipments();
  });

  dom.btnNextPage.addEventListener('click', () => {
    state.filters.offset += state.filters.limit;
    loadShipments();
  });

  dom.btnRefresh.addEventListener('click', () => {
    loadKPIs();
    loadShipments();
    if (state.split?.awb) loadDetail(state.split.awb, { silent: true });
  });

  dom.btnOpsQueueToggle.addEventListener('click', () => {
    if (!state.split) return;
    state.split.showQueueInLeft = !state.split.showQueueInLeft;
    renderAll();
  });

  dom.btnCloseSplit.addEventListener('click', closeSplitView);
  dom.btnCloseCustomerPane.addEventListener('click', closeSplitView);

  document.addEventListener('keydown', (e) => {
    if (e.key === 'Escape' && state.split && !dom.demoNdrDialog.open) {
      closeSplitView();
    }
  });

  // Demo NDR modal
  const closeModal = () => dom.demoNdrDialog.close();
  dom.btnDemoNdr.addEventListener('click', () => dom.demoNdrDialog.showModal());
  dom.btnCancelDemo.addEventListener('click', closeModal);
  dom.btnModalCancel.addEventListener('click', closeModal);

  dom.demoNdrForm.addEventListener('submit', async (e) => {
    e.preventDefault();
    const fd = new FormData(dom.demoNdrForm);
    // Match JSON keys expected by tms.SandboxNDRRequest
    const payload = {
      brand: String(fd.get('brand') || '').trim(),
      reason_code: String(fd.get('reason_code') || ''),
      city: String(fd.get('city') || '').trim(),
      preferred_language: String(fd.get('preferred_language') || 'en'),
      payment_mode: String(fd.get('payment_mode') || 'COD'),
      cod_amount: Number(fd.get('cod_amount') || 0),
    };
    try {
      await createDemoNDR(payload);
      closeModal();
      showToast('Demo NDR ingested');
      await Promise.all([loadKPIs(), loadShipments()]);
    } catch (err) {
      showToast(`Demo NDR error: ${err.message}`);
    }
  });
}

function connectGlobalStream() {
  const label = dom.sseStatus.querySelector('.sse-label');
  closeGlobalStream = openEventStream('/api/events/stream', {
    onConnected: () => {
      dom.sseStatus.classList.add('is-live');
      label.textContent = 'Live';
    },
    onMessage: () => {
      // Debounce bursts so rapid events trigger a single clean refresh
      clearTimeout(globalRefreshTimer);
      globalRefreshTimer = setTimeout(() => {
        loadKPIs();
        loadShipments();
        if (state.split?.awb) {
          loadDetail(state.split.awb, { silent: true });
        }
      }, 300);
    },
    onError: () => {
      dom.sseStatus.classList.remove('is-live');
      label.textContent = 'Reconnecting';
    },
  });
}

window.addEventListener('beforeunload', () => {
  if (closeGlobalStream) closeGlobalStream();
  if (closeConvStream) closeConvStream();
});

// Boot
initEditableBrandLogo();
wireUIEvents();
connectGlobalStream();
Promise.all([loadKPIs(), loadBrands(), loadShipments()]);
