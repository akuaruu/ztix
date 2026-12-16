import { Link, Outlet } from "react-router-dom";
import { PageHeader } from "../../components/ui/States";
import { TabNav } from "../../components/ui/TabNav";

/** Kerangka "Transaksi & Tiketku": dua tab berbasis route, /tickets dan /transactions. */
export function BuyerHubLayout() {
  return (
    <main className="page page--wide buyer-hub">
      <PageHeader
        title="Transaksi & Tiketku"
        description="Pantau status pembayaran dan simpan e-ticket di satu tempat."
        actions={<Link to="/profile" className="btn btn--outline btn--sm">Pengaturan Akun</Link>}
      />
      <TabNav
        label="Tiket dan transaksi"
        tabs={[
          { to: "/transactions", label: "Transaksi" },
          { to: "/tickets", label: "Tiket" },
        ]}
      />
      <Outlet />
    </main>
  );
}
