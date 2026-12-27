/**
 * Safe DOM builders. Every dynamic string is injected via textContent / TextNode
 * rather than innerHTML to prevent XSS from customer messages or TMS payloads.
 */

const MAX_CUSTOMER_CHARS = 500;

export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, val] of Object.entries(attrs || {})) {
    if (val === undefined || val === null || val === false) continue;
    if (key === 'class') {
      node.className = val;
    } else if (key === 'dataset' && typeof val === 'object') {
      for (const [dk, dv] of Object.entries(val)) node.dataset[dk] = dv;
    } else if (key.startsWith('on') && typeof val === 'function') {
      node.addEventListener(key.slice(2).toLowerCase(), val);
    } else if (key in node && key !== 'list') {
      node[key] = val;
    } else {
      node.setAttribute(key, String(val));
    }
  }
  for (const child of children.flat()) {
    if (child === null || child === undefined || child === false) continue;
    node.appendChild(typeof child === 'string' || typeof child === 'number'
      ? document.createTextNode(String(child))
      : child);
  }
  return node;
}

export function formatINR(amount) {
  const num = Number(amount || 0);
  return `₹${num.toFixed(num > 0 && num < 1 ? 3 : 2)}`;
}

export function formatReason(code) {
  if (!code) return '—';
  return code
    .toLowerCase()
    .replace(/_/g, ' ')
    .replace(/\b\w/g, (c) => c.toUpperCase());
}

export function formatDateTime(iso) {
  if (!iso) return '—';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return String(iso);
  return d.toLocaleString('en-IN', {
    day: '2-digit',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  });
}

export function formatTime(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString('en-IN', { hour: '2-digit', minute: '2-digit', hour12: false });
}

function statusBadge(status, humanTakeover = false) {
  const normalized = (status || 'open').toLowerCase();
  const known = ['open', 'resolved', 'rto', 'escalated', 'opted_out'];
  const cls = known.includes(normalized) ? `badge-${normalized}` : 'badge-default';
  const label = normalized.replace(/_/g, ' ');
  return el('span', { class: 'status-wrap' },
    el('span', { class: `badge ${cls}` }, label),
    humanTakeover ? el('span', { class: 'badge-ops', title: 'Human Ops Takeover Active' }, 'OPS') : null,
  );
}

export function renderKPIs(container, kpis) {
  const open = kpis?.open ?? '—';
  const resolved = kpis?.resolved ?? '—';
  const rescueRate = kpis ? `${Number(kpis.rescue_rate_pct || 0).toFixed(1)}% rate` : '—';
  const rtoEsc = kpis ? `${(kpis.rto || 0) + (kpis.escalated || 0)}` : '—';
  const rtoSub = kpis ? `${kpis.rto || 0} RTO · ${kpis.escalated || 0} Esc` : '—';
  const costPerRescue = kpis ? formatINR(kpis.cost_per_rescue_inr) : '—';
  const totalCost = kpis ? `${formatINR(kpis.total_cost_inr)} total` : '—';
  const llmCalls = kpis?.llm_calls_today ?? '—';

  const cards = [
    { label: 'Open NDRs', value: open, sub: 'Awaiting action' },
    { label: 'Resolved', value: resolved, sub: rescueRate },
    { label: 'RTO / Escalated', value: rtoEsc, sub: rtoSub },
    { label: 'Cost / Rescue', value: costPerRescue, sub: totalCost },
    { label: 'LLM Calls Today', value: llmCalls, sub: 'Router metered' },
  ];

  container.replaceChildren(
    ...cards.map((c) =>
      el('div', { class: 'kpi-card' },
        el('div', { class: 'kpi-label' }, c.label),
        el('div', { class: 'kpi-value' }, c.value),
        el('div', { class: 'kpi-sub' }, c.sub),
      ),
    ),
  );
}

export function renderTimelineList(events = []) {
  if (!events.length) {
    return el('div', { class: 'mono-meta' }, 'No timeline events recorded yet.');
  }

  return el('ul', { class: 'timeline-list' },
    ...events.map((ev) => {
      const payloadSummary =
        ev.summary ||
        (ev.payload && typeof ev.payload === 'object' ? JSON.stringify(ev.payload) : String(ev.payload || ''));
      const heading = ev.actor ? `${ev.eventType} · ${ev.actor}` : ev.eventType;

      return el('li', { class: 'timeline-entry' },
        el('span', { class: 'timeline-time' }, formatDateTime(ev.createdAt)),
        el('div', {},
          el('div', { class: 'timeline-event-type' }, heading),
          payloadSummary ? el('div', { class: 'timeline-summary' }, payloadSummary) : null,
        ),
      );
    }),
  );
}

