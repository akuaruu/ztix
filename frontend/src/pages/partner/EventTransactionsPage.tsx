import { PartnerTransactions } from "../../components/transactions/PartnerTransactions";
import { usePartnerEvent } from "./EventLayout";

/** Tab Transaksi untuk satu event. */
export function EventTransactionsPage() {
  const { event } = usePartnerEvent();
  return <PartnerTransactions eventId={event.id} />;
}
