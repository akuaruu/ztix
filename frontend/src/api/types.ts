// Tipe ini mengikuti DTO JSON dari backend (internal/httpapi). Ubah keduanya bersamaan.
 
export type Role = "BUYER" | "ORGANIZER" | "ADMIN" | "CHECKIN_STAFF";
export type ZoneType = "SEATED" | "STANDING";
export type SeatClass = "REGULAR" | "VIP";
export type SeatStatus = "AVAILABLE" | "HELD" | "SOLD" | "BLOCKED";
export type OrderStatus =
  | "AWAITING_PAYMENT"
  | "PAID"
  | "EXPIRED"
  | "FAILED"
  | "CANCELLED"
  | "NEEDS_REFUND"
  | "REFUNDED";
export type PaymentMethod = "QRIS" | "BCA_VA" | "BNI_VA" | "BRI_VA" | "MANDIRI_VA" | "SHOPEEPAY";
 
export interface User {
  id: string;
  name: string;
  email: string;
  phone?: string;
  role: Role;
  verified: boolean;
}
 
export interface SessionResponse {
  user: User;
  csrfToken: string;
}
 
export interface EventSummary {
  id: string;
  title: string;
  venueName: string;
  /** Alamat denah venue di origin sendiri (GET /api/events/{id}/venue-map?v=...). Tidak ada bila belum diunggah. */
  venueMapUrl?: string;
  startAt: string;
  salesStart: string;
  salesEnd: string;
  maxTicketsPerOrder: number;
  holdMinutes: number;
  /** Harga tiket termurah tanpa biaya layanan; null bila event belum punya zona. */
  minPrice?: number | null;
  /** Alamat banner di origin sendiri (GET /api/events/{id}/banner?v=...). Tidak ada bila belum diunggah. */
  imageUrl?: string;
  /** Opsional, belum dikirim backend. UI tetap jalan tanpa field ini. */
  category?: string;
  description?: string;
  organizerName?: string;
  organizerInstagram?: string;
  terms?: string;
  endAt?: string;
}
 
/** Sisi grid zona kursi tempat panggung digambar. */
export type StagePosition = "TOP" | "BOTTOM" | "LEFT" | "RIGHT" | "NONE";

/** Panggung di dalam grid (sel S), sudah digabung backend menjadi persegi. Indeks dari 0. */
export interface StageArea {
  row: number;
  col: number;
  rows: number;
  cols: number;
}

export interface Zone {
  id: string;
  name: string;
  type: ZoneType;
  rows?: number;
  columns?: number;
  priceRegular?: number;
  priceVip?: number;
  /** Hanya untuk zona kursi. */
  stagePosition?: StagePosition;
  /** Hanya untuk zona kursi yang punya panggung di dalam grid. */
  stageAreas?: StageArea[];
  price?: number;
  remainingQuota?: number;
}
 
export interface Seat {
  id: string;
  rowLabel: string;
  number: number;
  gridRow: number;
  gridCol: number;
  class: SeatClass;
  status: SeatStatus;
}
 
export interface Selection {
  seatIds?: string[];
  quantity?: number;
}
 
export interface Order {
  id: string;
  code: string;
  status: OrderStatus;
  zoneId: string;
  zoneType: ZoneType;
  quantity: number;
  subtotal: number;
  serviceFee: number;
  total: number;
  holdExpiresAt: string;
  serverTime: string;
}
 
export interface Contact {
  name: string;
  email: string;
  phone: string;
}
 
export interface PaymentInstruction {
  method: PaymentMethod;
  vaNumber?: string;
  bank?: string;
  qrString?: string;
  qrImageUrl?: string;
  paymentUrl?: string;
  amount: number;
  expiresAt: string;
}
 
export interface Ticket {
  id: string;
  eventId: string;
  zoneName: string;
  seatLabel: string;
  qrToken: string;
  status: "ACTIVE" | "USED" | "CANCELLED";
  issuedAt: string;
  checkedInAt: string | null;
}
 
export interface CheckInResult {
  valid: boolean;
  reason?: "NOT_FOUND" | "ALREADY_USED" | "WRONG_EVENT";
  zoneName?: string;
  seatLabel?: string;
  checkedInAt?: string;
}
 
export interface ApiErrorBody {
  error: string;
  message: string;
  unavailableSeats?: string[];
}
 
// ---------- Penyelenggara (FR-03, FR-04, FR-05, FR-15) ----------
 
export type EventStatus = "DRAFT" | "PENDING_REVIEW" | "PUBLISHED" | "FINISHED";
 
export interface OrganizerEvent extends EventSummary {
  status: EventStatus;
  layoutLocked: boolean;
  /** Kapasitas izin venue; null untuk event lama yang dibuat sebelum kolom ini ada. */
  venueCapacity: number | null;
  /** Kursi ditambah kuota berdiri semua zona. Hanya dikirim di detail event. */
  capacityUsed?: number;
}
 
export interface OrganizerZone {
  id: string;
  name: string;
  type: ZoneType;
  rows: number;
  columns: number;
  priceRegular: number;
  priceVip: number;
  price: number;
  capacity: number;
  heldCount: number;
  soldCount: number;
  stagePosition: StagePosition;
  /** Selalu array; kosong untuk zona berdiri atau zona tanpa sel S. */
  stageAreas: StageArea[];
}
 
/** Denah diunggah terpisah lewat PUT /api/organizer/events/{id}/venue-map. */
export interface EventInput {
  title: string;
  venueName: string;
  startAt: string;
  salesStart: string;
  salesEnd: string;
  maxTicketsPerOrder: number;
  holdMinutes: number;
  /** Kapasitas izin venue, wajib 1–1.000.000 orang. */
  venueCapacity: number;
}

