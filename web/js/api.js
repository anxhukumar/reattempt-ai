/**
 * API client, payload normalizers, and SSE stream helpers.
 * Normalizers accept both snake_case and sqlc PascalCase / pgtype shapes
 * so UI code stays decoupled from backend struct serialization details.
 */

function unwrap(value) {
  if (value === null || value === undefined) return value;
  if (typeof value === 'object' && !Array.isArray(value) && 'Valid' in value) {
    if (!value.Valid) return null;
    for (const k of ['String', 'Int32', 'Int64', 'Float64', 'Bool', 'Time', 'Bytes']) {
      if (k in value) return value[k];
    }
  }
  return value;
}

function pick(obj, ...keys) {
  if (!obj || typeof obj !== 'object') return undefined;
  for (const key of keys) {
    if (key in obj && obj[key] !== undefined) {
      return unwrap(obj[key]);
    }
  }
  return undefined;
}

export function normalizeShipment(raw) {
  if (!raw) return null;
  let items = pick(raw, 'items', 'Items');
  if (typeof items === 'string') {
    try { items = JSON.parse(items); } catch { items = []; }
  }
  return {
    awb: String(pick(raw, 'awb', 'AWB', 'Awb') ?? ''),
    brand: String(pick(raw, 'brand', 'Brand') ?? ''),
    reasonCode: String(pick(raw, 'reason_code', 'ReasonCode') ?? ''),
    ndrStatus: String(pick(raw, 'ndr_status', 'NdrStatus', 'status', 'Status') ?? 'open').toLowerCase(),
    attemptNo: Number(pick(raw, 'attempt_no', 'AttemptNo') ?? 1),
    attemptedAt: pick(raw, 'attempted_at', 'AttemptedAt') ?? null,
    paymentMode: String(pick(raw, 'payment_mode', 'PaymentMode') ?? 'COD'),
    codAmount: Number(pick(raw, 'cod_amount', 'CodAmount', 'CODAmount') ?? 0),
    customerName: String(pick(raw, 'customer_name', 'CustomerName') ?? ''),
    customerPhone: String(pick(raw, 'customer_phone', 'CustomerPhone') ?? ''),
    preferredLanguage: String(pick(raw, 'preferred_language', 'PreferredLanguage') ?? 'en'),
    addressLine1: String(pick(raw, 'address_line1', 'AddressLine1') ?? ''),
    addressCity: String(pick(raw, 'address_city', 'AddressCity') ?? ''),
    addressPincode: String(pick(raw, 'address_pincode', 'AddressPincode') ?? ''),
    humanTakeover: Boolean(pick(raw, 'human_takeover', 'HumanTakeover') ?? false),
    optedOut: Boolean(pick(raw, 'opted_out', 'OptedOut') ?? false),
    items: Array.isArray(items) ? items : [],
    updatedAt: pick(raw, 'updated_at', 'UpdatedAt', 'created_at', 'CreatedAt') ?? null,
  };
}

export function normalizeConversation(raw) {
  if (!raw) return null;
  return {
    id: String(pick(raw, 'id', 'ID', 'Id') ?? ''),
    awb: String(pick(raw, 'awb', 'AWB', 'Awb') ?? ''),
    status: String(pick(raw, 'status', 'Status') ?? 'active').toLowerCase(),
    language: String(pick(raw, 'language', 'Language') ?? ''),
    turnCount: Number(pick(raw, 'turn_count', 'TurnCount', 'customer_turns', 'CustomerTurns') ?? 0),
    totalCostInr: Number(pick(raw, 'total_cost_inr', 'TotalCostInr', 'TotalCostINR') ?? 0),
    executedAction: String(pick(raw, 'executed_action', 'ExecutedAction', 'action', 'Action') ?? ''),
    createdAt: pick(raw, 'created_at', 'CreatedAt') ?? null,
  };
}

export function normalizeMessage(raw) {
  if (!raw) return null;
  const content =
    pick(raw, 'content_masked', 'ContentMasked') ??
    pick(raw, 'content_raw', 'ContentRaw') ??
    pick(raw, 'content', 'Content', 'text', 'Text') ??
    '';
  return {
    id: pick(raw, 'id', 'ID', 'Id') ?? null,
    conversationId: String(pick(raw, 'conversation_id', 'ConversationID', 'ConversationId') ?? ''),
    sender: String(pick(raw, 'sender', 'Sender') ?? 'agent').toLowerCase(),
    content: String(content),
    inputTokens: Number(pick(raw, 'input_tokens', 'InputTokens') ?? 0),
    outputTokens: Number(pick(raw, 'output_tokens', 'OutputTokens') ?? 0),
    costInr: Number(pick(raw, 'cost_inr', 'CostInr', 'CostINR') ?? 0),
    createdAt: pick(raw, 'created_at', 'CreatedAt') ?? null,
  };
}

