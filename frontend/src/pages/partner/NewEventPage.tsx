import { useState, type ChangeEvent, type FormEvent } from "react";
import { useNavigate } from "react-router-dom";
import { api } from "../../api/client";
import { PageHeader } from "../../components/ui/States";
import { errorText } from "../../lib/errors";

const toISO = (local: string) => new Date(local).toISOString();

/** Buat event baru sebagai Draft (FR-03, US-05, AC-06). */
export function NewEventPage() {
  const nav = useNavigate();
  const [f, setF] = useState({
    title: "", venueName: "", startAt: "", salesStart: "", salesEnd: "",
    maxTicketsPerOrder: 4, holdMinutes: 15, venueCapacity: 0,
  });
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      const ev = await api.organizer.createEvent({
        ...f, startAt: toISO(f.startAt), salesStart: toISO(f.salesStart), salesEnd: toISO(f.salesEnd),
      });
      nav(`/organizer/events/${ev.id}`);
    } catch (err) {
      setError(errorText(err, "Gagal membuat event."));
    } finally {
      setBusy(false);
    }
  };

  const set = (k: keyof typeof f) => (e: ChangeEvent<HTMLInputElement>) =>
    setF({ ...f, [k]: e.target.type === "number" ? Number(e.target.value) : e.target.value });

  return (
    <div className="partner-page partner-page--form">
      <PageHeader title="Buat event" description="Event baru tersimpan sebagai Draft dan belum tampil ke publik. Banner dan denah venue diunggah di halaman ringkasan event setelah draft tersimpan." />
      <form className="panel form" onSubmit={submit}>
        <label>Judul event<input required maxLength={150} value={f.title} onChange={set("title")} /></label>
        <label>Nama venue<input required maxLength={150} value={f.venueName} onChange={set("venueName")} /></label>
        <label>
          Kapasitas izin venue (orang)
          <input required type="number" min={1} max={1_000_000} value={f.venueCapacity || ""} onChange={set("venueCapacity")} aria-describedby="cap-hint" />
          <span id="cap-hint" className="muted">Sesuai izin keramaian atau ketentuan pengelola venue. Total kursi dan kuota zona berdiri tidak bisa melebihi angka ini.</span>
        </label>
        <label>Waktu mulai event<input required type="datetime-local" value={f.startAt} onChange={set("startAt")} /></label>
        <div className="form__row">
          <label>Penjualan dibuka<input required type="datetime-local" value={f.salesStart} onChange={set("salesStart")} /></label>
          <label>Penjualan ditutup<input required type="datetime-local" value={f.salesEnd} onChange={set("salesEnd")} /></label>
        </div>
        <div className="form__row">
          <label>Batas tiket per order (1–10)<input required type="number" min={1} max={10} value={f.maxTicketsPerOrder} onChange={set("maxTicketsPerOrder")} /></label>
          <label>Durasi tiket ditahan, menit (10–30)<input required type="number" min={10} max={30} value={f.holdMinutes} onChange={set("holdMinutes")} /></label>
        </div>
        {error && <p className="alert" role="alert">{error}</p>}
        <div className="form__actions">
          <button className="btn btn--primary" disabled={busy}>{busy ? "Menyimpan…" : "Simpan sebagai draft"}</button>
        </div>
      </form>
    </div>
  );
}
