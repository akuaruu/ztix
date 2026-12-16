import type { ComponentType, SVGProps } from "react";
import type { CheckInOutcome, EventStatus, OrderStatus } from "../../api/types";
import { eventStatusLabel, orderStatusLabel } from "../../lib/format";
import { AlertIcon, BanIcon, CheckIcon, ClockIcon, HourglassIcon, NotesIcon, XCircleIcon } from "../Icons";

type Tone = "ok" | "warn" | "danger" | "muted" | "info";
type Icon = ComponentType<SVGProps<SVGSVGElement>>;

/** Badge status selalu memakai ikon dan teks, bukan warna saja (PRD 10.1 butir 4). */
export function StatusBadge({ tone, icon: I, label }: { tone: Tone; icon: Icon; label: string }) {
  return (
    <span className={`status-badge status-badge--${tone}`}>
      <I width={14} height={14} />
      {label}
    </span>
  );
}

const orderTone: Record<OrderStatus, [Tone, Icon]> = {
  AWAITING_PAYMENT: ["warn", ClockIcon],
  PAID: ["ok", CheckIcon],
  EXPIRED: ["muted", HourglassIcon],
  FAILED: ["danger", XCircleIcon],
  CANCELLED: ["muted", BanIcon],
  NEEDS_REFUND: ["danger", AlertIcon],
  REFUNDED: ["muted", CheckIcon],
};

export function OrderStatusBadge({ status }: { status: OrderStatus }) {
  const [tone, icon] = orderTone[status] ?? ["muted", InfoFallback];
  return <StatusBadge tone={tone} icon={icon} label={orderStatusLabel[status] ?? status} />;
}

const eventTone: Record<EventStatus, [Tone, Icon]> = {
  DRAFT: ["muted", NotesIcon],
  PENDING_REVIEW: ["warn", ClockIcon],
  PUBLISHED: ["ok", CheckIcon],
  FINISHED: ["muted", HourglassIcon],
};

export function EventStatusBadge({ status }: { status: EventStatus }) {
  const [tone, icon] = eventTone[status] ?? ["muted", InfoFallback];
  return <StatusBadge tone={tone} icon={icon} label={eventStatusLabel[status] ?? status} />;
}

export const checkInOutcomeLabel: Record<CheckInOutcome, string> = {
  VALID: "Valid",
  ALREADY_USED: "Sudah dipakai",
  WRONG_EVENT: "Bukan event ini",
  NOT_FOUND: "Tidak ditemukan",
};

const outcomeTone: Record<CheckInOutcome, [Tone, Icon]> = {
  VALID: ["ok", CheckIcon],
  ALREADY_USED: ["warn", AlertIcon],
  WRONG_EVENT: ["danger", XCircleIcon],
  NOT_FOUND: ["danger", XCircleIcon],
};

export function CheckInOutcomeBadge({ outcome }: { outcome: CheckInOutcome }) {
  const [tone, icon] = outcomeTone[outcome];
  return <StatusBadge tone={tone} icon={icon} label={checkInOutcomeLabel[outcome]} />;
}

function InfoFallback(p: SVGProps<SVGSVGElement>) {
  return <NotesIcon {...p} />;
}