export function normalizeTimelineEvent(raw) {
  if (!raw) return null;
  let payload = pick(raw, 'payload', 'Payload', 'metadata', 'Metadata', 'details', 'Details');
  if (typeof payload === 'string') {
    try { payload = JSON.parse(payload); } catch { /* keep raw string */ }
  }
  return {
    id: pick(raw, 'id', 'ID', 'Id') ?? null,
    eventType: String(pick(raw, 'event_type', 'EventType', 'type', 'Type') ?? 'event'),
    actor: String(pick(raw, 'actor', 'Actor', 'source', 'Source') ?? ''),
    summary: String(pick(raw, 'summary', 'Summary', 'message', 'Message', 'description', 'Description') ?? ''),
    payload,
    createdAt: pick(raw, 'created_at', 'CreatedAt', 'timestamp', 'Timestamp') ?? null,
  };
}

async function request(path, options = {}) {
  const headers = { Accept: 'application/json', ...(options.headers || {}) };
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }

  const res = await fetch(path, {
    ...options,
    headers,
    body: options.body !== undefined ? JSON.stringify(options.body) : undefined,
  });

  const text = await res.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }

  if (!res.ok) {
    const message = (data && (data.error || data.message)) || `Request failed (${res.status})`;
    const err = new Error(message);
    err.status = res.status;
    throw err;
  }

  return data;
}

export async function fetchKPIs() {
  return request('/api/kpis');
}

export async function fetchShipments({ status, reasonCode, brand, search, limit, offset }) {
  const params = new URLSearchParams();
  if (status) params.set('status', status);
  if (reasonCode) params.set('reason_code', reasonCode);
  if (brand) params.set('brand', brand);
  if (search) params.set('search', search);
  params.set('limit', String(limit));
  params.set('offset', String(offset));

  const data = await request(`/api/shipments?${params.toString()}`);
  const rows = Array.isArray(data?.shipments) ? data.shipments : [];
  return rows.map(normalizeShipment).filter(Boolean);
}

export async function fetchShipmentDetail(awb) {
  const data = await request(`/api/shipments/${encodeURIComponent(awb)}`);
  return {
    shipment: normalizeShipment(data?.shipment),
    conversation: normalizeConversation(data?.conversation),
    messages: (Array.isArray(data?.messages) ? data.messages : []).map(normalizeMessage).filter(Boolean),
    timeline: (Array.isArray(data?.timeline) ? data.timeline : []).map(normalizeTimelineEvent).filter(Boolean),
  };
}

export async function fetchBrands() {
  const data = await request('/api/brands');
  const rows = Array.isArray(data?.brands) ? data.brands : [];
  return rows
    .map((b) => String(pick(b, 'brand', 'Brand') ?? ''))
    .filter(Boolean);
}

export async function startSimulation(awb) {
  const data = await request(`/api/shipments/${encodeURIComponent(awb)}/simulate`, { method: 'POST' });
  return {
    conversation: normalizeConversation(data?.conversation),
    messages: (Array.isArray(data?.messages) ? data.messages : []).map(normalizeMessage).filter(Boolean),
  };
}

export async function sendCustomerMessage(convId, text) {
  const data = await request(`/api/conversations/${encodeURIComponent(convId)}/messages`, {
    method: 'POST',
    body: { text },
  });
  return {
    conversation: normalizeConversation(data?.conversation),
    messages: (Array.isArray(data?.messages) ? data.messages : []).map(normalizeMessage).filter(Boolean),
    executedAction: data?.executed_action || '',
  };
}

export async function sendOpsMessage(convId, text) {
  const data = await request(`/api/conversations/${encodeURIComponent(convId)}/ops-messages`, {
    method: 'POST',
    body: { text },
  });
  return normalizeMessage(data?.message);
}

export async function toggleTakeover(awb, enabled) {
  return request(`/api/shipments/${encodeURIComponent(awb)}/takeover`, {
    method: 'POST',
    body: { enabled },
  });
}

export async function triggerNoReply(awb) {
  const data = await request(`/api/shipments/${encodeURIComponent(awb)}/no-reply-timeout`, {
    method: 'POST',
  });
  return {
    outcome: data?.outcome || '',
    message: normalizeMessage(data?.message),
  };
}

export async function resetSimulation(awb) {
  return request(`/api/shipments/${encodeURIComponent(awb)}/reset`, { method: 'POST' });
}

export async function createDemoNDR(payload) {
  return request('/api/sandbox/ndr', { method: 'POST', body: payload });
}

export function openEventStream(url, { onConnected, onMessage, onError } = {}) {
  const es = new EventSource(url);

  es.addEventListener('connected', () => {
    if (onConnected) onConnected();
  });

  es.onmessage = (event) => {
    if (!onMessage) return;
    let parsed = null;
    try {
      parsed = JSON.parse(event.data);
    } catch {
      parsed = { raw: event.data };
    }
    onMessage(parsed);
  };

  es.onerror = () => {
    if (onError) onError();
  };

  return () => es.close();
}
