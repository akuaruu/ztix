import type {
  AdminEvent,
  AdminOrganizer,
  ApiErrorBody,
  CheckInMonitor,
  CheckInResult,
  OrderListResponse,
  OrderPageQuery,
  PartnerOrderListResponse,
  StaffAccountInput,
  StaffEvent,
  StaffMember,
  Contact,
  EventInput,
  EventStatus,
  EventSummary,
  ExportKind,
  Order,
  OrganizerEvent,
  OrganizerZone,
  PaymentInstruction,
  PaymentMethod,
  RefundOrder,
  RefundStatus,
  Role,
  Seat,
  SeatedZoneInput,
  Selection,
  SessionResponse,
  StandingZoneInput,
  TemplateSummary,
  Ticket,
  Zone,
  ZoneStats,
} from "./types";

const enc = encodeURIComponent;

/** Menyusun ?page=&pageSize=&status=A,B&q=&eventId= dan melewatkan nilai kosong. */
function pageQuery(query: OrderPageQuery & { eventId?: string; q?: string }) {
  const p = new URLSearchParams();
  if (query.eventId) p.set("eventId", query.eventId);
  if (query.page && query.page > 1) p.set("page", String(query.page));
  if (query.pageSize) p.set("pageSize", String(query.pageSize));
  if (query.status && query.status.length > 0) p.set("status", query.status.join(","));
  const q = query.q?.trim();
  if (q) p.set("q", q);
  const qs = p.toString();
  return qs ? `?${qs}` : "";
}

export class ApiError extends Error {
  constructor(
    public status: number,
    public body: ApiErrorBody,
  ) {
    super(body.message);
  }
}

// Token CSRF disimpan di memori saja (bukan localStorage), lalu dikirim lewat
// header X-CSRF-Token pada setiap request yang mengubah data.
let csrfToken = "";
export const setCsrfToken = (t: string) => {
  csrfToken = t;
};

async function request<T>(method: string, path: string, body?: unknown, extra?: Record<string, string>): Promise<T> {
  const headers: Record<string, string> = { Accept: "application/json", ...extra };
  if (method !== "GET") {
    headers["Content-Type"] = "application/json";
    if (csrfToken) headers["X-CSRF-Token"] = csrfToken;
  }
  const res = await fetch(path, {
    method,
    headers,
    credentials: "same-origin",
    body: body === undefined ? (method === "GET" ? undefined : "{}") : JSON.stringify(body),
  });
  if (res.status === 204) return undefined as T;
  const data = await res.json().catch(() => ({ error: "BAD_RESPONSE", message: "respons tidak terbaca" }));
  if (!res.ok) throw new ApiError(res.status, data as ApiErrorBody);
  return data as T;
}