/** Satu string = satu baris grid. R Reguler, V VIP, . lorong, X kursi diblokir, S panggung. */
export interface LayoutInput {
  cells: string[];
  rowLabels?: string[];
}
 
export interface SeatedZoneInput {
  name: string;
  priceRegular: number;
  priceVip: number;
  layout?: LayoutInput;
  /** Bawaan TOP. */
  stagePosition?: StagePosition;
  templateId?: string;
  saveAsTemplate?: string;
}
 
export interface StandingZoneInput {
  name: string;
  capacity: number;
  price: number;
}
 
export interface TemplateSummary {
  id: string;
  name: string;
  rows: number;
  columns: number;
  createdAt: string;
}
 
export interface ZoneStats {
  zoneId: string;
  zoneName: string;
  type: ZoneType;
  sold: number;
  held: number;
  capacity: number;
  revenue: number;
}

/**
 * Jenis ekspor CSV (FR-16): GET /api/organizer/events/{id}/export/tickets.csv
 * (data pembeli per tiket, tanpa nomor WhatsApp) dan .../export/sales.csv
 * (penjualan per zona). Jawabannya text/csv ber-BOM, bukan JSON.
 */
export type ExportKind = "tickets" | "sales";

// ---------- Admin (FR-02, T1) ----------
 
export interface AdminOrganizer {
  id: string;
  name: string;
  email: string;
  phone: string;
  organizationName: string;
  verified: boolean;
  createdAt: string;
}
 
export interface AdminEvent {
  id: string;
  title: string;
  venueName: string;
  organizerName: string;
  startAt: string;
  salesStart: string;
  salesEnd: string;
  status: EventStatus;
  zoneCount: number;
}
 
// ---------- Transaksi, petugas, dan monitoring check-in ----------
// Sama dengan skema OrderSummary, PartnerOrder, StaffMember, CheckInMonitor,
// dan StaffEvent di docs/api/openapi.yaml.

/** Ringkasan satu order untuk daftar transaksi (pembeli dan Event Partner). */
export interface OrderSummary {
  id: string;
  code: string;
  status: OrderStatus;
  eventId: string;
  eventTitle: string;
  eventStartAt: string;
  zoneName: string;
  zoneType: ZoneType;
  quantity: number;
  /** Label kursi, misalnya ["A5", "A6"]. Kosong untuk zona berdiri. */
  seatLabels: string[];
  subtotal: number;
  serviceFee: number;
  total: number;
  /** Metode dari pembayaran terakhir, null bila pembeli belum memilih. */
  method: PaymentMethod | null;
  createdAt: string;
  holdExpiresAt: string;
  paidAt: string | null;
  updatedAt: string;
}

/** Event Partner hanya melihat order untuk event miliknya. */
export interface PartnerOrder extends OrderSummary {
  buyerName: string;
  buyerEmail: string;
}

/** Parameter halaman untuk daftar order. status kosong berarti semua status. */
export interface OrderPageQuery {
  page?: number;
  pageSize?: number;
  status?: OrderStatus[];
}

/**
 * Satu halaman order (skema OrderList). serverTime dipakai untuk hitung mundur
 * agar tidak bergantung jam perangkat (FR-08). counts menghitung order per
 * status tanpa filter status, jadi status tanpa order tidak muncul.
 */
export interface OrderListResponse<T extends OrderSummary = OrderSummary> {
  serverTime: string;
  orders: T[];
  page: number;
  pageSize: number;
  total: number;
  totalPages: number;
  counts: Partial<Record<OrderStatus, number>>;
}

/** Skema PartnerOrderList: summary dihitung dari order lunas, tidak terpengaruh filter status dan pencarian. */
export interface PartnerOrderListResponse extends OrderListResponse<PartnerOrder> {
  summary: { revenue: number; ticketsSold: number };
}

export interface StaffMember {
  id: string;
  name: string;
  email: string;
  assignedAt: string;
  /** Jumlah pindaian di event ini, termasuk yang ditolak. */
  scanCount: number;
  lastScanAt: string | null;
}

/** Akun petugas dibuat oleh Event Partner dan hanya bisa memakai check-in. */
export interface StaffAccountInput {
  name: string;
  email: string;
  password: string;
}

export type CheckInOutcome = "VALID" | "ALREADY_USED" | "WRONG_EVENT" | "NOT_FOUND";

export interface CheckInLog {
  id: string;
  at: string;
  outcome: CheckInOutcome;
  staffName: string;
  zoneName?: string;
  seatLabel?: string;
  orderCode?: string;
}

export interface CheckInMonitor {
  serverTime: string;
  totalTickets: number;
  checkedIn: number;
  logs: CheckInLog[];
}

/** Event tempat petugas yang sedang login ditugaskan. */
export interface StaffEvent {
  id: string;
  title: string;
  venueName: string;
  startAt: string;
}

export type RefundStatus = "NEEDS_REFUND" | "REFUNDED";

export interface RefundOrder {
  id: string;
  code: string;
  status: RefundStatus;
  /** Nomor referensi refund dari dashboard Xendit, kosong bila belum direfund. */
  refundRef: string;
  refundedAt: string | null;
  eventTitle: string;
  zoneName: string;
  buyerName: string;
  buyerEmail: string;
  buyerPhone: string;
  total: number;
  gatewayRef: string;
  paidAt: string | null;
  updatedAt: string;
}
 