export function renderShipmentList(container, state, handlers) {
  if (state.loadingList && !state.shipments.length) {
    container.replaceChildren(el('div', { class: 'empty-state' }, 'Loading ingested NDRs...'));
    return;
  }

  if (!state.shipments.length) {
    container.replaceChildren(
      el('div', { class: 'empty-state' }, 'No NDRs match the active filters.'),
    );
    return;
  }

  const rows = state.shipments.map((sh) => {
    const isExpanded = state.expandedAWBs.has(sh.awb);
    const isTimelineOpen = state.openTimelines.has(sh.awb);
    const isActiveSim = state.split?.awb === sh.awb;
    const detail = state.detailsByAWB.get(sh.awb);

    const paymentText = sh.paymentMode.toUpperCase() === 'COD'
      ? `COD · ₹${sh.codAmount}`
      : sh.paymentMode.toUpperCase();

    const summaryBtn = el('button', {
      type: 'button',
      class: 'ndr-row-summary',
      'aria-expanded': String(isExpanded),
      onClick: () => handlers.onToggleExpand(sh.awb),
    },
      el('span', { class: 'chevron', 'aria-hidden': 'true' }, '▸'),
      el('div', {},
        el('span', { class: 'cell-awb' }, sh.awb),
        el('span', { class: 'cell-sub' }, sh.brand || 'Unassigned Brand'),
      ),
      el('div', {}, formatReason(sh.reasonCode)),
      statusBadge(sh.ndrStatus, sh.humanTakeover),
      el('div', { class: 'cell-mono' }, paymentText),
      el('div', {},
        el('span', {}, sh.addressCity || '—'),
        el('span', { class: 'cell-sub cell-mono' }, sh.addressPincode || ''),
      ),
      el('div', { class: 'cell-mono align-right' }, `#${sh.attemptNo}`),
    );

    let detailPanel = null;
    if (isExpanded) {
      detailPanel = renderExpandedRow(sh, detail, isTimelineOpen, isActiveSim, handlers);
    }

    return el('article', {
      class: `ndr-item${isExpanded ? ' is-expanded' : ''}${isActiveSim ? ' is-active-sim' : ''}`,
    }, summaryBtn, detailPanel);
  });

  container.replaceChildren(...rows);
}

function renderExpandedRow(sh, detail, isTimelineOpen, isActiveSim, handlers) {
  if (!detail || detail.loading) {
    return el('div', { class: 'ndr-detail' },
      el('div', { class: 'mono-meta' }, 'Loading shipment details...'),
    );
  }

  const s = detail.shipment || sh;
  const conv = detail.conversation;
  const itemsText = s.items.length
    ? s.items.map((it) => `${it.name || it.Name || it.sku || 'Item'} ×${it.qty || it.Qty || 1}`).join(', ')
    : '—';

  const kv = (label, value, mono = false) =>
    el('div', {},
      el('div', { class: 'detail-kv-label' }, label),
      el('div', { class: `detail-kv-value${mono ? ' cell-mono' : ''}` }, value || '—'),
    );

  const simLabel = isActiveSim
    ? 'Viewing Simulation'
    : conv
      ? 'Open Simulation'
      : 'Simulate Conversation';

  return el('div', { class: 'ndr-detail' },
    el('div', { class: 'detail-grid' },
      kv('Customer', s.customerName),
      kv('Phone', s.customerPhone, true),
      kv('Address', [s.addressLine1, s.addressCity, s.addressPincode].filter(Boolean).join(', ')),
      kv('Items', itemsText),
      kv('Last Attempt', formatDateTime(s.attemptedAt), true),
      kv('Conversation', conv ? `${conv.status} · ${formatINR(conv.totalCostInr)}` : 'Not started', true),
    ),

    el('div', { class: 'detail-actions' },
      el('div', { class: 'detail-actions-left' },
        el('button', {
          type: 'button',
          class: 'btn btn-subtle btn-xs',
          onClick: () => handlers.onToggleTimeline(s.awb),
        }, isTimelineOpen ? 'Hide Timeline Logs' : `Timeline Logs (${detail.timeline.length})`),

        conv ? el('button', {
          type: 'button',
          class: 'btn btn-ghost btn-xs',
          onClick: () => handlers.onResetSimulation(s.awb),
        }, 'Reset Sim') : null,
      ),

      el('div', { class: 'detail-actions-right' },
        el('button', {
          type: 'button',
          class: 'btn btn-primary btn-xs',
          onClick: () => handlers.onOpenSimulation(s.awb),
        }, simLabel),
      ),
    ),

    isTimelineOpen
      ? el('div', { class: 'timeline-panel' }, renderTimelineList(detail.timeline))
      : null,
  );
}

