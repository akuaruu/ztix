package notification

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// SMTPConfig untuk pengirim email e-ticket (FR-13). Port 465 memakai TLS sejak
// awal (implicit TLS), port lain wajib STARTTLS. Koneksi tanpa enkripsi hanya
// diizinkan bila AllowPlain true, yaitu untuk Mailpit di localhost saat development.
type SMTPConfig struct {
	Host       string
	Port       int
	Username   string
	Password   string
	From       string // misalnya "ZTix <tiket@contoh.id>"
	AllowPlain bool
	Timeout    time.Duration // bawaan 20 detik
}

// SMTPSender mengirim email teks biasa lewat server SMTP. Tidak ada dependency
// di luar standard library.
type SMTPSender struct {
	cfg  SMTPConfig
	from *mail.Address
	now  func() time.Time
}

func NewSMTPSender(cfg SMTPConfig) (*SMTPSender, error) {
	if cfg.Host == "" || cfg.Port < 1 || cfg.Port > 65535 {
		return nil, errors.New("SMTP: host dan port wajib diisi")
	}
	from, err := mail.ParseAddress(cfg.From)
	if err != nil {
		return nil, errors.New("SMTP: alamat pengirim tidak valid")
	}
	if (cfg.Username == "") != (cfg.Password == "") {
		return nil, errors.New("SMTP: username dan password harus diisi bersama")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 20 * time.Second
	}
	return &SMTPSender{cfg: cfg, from: from, now: time.Now}, nil
}

// Send mengirim satu email. Pesan galat tidak pernah memuat alamat tujuan,
// isi email, atau balasan lengkap server, karena galat ini dicatat ke log.
func (s *SMTPSender) Send(ctx context.Context, to, subject, body string) error {
	if strings.ContainsAny(to, "\r\n") {
		return errors.New("SMTP: alamat tujuan tidak valid")
	}
	rcpt, err := mail.ParseAddress(to)
	if err != nil {
		return errors.New("SMTP: alamat tujuan tidak valid")
	}
	msg, err := s.message(rcpt, subject, body)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	tlsCfg := &tls.Config{ServerName: s.cfg.Host, MinVersion: tls.VersionTLS12}
	dialer := &net.Dialer{}
	var conn net.Conn
	if s.cfg.Port == 465 {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("SMTP: tidak bisa terhubung ke server: %w", err)
	}
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		conn.Close()
		return smtpErr("salam pembuka", err)
	}
	defer c.Close()

	if s.cfg.Port != 465 {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(tlsCfg); err != nil {
				return smtpErr("STARTTLS", err)
			}
		} else if !s.cfg.AllowPlain {
			return errors.New("SMTP: server tidak mendukung STARTTLS, email tidak dikirim tanpa enkripsi")
		}
	}
	if s.cfg.Username != "" {
		// PlainAuth sendiri menolak mengirim password lewat koneksi tanpa TLS,
		// kecuali ke localhost.
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
			return smtpErr("autentikasi", err)
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return smtpErr("MAIL FROM", err)
	}
	if err := c.Rcpt(rcpt.Address); err != nil {
		return smtpErr("RCPT TO", err)
	}
	w, err := c.Data()
	if err != nil {
		return smtpErr("DATA", err)
	}
	if _, err := w.Write(msg); err != nil {
		return smtpErr("isi pesan", err)
	}
	if err := w.Close(); err != nil {
		return smtpErr("isi pesan", err)
	}
	return c.Quit()
}

// smtpErr hanya membawa kode balasan server, bukan teksnya, karena teks balasan
// sering memuat alamat email penerima.
func smtpErr(step string, err error) error {
	var tp *textproto.Error
	if errors.As(err, &tp) {
		return fmt.Errorf("SMTP: %s ditolak server (kode %d)", step, tp.Code)
	}
	return fmt.Errorf("SMTP: %s gagal: %w", step, err)
}

// message menyusun email teks UTF-8 dengan quoted-printable. Subjek dibersihkan
// dari CR/LF agar tidak bisa menyisipkan header lain.
func (s *SMTPSender) message(rcpt *mail.Address, subject, body string) ([]byte, error) {
	subject = strings.NewReplacer("\r", " ", "\n", " ").Replace(subject)
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return nil, err
	}
	domain := s.from.Address[strings.LastIndex(s.from.Address, "@")+1:]

	var b bytes.Buffer
	h := func(k, v string) { b.WriteString(k + ": " + v + "\r\n") }
	h("From", s.from.String())
	h("To", "<"+rcpt.Address+">")
	h("Subject", mime.QEncoding.Encode("utf-8", subject))
	h("Date", s.now().Format(time.RFC1123Z))
	h("Message-ID", "<"+hex.EncodeToString(id)+"@"+domain+">")
	h("MIME-Version", "1.0")
	h("Content-Type", "text/plain; charset=UTF-8")
	h("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	qp := quotedprintable.NewWriter(&b)
	if _, err := qp.Write([]byte(strings.ReplaceAll(body, "\n", "\r\n"))); err != nil {
		return nil, err
	}
	if err := qp.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