export const api = {
  // Auth (FR-01)
  session: () => request<SessionResponse>("GET", "/api/auth/session"),
  login: (email: string, password: string) =>
    request<SessionResponse>("POST", "/api/auth/login", { email, password }),
  register: (name: string, email: string, phone: string, password: string, role: Extract<Role, "BUYER" | "ORGANIZER"> = "BUYER") =>
    request<{ id: string }>("POST", "/api/auth/register", { name, email, phone, password, role }),
  logout: () => request<void>("POST", "/api/auth/logout"),

  // Katalog (FR-06, FR-07)
  events: () => request<EventSummary[]>("GET", "/api/events"),
  event: (id: string) => request<{ event: EventSummary; zones: Zone[] }>("GET", `/api/events/${encodeURIComponent(id)}`),
  seats: (zoneId: string) => request<Seat[]>("GET", `/api/zones/${encodeURIComponent(zoneId)}/seats`),

  // Pembelian (UC-07)
  /**
   * idempotencyKey dipakai ulang selama pilihan sama, sehingga klik ganda atau
   * percobaan ulang setelah koneksi putus tidak membuat order kedua.
   */
  createOrder: (zoneId: string, selection: Selection, idempotencyKey: string) =>
    request<Order>("POST", "/api/orders", { zoneId, selection }, { "Idempotency-Key": idempotencyKey }),
  order: (id: string) => request<Order>("GET", `/api/orders/${encodeURIComponent(id)}`),
  checkout: (id: string, contact: Contact, method: PaymentMethod) =>
    request<PaymentInstruction>("POST", `/api/orders/${encodeURIComponent(id)}/checkout`, { contact, method }),
  payment: (id: string) => request<PaymentInstruction>("GET", `/api/orders/${encodeURIComponent(id)}/payment`),
  cancel: (id: string) => request<void>("POST", `/api/orders/${encodeURIComponent(id)}/cancel`),
  myTickets: () => request<Ticket[]>("GET", "/api/me/tickets"),
  myOrders: (query: OrderPageQuery = {}) => request<OrderListResponse>("GET", `/api/me/orders${pageQuery(query)}`),

  // Check-in (UC-13)
  checkIn: (eventId: string, token: string) => request<CheckInResult>("POST", "/api/checkin", { eventId, token }),
  /** Event tayang tempat petugas yang login ditugaskan. */
  staffEvents: () => request<StaffEvent[]>("GET", "/api/checkin/events"),

  // Penyelenggara (FR-03, FR-04, FR-05, FR-15)
  organizer: {
    events: () => request<OrganizerEvent[]>("GET", "/api/organizer/events"),
    event: (id: string) => request<{ event: OrganizerEvent; zones: OrganizerZone[] }>("GET", `/api/organizer/events/${enc(id)}`),
    createEvent: (input: EventInput) => request<OrganizerEvent>("POST", "/api/organizer/events", input),
    addSeatedZone: (eventId: string, input: SeatedZoneInput) =>
      request<{ id: string; rows: number; columns: number }>("POST", `/api/organizer/events/${enc(eventId)}/zones/seated`, input),
    addStandingZone: (eventId: string, input: StandingZoneInput) =>
      request<{ id: string }>("POST", `/api/organizer/events/${enc(eventId)}/zones/standing`, input),
    submit: (eventId: string) => request<void>("POST", `/api/organizer/events/${enc(eventId)}/submit`),
    addStaff: (eventId: string, email: string) => request<void>("POST", `/api/organizer/events/${enc(eventId)}/staff`, { email }),
    stats: (eventId: string) => request<ZoneStats[]>("GET", `/api/organizer/events/${enc(eventId)}/stats`),
    templates: () => request<TemplateSummary[]>("GET", "/api/organizer/templates"),
    seats: (zoneId: string) => request<Seat[]>("GET", `/api/organizer/zones/${enc(zoneId)}/seats`),
    blockSeat: (zoneId: string, seatId: string, blocked: boolean) =>
      request<void>("POST", `/api/organizer/zones/${enc(zoneId)}/seats/${enc(seatId)}/block`, { blocked }),

    // Transaksi, petugas, dan monitoring check-in (US-08, FR-15).
    orders: (query: OrderPageQuery & { eventId?: string; q?: string } = {}) =>
      request<PartnerOrderListResponse>("GET", `/api/organizer/orders${pageQuery(query)}`),
    /** data: isi JPEG/PNG dalam base64 tanpa awalan data:. */
    setBanner: (eventId: string, data: string) =>
      request<{ imageUrl: string }>("PUT", `/api/organizer/events/${enc(eventId)}/banner`, { data }),
    deleteBanner: (eventId: string) => request<void>("DELETE", `/api/organizer/events/${enc(eventId)}/banner`),
    /** data: isi JPEG/PNG denah dalam base64 tanpa awalan data:. */
    setVenueMap: (eventId: string, data: string) =>
      request<{ imageUrl: string }>("PUT", `/api/organizer/events/${enc(eventId)}/venue-map`, { data }),
    deleteVenueMap: (eventId: string) => request<void>("DELETE", `/api/organizer/events/${enc(eventId)}/venue-map`),
    staff: (eventId: string) => request<StaffMember[]>("GET", `/api/organizer/events/${enc(eventId)}/staff`),
    createStaff: (eventId: string, input: StaffAccountInput) =>
      request<StaffMember>("POST", `/api/organizer/events/${enc(eventId)}/staff/accounts`, input),
    removeStaff: (eventId: string, userId: string) =>
      request<void>("DELETE", `/api/organizer/events/${enc(eventId)}/staff/${enc(userId)}`),
    checkins: (eventId: string) => request<CheckInMonitor>("GET", `/api/organizer/events/${enc(eventId)}/checkins`),
    /** Tautan unduhan CSV (FR-16). Dibuka lewat <a download>, cookie session ikut karena same-origin. */
    exportUrl: (eventId: string, kind: ExportKind) => `/api/organizer/events/${enc(eventId)}/export/${kind}.csv`,
  },

  // Admin (FR-02, T1)
  admin: {
    organizers: (verified = false) => request<AdminOrganizer[]>("GET", `/api/admin/organizers?verified=${verified}`),
    verifyOrganizer: (id: string) => request<void>("POST", `/api/admin/organizers/${enc(id)}/verify`),
    events: (status: EventStatus = "PENDING_REVIEW") => request<AdminEvent[]>("GET", `/api/admin/events?status=${status}`),
    reviewEvent: (id: string, approve: boolean) => request<void>("POST", `/api/admin/events/${enc(id)}/review`, { approve }),
    refundOrders: (status: RefundStatus = "NEEDS_REFUND") => request<RefundOrder[]>("GET", `/api/admin/orders?status=${status}`),
    /** Mencatat refund yang sudah diproses di dashboard Xendit. Tidak memindahkan uang. */
    markRefunded: (id: string, reference: string) =>
      request<void>("POST", `/api/admin/orders/${enc(id)}/refunded`, { reference }),
  },
};