export function renderOpsMonitor(container, splitState, detail, handlers) {
  if (!detail || !detail.shipment) {
    container.replaceChildren(el('div', { class: 'empty-state' }, 'Loading Ops Monitor...'));
    return;
  }

  const sh = detail.shipment;
  const conv = detail.conversation;
  const messages = detail.messages || [];
  const isTakeover = Boolean(sh.humanTakeover);
  const totalCost = messages.reduce((sum, m) => sum + (m.costInr || 0), 0);

  const header = el('div', { class: 'monitor-header' },
    el('div', {},
      el('div', { class: 'monitor-title' }, `${sh.awb} · ${sh.brand}`),
      el('div', { class: 'cell-sub' }, `${sh.customerName || 'Customer'} · ${formatReason(sh.reasonCode)}`),
    ),
    el('div', { class: 'monitor-controls' },
      statusBadge(sh.ndrStatus, isTakeover),
      el('button', {
        type: 'button',
        class: `btn btn-xs ${isTakeover ? 'btn-takeover-active' : 'btn-subtle'}`,
        disabled: Boolean(splitState.togglingTakeover),
        onClick: () => handlers.onToggleTakeover(sh.awb, !isTakeover),
      }, isTakeover ? 'Hand Back to AI' : 'Take Control'),
    ),
  );

  const metaItems = [
    el('span', { class: 'monitor-meta-item' }, `LANG: ${sh.preferredLanguage.toUpperCase()}`),
    el('span', { class: 'monitor-meta-item' }, `PAY: ${sh.paymentMode}${sh.paymentMode === 'COD' ? ` ₹${sh.codAmount}` : ''}`),
    el('span', { class: 'monitor-meta-item' }, `COST: ${formatINR(totalCost)}`),
    conv?.executedAction
      ? el('span', { class: 'monitor-meta-item' }, `ACTION: ${conv.executedAction.toUpperCase()}`)
      : null,
  ].filter(Boolean);

  const metaStrip = el('div', { class: 'monitor-meta-row' },
    el('div', { class: 'monitor-meta-items' }, ...metaItems),
    el('div', { class: 'monitor-meta-actions' },
      el('button', {
        type: 'button',
        class: 'btn btn-ghost btn-xs',
        onClick: () => handlers.onToggleMonitorTimeline(),
      }, splitState.showMonitorTimeline ? 'Hide Logs' : `Logs (${detail.timeline.length})`),
      el('button', {
        type: 'button',
        class: 'btn btn-ghost btn-xs',
        onClick: () => handlers.onTriggerNoReply(sh.awb),
      }, 'No-Reply Check'),
      el('button', {
        type: 'button',
        class: 'btn btn-ghost btn-xs',
        onClick: () => handlers.onResetSimulation(sh.awb),
      }, 'Reset'),
    ),
  );

  const timelineWrap = splitState.showMonitorTimeline
    ? el('div', { class: 'monitor-timeline-wrap' },
        el('div', { class: 'timeline-panel' }, renderTimelineList(detail.timeline)),
      )
    : null;

  const feed = el('div', { class: 'monitor-feed', id: 'opsMonitorFeed' },
    messages.length
      ? messages.map((m) => {
          const senderLabel = m.sender === 'agent' ? 'AI Agent' : m.sender === 'ops' ? 'Ops Human' : 'Customer';
          const metrics = (m.inputTokens || m.outputTokens || m.costInr)
            ? `${m.inputTokens}in/${m.outputTokens}out · ${formatINR(m.costInr)} · ${formatTime(m.createdAt)}`
            : formatTime(m.createdAt);

          return el('div', { class: `monitor-msg is-${m.sender}` },
            el('div', { class: 'monitor-msg-head' },
              el('span', { class: 'monitor-msg-sender' }, senderLabel),
              el('span', {}, metrics),
            ),
            el('div', { class: 'monitor-msg-body' }, m.content),
          );
        })
      : el('div', { class: 'empty-state' }, 'Conversation transcript will stream here.'),
  );

  const opsInput = el('input', {
    type: 'text',
    class: 'composer-input',
    placeholder: isTakeover
      ? 'Reply to customer as Ops team...'
      : 'Take control above to pause AI and reply as Ops...',
    disabled: !isTakeover || !conv || Boolean(splitState.sendingOps),
    autocomplete: 'off',
  });

  const opsForm = el('form', {
    class: 'composer',
    onSubmit: (e) => {
      e.preventDefault();
      const text = opsInput.value.trim();
      if (!text || !conv) return;
      opsInput.value = '';
      handlers.onSendOpsMessage(conv.id, text);
    },
  },
    el('div', { class: 'composer-row' },
      opsInput,
      el('button', {
        type: 'submit',
        class: 'btn btn-primary',
        disabled: !isTakeover || !conv || Boolean(splitState.sendingOps),
      }, splitState.sendingOps ? 'Sending...' : 'Send'),
    ),
    el('div', { class: 'composer-foot' },
      el('span', {}, isTakeover ? 'AI paused — Ops human is active' : 'AI active — monitoring mode'),
      el('span', {}, conv ? conv.id : ''),
    ),
  );

  container.replaceChildren(
    ...[header, metaStrip, timelineWrap, feed, opsForm].filter(Boolean),
  );
  feed.scrollTop = feed.scrollHeight;
}

