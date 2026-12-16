import { lazy, type ComponentType } from "react";
import { createBrowserRouter, Navigate, useSearchParams, type RouteObject } from "react-router-dom";
import { BuyerAuthPage, PartnerLoginPage, PartnerRegisterPage } from "../pages/auth/AuthPages";
import { EventPage } from "../pages/public/EventPage";
import { EventsPage } from "../pages/public/EventsPage";
import { HomePage } from "../pages/public/HomePage";
import { InfoPage } from "../pages/public/InfoPage";
import { RequireAuth, RequireRole } from "./guards";
import { NotFoundPage, RootLayout, RouteError, type RouteHandle } from "./RootLayout";

/**
 * Halaman publik dimuat langsung. Area per role (pembeli, Event Partner, admin,
 * petugas) dipecah menjadi bundel terpisah, sehingga pembeli tidak mengunduh
 * kode dashboard yang tidak bisa ia buka.
 */
function page<M, K extends keyof M>(load: () => Promise<M>, name: K) {
  return lazy(() => load().then((m) => ({ default: m[name] as ComponentType })));
}

const buyer = () => import("../pages/buyer/BuyerPages");
const partner = () => import("../pages/partner/PartnerPages");
const admin = () => import("../pages/admin/AdminPages");
const checkin = () => import("../pages/checkin/CheckInPages");

const CheckoutPage = page(buyer, "CheckoutPage");
const BuyerHubLayout = page(buyer, "BuyerHubLayout");
const MyTransactionsPage = page(buyer, "MyTransactionsPage");
const MyTicketsPage = page(buyer, "MyTicketsPage");
const ProfilePage = page(() => import("../pages/account/ProfilePage"), "ProfilePage");

const PartnerLayout = page(partner, "PartnerLayout");
const PartnerEventsPage = page(partner, "PartnerEventsPage");
const PartnerTransactionsPage = page(partner, "PartnerTransactionsPage");
const NewEventPage = page(partner, "NewEventPage");
const EventLayout = page(partner, "EventLayout");
const EventOverviewPage = page(partner, "EventOverviewPage");
const EventTransactionsPage = page(partner, "EventTransactionsPage");
const EventStaffPage = page(partner, "EventStaffPage");
const EventCheckInsPage = page(partner, "EventCheckInsPage");

const AdminLayout = page(admin, "AdminLayout");
const AdminOrganizersPage = page(admin, "AdminOrganizersPage");
const AdminEventsPage = page(admin, "AdminEventsPage");
const AdminRefundsPage = page(admin, "AdminRefundsPage");

const StaffLayout = page(checkin, "StaffLayout");
const StaffLoginPage = page(checkin, "StaffLoginPage");
const ScannerPage = page(checkin, "ScannerPage");

/** /login?role=organizer&mode=register dari versi lama diarahkan ke halaman baru. */
function LegacyLoginRedirect() {
  const [params] = useSearchParams();
  const isPartner = params.get("role") === "organizer";
  const isRegister = params.get("mode") === "register";
  const to = isPartner
    ? isRegister ? "/partner/register" : "/partner/login"
    : isRegister ? "/auth?o=register" : "/auth?o=login";
  return <Navigate to={to} replace />;
}

const bare: RouteHandle = { chrome: "bare" };
const focus: RouteHandle = { chrome: "focus" };

export const routes: RouteObject[] = [
  {
    element: <RootLayout />,
    errorElement: <RouteError />,
    children: [
      // ---------- Publik ----------
      { index: true, element: <HomePage /> },
      { path: "events", element: <EventsPage /> },
      { path: "events/:id", element: <EventPage /> },
      { path: "tentang", element: <InfoPage slug="tentang" /> },
      { path: "syarat-ketentuan", element: <InfoPage slug="syarat-ketentuan" /> },
      { path: "kebijakan-privasi", element: <InfoPage slug="kebijakan-privasi" /> },
      { path: "pengembalian-dana", element: <InfoPage slug="pengembalian-dana" /> },

      // ---------- Autentikasi ----------
      { path: "auth", element: <BuyerAuthPage />, handle: bare },
      { path: "partner/login", element: <PartnerLoginPage />, handle: bare },
      { path: "partner/register", element: <PartnerRegisterPage />, handle: bare },
      { path: "login", element: <LegacyLoginRedirect /> },

      // ---------- Pembeli ----------
      { path: "orders/:id", element: <RequireRole role="BUYER"><CheckoutPage /></RequireRole>, handle: focus },
      {
        element: <RequireRole role="BUYER"><BuyerHubLayout /></RequireRole>,
        children: [
          { path: "transactions", element: <MyTransactionsPage /> },
          { path: "tickets", element: <MyTicketsPage /> },
        ],
      },
      { path: "profile", element: <RequireAuth><ProfilePage /></RequireAuth> },

      // ---------- Event Partner ----------
      {
        path: "organizer",
        element: <RequireRole role="ORGANIZER"><PartnerLayout /></RequireRole>,
        handle: focus,
        children: [
          { index: true, element: <PartnerEventsPage /> },
          { path: "transactions", element: <PartnerTransactionsPage /> },
          { path: "events/new", element: <NewEventPage /> },
          {
            path: "events/:id",
            element: <EventLayout />,
            children: [
              { index: true, element: <EventOverviewPage /> },
              { path: "transactions", element: <EventTransactionsPage /> },
              { path: "staff", element: <EventStaffPage /> },
              { path: "checkins", element: <EventCheckInsPage /> },
            ],
          },
        ],
      },

      // ---------- Admin platform ----------
      {
        path: "admin",
        element: <RequireRole role="ADMIN"><AdminLayout /></RequireRole>,
        handle: focus,
        children: [
          { index: true, element: <AdminOrganizersPage /> },
          { path: "events", element: <AdminEventsPage /> },
          { path: "refunds", element: <AdminRefundsPage /> },
        ],
      },

      // ---------- Petugas check-in ----------
      {
        path: "checkin",
        element: <StaffLayout />,
        handle: bare,
        children: [
          { index: true, element: <RequireRole role="CHECKIN_STAFF"><ScannerPage /></RequireRole> },
          { path: "login", element: <StaffLoginPage /> },
        ],
      },

      { path: "*", element: <NotFoundPage /> },
    ],
  },
];

export const router = createBrowserRouter(routes);
