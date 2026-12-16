package notification

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"mime"
	"mime/quotedprintable"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ztix/internal/domain"
)

// fakeSMTP adalah server SMTP minimal tanpa TLS untuk test. rcptCode dipakai
// untuk mensimulasikan penolakan alamat tujuan.
type fakeSMTP struct {
	ln       net.Listener
	starttls bool
	rcptCode int
	mu       sync.Mutex
	data     string
	from     string
	rcpt     string
}

func newFakeSMTP(t *testing.T) *fakeSMTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSMTP{ln: ln, rcptCode: 250}
	t.Cleanup(func() { ln.Close() })
	go s.serve()
	return s
}

func (s *fakeSMTP) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *fakeSMTP) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeSMTP) handle(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	say("220 fake ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "EHLO"):
			if s.starttls {
				say("250-fake")
				say("250 STARTTLS")
			} else {
				say("250 fake")
			}
		case strings.HasPrefix(cmd, "MAIL FROM:"):
			s.mu.Lock()
			s.from = strings.TrimSpace(line[len("MAIL FROM:"):])
			s.mu.Unlock()
			say("250 ok")
		case strings.HasPrefix(cmd, "RCPT TO:"):
			s.mu.Lock()
			s.rcpt = strings.TrimSpace(line[len("RCPT TO:"):])
			code := s.rcptCode
			s.mu.Unlock()
			if code != 250 {
				say(strconv.Itoa(code) + " 5.1.1 " + strings.TrimSpace(line[len("RCPT TO:"):]) + " mailbox tidak ada")
				continue
			}
			say("250 ok")
		case cmd == "DATA":
			say("354 lanjut")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.mu.Lock()
			s.data = b.String()
			s.mu.Unlock()
			say("250 diterima")
		case cmd == "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func testSender(t *testing.T, port int, allowPlain bool) *SMTPSender {
	t.Helper()
	s, err := NewSMTPSender(SMTPConfig{Host: "127.0.0.1", Port: port, From: "ZTix <tiket@ztix.test>",
		AllowPlain: allowPlain, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	s.now = func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC) }
	return s
}

// FR-13: e-ticket terkirim sebagai email UTF-8 dengan header yang benar.
func TestSMTPSenderDeliversTicketEmail(t *testing.T) {
	srv := newFakeSMTP(t)
	sender := testSender(t, srv.port(), true)
	o := domain.Order{Code: "ZTX-20261214-ABC123", BuyerName: "Sari Rahayu", BuyerEmail: "sari@contoh.id"}
	tickets := []domain.Ticket{{ZoneName: "Tribun A", SeatLabel: "A5"}, {ZoneName: "Festival"}}
	body := TicketMessage(o, tickets, "https://ztix.test/tickets")

	if err := sender.Send(context.Background(), o.BuyerEmail, "E-ticket ZTix "+o.Code+" · Konser", body); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	data, from, rcpt := srv.data, srv.from, srv.rcpt
	srv.mu.Unlock()
	if from != "<tiket@ztix.test>" || rcpt != "<sari@contoh.id>" {
		t.Fatalf("envelope salah: from=%q rcpt=%q", from, rcpt)
	}
	head, raw, ok := strings.Cut(data, "\r\n\r\n")
	if !ok {
		t.Fatalf("pesan tanpa pemisah header:\n%s", data)
	}
	for _, want := range []string{"To: <sari@contoh.id>", "Content-Type: text/plain; charset=UTF-8",
		"Content-Transfer-Encoding: quoted-printable", "MIME-Version: 1.0", "Message-ID: <"} {
		if !strings.Contains(head, want) {
			t.Fatalf("header %q tidak ada:\n%s", want, head)
		}
	}
	var subject string
	for l := range strings.SplitSeq(head, "\r\n") {
		if v, ok := strings.CutPrefix(l, "Subject: "); ok {
			subject, _ = new(mime.WordDecoder).DecodeHeader(v)
		}
	}
	if subject != "E-ticket ZTix ZTX-20261214-ABC123 · Konser" {
		t.Fatalf("subjek %q", subject)
	}
	decoded, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader(raw)))
	if err != nil {
		t.Fatal(err)
	}
	text := string(decoded)
	for _, want := range []string{"Halo Sari Rahayu", "Tribun A, kursi A5", "- Festival", "https://ztix.test/tickets"} {
		if !strings.Contains(text, want) {
			t.Fatalf("isi email tidak memuat %q:\n%s", want, text)
		}
	}
}

