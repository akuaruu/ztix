import { Outlet } from "react-router-dom";
import { PageHeader } from "../../components/ui/States";
import { TabNav } from "../../components/ui/TabNav";

/** Kerangka admin platform (UC-05, T1). Setiap antrean kerja punya URL sendiri. */
export function AdminLayout() {
  return (
    <main className="page page--wide">
      <PageHeader title="Admin" description="Antrean kerja admin platform ZTix." />
      <TabNav
        label="Antrean admin"
        tabs={[
          { to: "/admin", label: "Verifikasi penyelenggara", end: true },
          { to: "/admin/events", label: "Review event" },
          { to: "/admin/refunds", label: "Order perlu refund" },
        ]}
      />
      <Outlet />
    </main>
  );
}
