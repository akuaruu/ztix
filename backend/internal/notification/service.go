// Package notification = NotificationService (SEQ-31).
// Email dikirim lewat SMTPSender bila SMTP_* diisi, dan WhatsApp lewat
// WhatsAppSender (WhatsApp Cloud API) bila WHATSAPP_* diisi. Tanpa konfigurasi,
// keduanya memakai LogSender. Sender baru bisa dipasang tanpa mengubah
// OrderService.
package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"ztix/internal/domain"
)

// Sender mengirim pesan teks bebas, dipakai untuk email.
type Sender interface {
	Send(ctx context.Context, to, subject, body string) error
}

// TicketNotice adalah isi e-ticket dalam potongan terpisah, untuk kanal yang
// memakai template berparameter seperti WhatsApp.
type TicketNotice struct {
	Name      string
	OrderCode string
	Tickets   string // daftar tiket dalam satu baris
	URL       string // halaman Tiket Saya
}

// NoticeSender mengirim e-ticket lewat template, dipakai untuk WhatsApp.
type NoticeSender interface {
	SendNotice(ctx context.Context, to string, n TicketNotice) error
}

type Service struct {
	email      Sender
	whatsapp   NoticeSender
	log        *slog.Logger
	ticketsURL string
}

// NewService: ticketsURL adalah alamat halaman Tiket Saya, misalnya
// https://ztix.id/tickets, yang ditulis di isi pesan.
func NewService(email Sender, whatsapp NoticeSender, log *slog.Logger, ticketsURL string) *Service {
	return &Service{email: email, whatsapp: whatsapp, log: log, ticketsURL: ticketsURL}
}

// SendTickets = FR-13. Pesan berisi daftar tiket dan tautan ke halaman Tiket
// Saya. QR sengaja tidak ikut dikirim: QR hanya tampil setelah pembeli login,
// sehingga email yang diteruskan atau bocor tidak bisa dipakai masuk venue.
// Email dan WhatsApp dicoba keduanya; kegagalan satu kanal tidak menghentikan
// kanal lain.
func (s *Service) SendTickets(ctx context.Context, o domain.Order, tickets []domain.Ticket) error {
	body := TicketMessage(o, tickets, s.ticketsURL)
	var errs []error
	if o.BuyerEmail != "" {
		if err := s.email.Send(ctx, o.BuyerEmail, "E-ticket ZTix "+o.Code, body); err != nil {
			errs = append(errs, fmt.Errorf("email: %w", err))
		}
	}
	if o.BuyerPhone != "" {
		if err := s.whatsapp.SendNotice(ctx, o.BuyerPhone, Notice(o, tickets, s.ticketsURL)); err != nil {
			errs = append(errs, fmt.Errorf("whatsapp: %w", err))
		}
	}
	return errors.Join(errs...)
}

// Notice menyusun parameter template WhatsApp. Seperti email, QR tidak ikut.
func Notice(o domain.Order, tickets []domain.Ticket, ticketsURL string) TicketNotice {
	name := strings.TrimSpace(o.BuyerName)
	if name == "" {
		name = "Pembeli"
	}
	labels := make([]string, 0, len(tickets))
	for _, t := range tickets {
		label := t.ZoneName
		if t.SeatLabel != "" {
			label += " kursi " + t.SeatLabel
		}
		labels = append(labels, label)
	}
	list := strings.Join(labels, ", ")
	if list == "" {
		list = "lihat di halaman Tiket Saya"
	}
	return TicketNotice{Name: name, OrderCode: o.Code, Tickets: list, URL: ticketsURL}
}

// TicketMessage menyusun isi pesan e-ticket dalam teks biasa.
func TicketMessage(o domain.Order, tickets []domain.Ticket, ticketsURL string) string {
	var b strings.Builder
	name := strings.TrimSpace(o.BuyerName)
	if name == "" {
		name = "Pembeli"
	}
	fmt.Fprintf(&b, "Halo %s,\n\nPembayaran order %s sudah diterima. Tiket kamu:\n", name, o.Code)
	for _, t := range tickets {
		label := t.ZoneName
		if t.SeatLabel != "" {
			label += ", kursi " + t.SeatLabel
		}
		fmt.Fprintf(&b, "- %s\n", label)
	}
	b.WriteString("\nQR tiket ada di halaman Tiket Saya")
	if ticketsURL != "" {
		b.WriteString(": " + ticketsURL)
	}
	b.WriteString("\nTunjukkan QR itu ke petugas di pintu masuk. Jangan bagikan QR ke siapa pun, karena setiap QR hanya bisa dipakai sekali.\n\nZTix")
	return b.String()
}

// LogSender dipakai saat development.
type LogSender struct {
	Channel string
	Log     *slog.Logger
}

func (l LogSender) Send(_ context.Context, to, subject, _ string) error {
	// Alamat tujuan sengaja tidak dicatat lengkap (data pribadi).
	l.Log.Info("notifikasi (dev)", "channel", l.Channel, "to", mask(to), "subject", subject)
	return nil
}

func (l LogSender) SendNotice(_ context.Context, to string, n TicketNotice) error {
	l.Log.Info("notifikasi (dev)", "channel", l.Channel, "to", mask(to), "order", n.OrderCode)
	return nil
}

func mask(s string) string {
	if len(s) <= 4 {
		return "****"
	}
	return s[:2] + strings.Repeat("*", len(s)-4) + s[len(s)-2:]
}
