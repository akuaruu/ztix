import { useSearchParams } from "react-router-dom";
import { STATUS_FILTERS, type StatusFilterKey } from "./statusFilter";

/**
 * Filter status disimpan di query string (?status=pending), sehingga tautan bisa
 * dibagikan dan tombol kembali browser mengembalikan filter sebelumnya.
 * "Perlu Refund" hanya muncul bila ada isinya.
 */
export function StatusFilterBar({ active, counts }: { active: StatusFilterKey; counts: Record<StatusFilterKey, number> }) {
  const [params, setParams] = useSearchParams();

  const select = (key: StatusFilterKey) => {
    const next = new URLSearchParams(params);
    if (key === "all") next.delete("status");
    else next.set("status", key);
    next.delete("page"); // jumlah halaman berubah, kembali ke halaman pertama
    setParams(next, { replace: true });
  };

  return (
    <div className="chips status-filter" role="group" aria-label="Saring menurut status">
      {STATUS_FILTERS.filter((f) => f.key !== "refund" || counts.refund > 0 || active === "refund").map((f) => (
        <button
          key={f.key}
          type="button"
          className="chip"
          aria-pressed={active === f.key}
          onClick={() => select(f.key)}
        >
          {f.label}
          <span className="chip__count">{counts[f.key]}</span>
        </button>
      ))}
    </div>
  );
}