func TestSMTPSenderRefusesUnsafeInput(t *testing.T) {
	srv := newFakeSMTP(t)
	ctx := context.Background()

	// Server tanpa STARTTLS: tanpa AllowPlain email tidak dikirim polos.
	if err := testSender(t, srv.port(), false).Send(ctx, "a@contoh.id", "x", "y"); err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("koneksi tanpa enkripsi harus ditolak, dapat %v", err)
	}

	sender := testSender(t, srv.port(), true)
	for _, to := range []string{"bukan-email", "a@contoh.id\r\nBcc: korban@contoh.id", ""} {
		if err := sender.Send(ctx, to, "x", "y"); err == nil {
			t.Fatalf("alamat %q harus ditolak", to)
		}
	}
	// Subjek berisi CR/LF tidak boleh menyisipkan header baru.
	if err := sender.Send(ctx, "a@contoh.id", "Halo\r\nBcc: korban@contoh.id", "isi"); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	data := srv.data
	srv.mu.Unlock()
	if strings.Contains(data, "\r\nBcc:") {
		t.Fatalf("header Bcc tersisip:\n%s", data)
	}

	// Penolakan server tidak membawa alamat penerima ke pesan galat (log).
	srv.mu.Lock()
	srv.rcptCode = 550
	srv.mu.Unlock()
	err := sender.Send(ctx, "rahasia@contoh.id", "x", "y")
	if err == nil || strings.Contains(err.Error(), "rahasia") || !strings.Contains(err.Error(), "550") {
		t.Fatalf("galat harus menyebut kode tanpa alamat, dapat %v", err)
	}

	if _, err := NewSMTPSender(SMTPConfig{Host: "smtp.contoh.id", Port: 587, From: "bukan alamat"}); err == nil {
		t.Fatal("alamat pengirim tidak valid harus ditolak")
	}
	if _, err := NewSMTPSender(SMTPConfig{Host: "smtp.contoh.id", Port: 587, From: "a@contoh.id", Username: "u"}); err == nil {
		t.Fatal("username tanpa password harus ditolak")
	}
}

type recordSender struct {
	to  []string
	err error
}

func (r *recordSender) Send(_ context.Context, to, _, _ string) error {
	r.to = append(r.to, to)
	return r.err
}

func (r *recordSender) SendNotice(_ context.Context, to string, _ TicketNotice) error {
	r.to = append(r.to, to)
	return r.err
}

// Kegagalan email tidak mencegah WhatsApp dicoba, dan kanal tanpa alamat dilewati.
func TestSendTicketsTriesBothChannels(t *testing.T) {
	email := &recordSender{err: io.ErrUnexpectedEOF}
	wa := &recordSender{}
	s := NewService(email, wa, slog.New(slog.NewTextHandler(io.Discard, nil)), "https://ztix.test/tickets")
	o := domain.Order{Code: "ZTX-1", BuyerEmail: "a@contoh.id", BuyerPhone: "0812"}
	if err := s.SendTickets(context.Background(), o, nil); err == nil || !strings.Contains(err.Error(), "email") {
		t.Fatalf("galat email harus dikembalikan, dapat %v", err)
	}
	if len(email.to) != 1 || len(wa.to) != 1 {
		t.Fatalf("kedua kanal harus dicoba: email %v wa %v", email.to, wa.to)
	}
	o.BuyerPhone = ""
	if err := NewService(&recordSender{}, wa, slog.Default(), "").SendTickets(context.Background(), o, nil); err != nil || len(wa.to) != 1 {
		t.Fatalf("WhatsApp tanpa nomor harus dilewati: %v %v", err, wa.to)
	}
}