export function renderCustomerPane(container, splitState, detail, handlers) {
  if (!detail || !detail.shipment) {
    container.replaceChildren(el('div', { class: 'empty-state' }, 'Starting simulation...'));
    return;
  }

  const sh = detail.shipment;
  const conv = detail.conversation;
  const messages = detail.messages || [];
  const isClosed = sh.optedOut || conv?.status === 'closed';

  const header = el('div', { class: 'customer-header' },
    el('div', {},
      el('div', { class: 'cell-awb' }, `${sh.brand || 'Delivery'} Support`),
      el('div', { class: 'cell-sub' }, `Order ${sh.awb} · Acting as ${sh.customerName || 'Customer'}`),
    ),
    el('span', { class: 'mono-meta' }, sh.humanTakeover ? 'Agent connected' : 'Automated'),
  );

  const thread = el('div', { class: 'customer-thread', id: 'customerThread' },
    messages.map((m) => {
      const fromCustomer = m.sender === 'customer';
      const tag = fromCustomer ? 'You' : m.sender === 'ops' ? 'Support' : 'Assistant';
      return el('div', { class: `bubble-row ${fromCustomer ? 'from-customer' : 'from-support'}` },
        el('div', { class: 'bubble' }, m.content),
        el('span', { class: 'bubble-meta' }, `${tag}${m.createdAt ? ` · ${formatTime(m.createdAt)}` : ''}`),
      );
    }),
    splitState.sendingCustomer
      ? el('div', { class: 'typing-pill' }, sh.humanTakeover ? 'Delivered to Ops...' : 'Assistant is typing...')
      : null,
  );

  const counter = el('span', {}, `0/${MAX_CUSTOMER_CHARS}`);
  const input = el('input', {
    type: 'text',
    class: 'composer-input',
    maxlength: String(MAX_CUSTOMER_CHARS),
    placeholder: isClosed
      ? 'Conversation closed or opted out.'
      : 'Type a customer message (e.g. "Deliver tomorrow evening" or "STOP")...',
    disabled: !conv || isClosed || Boolean(splitState.sendingCustomer),
    autocomplete: 'off',
    onInput: (e) => {
      counter.textContent = `${e.target.value.length}/${MAX_CUSTOMER_CHARS}`;
    },
  });

  const form = el('form', {
    class: 'composer',
    onSubmit: (e) => {
      e.preventDefault();
      const text = input.value.trim();
      if (!text || !conv) return;
      input.value = '';
      counter.textContent = `0/${MAX_CUSTOMER_CHARS}`;
      handlers.onSendCustomerMessage(conv.id, text);
    },
  },
    el('div', { class: 'composer-row' },
      input,
      el('button', {
        type: 'submit',
        class: 'btn btn-primary',
        disabled: !conv || isClosed || Boolean(splitState.sendingCustomer),
      }, splitState.sendingCustomer ? '...' : 'Send'),
    ),
    el('div', { class: 'composer-foot' },
      el('span', {}, isClosed ? 'Reset simulation to replay' : 'Enter to send as customer'),
      counter,
    ),
  );

  container.replaceChildren(header, thread, form);
  thread.scrollTop = thread.scrollHeight;
  if (!input.disabled) {
    input.focus();
  }
}
