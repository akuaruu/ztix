// Package app merangkai semua komponen ZTix (dependency injection manual).
// Dipisah dari cmd/ztix agar bisa dikompilasi tanpa driver database.
package app

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"ztix/internal/admin"
	"ztix/internal/auth"
	"ztix/internal/cache"
	"ztix/internal/config"
	"ztix/internal/domain"
	"ztix/internal/event"
	"ztix/internal/httpapi"
	"ztix/internal/idgen"
	"ztix/internal/inventory"
	"ztix/internal/job"
	"ztix/internal/monitor"
	"ztix/internal/notification"
	"ztix/internal/order"
	"ztix/internal/payment"
	"ztix/internal/staff"
	"ztix/internal/storage"
	"ztix/internal/store/postgres"
	"ztix/internal/ticket"
	"ztix/internal/webui"
)

// Components adalah hasil perangkaian yang dibutuhkan Run di luar handler HTTP.
type Components struct {
	Handler http.Handler
	Orders  *order.Service
	Events  *event.Service
	Users   *postgres.UserRepository
	Cache   *cache.Cache
}

// Wire merangkai repository, service, dan handler HTTP tanpa menjalankan
// migrasi, job latar, atau server. Run memakai Wire dengan klien Xendit,
// sedangkan test integrasi memberi test double GatewayClient agar tidak ada
// panggilan ke Xendit. Wire tidak menambah jalur pelunasan: order tetap hanya
// lunas lewat webhook yang lolos x-callback-token.
//
// media berisi bucket untuk banner dan denah. Run membuatnya dari konfigurasi
// Supabase, test integrasi memberi bucket di memori, dan nil mematikan unggah gambar.
//
// rc adalah Redis untuk cache baca dan rate limiter bersama. nil berarti tanpa
// cache: semua baca langsung ke database dan rate limit per instance.
func Wire(cfg config.Config, sqlDB *sql.DB, log *slog.Logger, gw payment.GatewayClient, media map[event.MediaKind]event.ObjectStore, rc *cache.Redis) Components {
	db := postgres.New(sqlDB)
	// Interface berisi pointer nil tidak sama dengan nil, jadi Redis yang tidak
	// dikonfigurasi harus diteruskan sebagai interface kosong.
	var store cache.Store
	var limiter httpapi.SharedLimiter
	if rc != nil {
		store, limiter = rc, rc
	}
	rcache := cache.New(store, log)
	orderRepo := postgres.NewOrderRepository(db)
	catalog := postgres.NewCatalogRepository(db)
	payRepo := postgres.NewPaymentRepository(db)
	ticketRepo := postgres.NewTicketRepository(db)
	userRepo := postgres.NewUserRepository(db)

	tickets := ticket.NewService(ticketRepo)
	// FR-13: email lewat SMTP dan WhatsApp lewat Cloud API bila dikonfigurasi,
	// selain itu hanya dicatat ke log.
	notifier := notification.NewService(emailSender(cfg, log), whatsAppSender(cfg, log), log,
		strings.TrimRight(cfg.PublicBaseURL, "/")+"/tickets")

	events := event.NewService(catalog, db)
	events.UseMediaStores(media, log)
	events.UseCache(rcache)

	orders := order.NewService(order.Deps{
		Tx: db, Orders: orderRepo, Catalog: catalog,
		Inventories: map[domain.ZoneType]inventory.Service{
			domain.ZoneSeated:   inventory.NewSeatInventory(postgres.NewSeatRepository(db)),
			domain.ZoneStanding: inventory.NewQuotaInventory(postgres.NewZoneRepository(db)),
		},
		Tickets: tickets, Notifier: notifier, FeePerTicket: cfg.ServiceFeeFlat, Log: log,
		ZoneChanges: events, // invalidasi cache peta kursi setelah commit
	})

	payments := payment.NewService(gw, payRepo, orders, cfg.XenditWebhookToken, cfg.PublicBaseURL, log)
	orders.SetPaymentStarter(payments)

	authSvc := auth.NewService(userRepo, cfg.SessionTTL)
	authSvc.UseCache(rcache)

	api := httpapi.New(httpapi.Deps{
		Config: cfg, Log: log,
		Auth:     authSvc,
		Events:   events,
		Orders:   orders,
		Payments: payments, PayRepo: payRepo,
		Tickets: tickets, CheckIns: ticket.NewCheckInService(ticketRepo, db),
		Verifier: userRepo, Admin: admin.NewService(postgres.NewAdminRepository(db), db),
		Monitor: monitor.NewService(postgres.NewMonitorRepository(db)),
		Staff:   staff.NewService(postgres.NewStaffRepository(db), db),
		Web:     webui.FS(),
		Ping:    sqlDB.PingContext,
		Limiter: limiter,
	})
	return Components{Handler: api.Handler(), Orders: orders, Events: events, Users: userRepo, Cache: rcache}
}

func Run(ctx context.Context, cfg config.Config, sqlDB *sql.DB, log *slog.Logger) error {
	if err := postgres.New(sqlDB).Migrate(ctx); err != nil {
		return err
	}
	// Development memakai key mode test Xendit (xnd_development_), production
	// memakai xnd_production_. Pasangan env dan key sudah dicek di config.Load.
	media, err := mediaStores(ctx, cfg.Storage, log)
	if err != nil {
		return err
	}
	rc, err := redisClient(ctx, cfg.Redis, log)
	if err != nil {
		return err
	}
	if rc != nil {
		defer rc.Close()
	}
	c := Wire(cfg, sqlDB, log, payment.NewXenditClient(cfg.XenditSecretKey), media, rc)
	orders, userRepo := c.Orders, c.Users
	go job.NewEventFinishJob(c.Events, cfg.EventFinishAfter, 10*time.Minute, log).Run(ctx)
	if c.Cache.Enabled() {
		go logCacheStats(ctx, c.Cache, log)
	}

	// UC-12: Timer Sistem.
	go job.NewHoldExpiryJob(orders, cfg.HoldSweepInterval, log).Run(ctx)
	go func() {
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if err := userRepo.DeleteExpiredSessions(ctx); err != nil {
					log.Error("bersihkan session gagal", "err", err)
				}
			}
		}
	}()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           c.Handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("ZTix berjalan", "addr", cfg.HTTPAddr, "env", cfg.Env, "xendit_mode", cfg.XenditMode())
		errCh <- srv.ListenAndServe()
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

// emailSender memilih pengirim email. Tanpa SMTP_HOST, email hanya dicatat ke
// log (alamat disamarkan) sehingga development tidak butuh server email.
func emailSender(cfg config.Config, log *slog.Logger) notification.Sender {
	fallback := notification.LogSender{Channel: "email", Log: log}
	if !cfg.Mail.Enabled() {
		log.Warn("SMTP belum dikonfigurasi, e-ticket hanya dicatat ke log (isi SMTP_* di backend/.env)")
		return fallback
	}
	s, err := notification.NewSMTPSender(notification.SMTPConfig{
		Host: cfg.Mail.Host, Port: cfg.Mail.Port, Username: cfg.Mail.Username, Password: cfg.Mail.Password,
		From: cfg.Mail.From, AllowPlain: cfg.Mail.AllowPlain,
	})
	if err != nil {
		log.Error("konfigurasi SMTP tidak valid, e-ticket hanya dicatat ke log", "err", err)
		return fallback
	}
	log.Info("pengiriman e-ticket lewat SMTP aktif", "host", cfg.Mail.Host, "port", cfg.Mail.Port)
	return s
}

// whatsAppSender memilih pengirim WhatsApp. Tanpa WHATSAPP_*, pesan hanya
// dicatat ke log dengan nomor disamarkan.
func whatsAppSender(cfg config.Config, log *slog.Logger) notification.NoticeSender {
	fallback := notification.LogSender{Channel: "whatsapp", Log: log}
	if !cfg.WhatsApp.Enabled() {
		log.Warn("WhatsApp belum dikonfigurasi, e-ticket WhatsApp hanya dicatat ke log (isi WHATSAPP_* di backend/.env)")
		return fallback
	}
	w := cfg.WhatsApp
	s, err := notification.NewWhatsAppSender(notification.WhatsAppConfig{APIBase: w.APIBase,
		PhoneNumberID: w.PhoneNumberID, AccessToken: w.AccessToken, Template: w.Template, Language: w.Language})
	if err != nil {
		log.Error("konfigurasi WhatsApp tidak valid, e-ticket WhatsApp hanya dicatat ke log", "err", err)
		return fallback
	}
	log.Info("pengiriman e-ticket lewat WhatsApp Cloud API aktif", "template", w.Template, "bahasa", w.Language)
	return s
}

// redisClient membuat klien Redis bila REDIS_URL diisi. Redis yang belum bisa
// dihubungi saat start hanya dicatat sebagai peringatan: aplikasi tetap jalan
// dan membaca langsung dari database sampai Redis pulih.
func redisClient(ctx context.Context, rc config.RedisConfig, log *slog.Logger) (*cache.Redis, error) {
	if !rc.Enabled() {
		log.Warn("REDIS_URL belum diisi, cache dan rate limit bersama dimatikan (semua baca langsung ke database)")
		return nil, nil
	}
	r, err := cache.NewRedis(cache.RedisConfig{URL: rc.URL, KeyPrefix: rc.KeyPrefix, RequireTLS: rc.RequireTLS})
	if err != nil {
		return nil, err
	}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := r.Ping(pingCtx); err != nil {
		log.Warn("Redis belum bisa dihubungi, permintaan dilayani dari database sampai Redis pulih", "err", err)
	} else {
		log.Info("cache Redis aktif", "prefix", rc.KeyPrefix, "tls", rc.RequireTLS)
	}
	return r, nil
}

// logCacheStats mencatat rasio hit cache tiap 5 menit untuk memantau apakah
// TTL sudah tepat dan Redis sehat.
func logCacheStats(ctx context.Context, c *cache.Cache, log *slog.Logger) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			hits, misses, errs := c.Stats()
			log.Info("statistik cache", "hit", hits, "miss", misses, "galat_redis", errs)
		}
	}
}

// mediaStores membuat klien bucket Supabase untuk banner dan denah. Bucket
// yang tidak bisa diakses saat start hanya dicatat sebagai peringatan, agar
// gangguan Supabase Storage tidak menghentikan penjualan tiket.
func mediaStores(ctx context.Context, sc config.StorageConfig, log *slog.Logger) (map[event.MediaKind]event.ObjectStore, error) {
	if !sc.Enabled() {
		log.Warn("bucket gambar belum dikonfigurasi, unggah banner dan denah dimatikan (isi SUPABASE_S3_* di backend/.env)")
		return nil, nil
	}
	out := map[event.MediaKind]event.ObjectStore{}
	for kind, bucket := range map[event.MediaKind]string{event.MediaBanner: sc.BannerBucket, event.MediaVenueMap: sc.VenueMapBucket} {
		s, err := storage.NewS3(storage.S3Config{Endpoint: sc.Endpoint, Region: sc.Region,
			AccessKeyID: sc.AccessKeyID, SecretAccessKey: sc.SecretAccessKey, Bucket: bucket})
		if err != nil {
			return nil, err
		}
		pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := s.Ping(pingCtx); err != nil {
			log.Warn("bucket gambar belum bisa diakses", "bucket", bucket, "err", err)
		}
		cancel()
		out[kind] = s
	}
	return out, nil
}

// Seed membuat data contoh untuk development: 4 akun (satu per role) ditambah
// satu penyelenggara belum terverifikasi, satu event tayang dengan zona kursi
// (Reguler + VIP) dan zona berdiri, serta satu event yang menunggu review admin.
func Seed(ctx context.Context, cfg config.Config, sqlDB *sql.DB, log *slog.Logger) error {
	if cfg.IsProduction() {
		return errors.New("seed dilarang di production")
	}
	db := postgres.New(sqlDB)
	if err := db.Migrate(ctx); err != nil {
		return err
	}
	users := postgres.NewUserRepository(db)
	const pw = "ZTix-dev-12345"
	mk := func(name, email string, role domain.Role) (string, error) {
		h, err := auth.HashPassword(pw)
		if err != nil {
			return "", err
		}
		u := domain.User{ID: idgen.UUID(), Name: name, Email: email, Role: role, PasswordHash: h, Verified: true}
		return u.ID, users.CreateUser(ctx, u)
	}
	orgID, err := mk("Penyelenggara Demo", "organizer@ztix.local", domain.RoleOrganizer)
	if err != nil {
		return err
	}
	adminID, err := mk("Admin Demo", "admin@ztix.local", domain.RoleAdmin)
	if err != nil {
		return err
	}
	if _, err := mk("Petugas Demo", "staff@ztix.local", domain.RoleCheckInStaff); err != nil {
		return err
	}
	if _, err := mk("Pembeli Demo", "buyer@ztix.local", domain.RoleBuyer); err != nil {
		return err
	}

	events := event.NewService(postgres.NewCatalogRepository(db), db)
	now := time.Now()
	ev, err := events.CreateEvent(ctx, orgID, event.EventInput{
		Title: "Konser Demo ZTix", VenueName: "Auditorium Demo",
		StartAt: now.Add(30 * 24 * time.Hour), SalesStart: now.Add(-time.Hour), SalesEnd: now.Add(29 * 24 * time.Hour),
		MaxTicketsPerOrder: 4, HoldMinutes: 15, VenueCapacity: 300,
	})
	if err != nil {
		return err
	}
	if _, err := events.AddSeatedZone(ctx, orgID, ev.ID, event.SeatedZoneInput{
		Name: "Tribun A", PriceRegular: 150_000, PriceVIP: 350_000,
		Layout: event.LayoutInput{Cells: []string{
			"VVVVV.VVVVV",
			"VVVVV.VVVVV",
			"RRRRR.RRRRR",
			"RRRRR.RRRRR",
			"RRRRR.RRRRX",
		}},
		SaveAsTemplate: "Auditorium Demo 5x10",
	}); err != nil {
		return err
	}
	if _, err := events.AddStandingZone(ctx, orgID, ev.ID, event.StandingZoneInput{Name: "Festival", Capacity: 200, Price: 100_000}); err != nil {
		return err
	}
	if err := events.AddStaff(ctx, orgID, ev.ID, "staff@ztix.local"); err != nil {
		return err
	}
	if err := events.SubmitForReview(ctx, orgID, ev.ID); err != nil {
		return err
	}
	if err := events.Review(ctx, adminID, ev.ID, true); err != nil {
		return err
	}

	// Data untuk antrean admin: satu event menunggu review dan satu
	// penyelenggara yang belum diverifikasi.
	ev2, err := events.CreateEvent(ctx, orgID, event.EventInput{
		Title: "Seminar Demo ZTix", VenueName: "Aula Demo",
		StartAt: now.Add(45 * 24 * time.Hour), SalesStart: now.Add(24 * time.Hour), SalesEnd: now.Add(44 * 24 * time.Hour),
		VenueCapacity: 300,
	})
	if err != nil {
		return err
	}
	if _, err := events.AddStandingZone(ctx, orgID, ev2.ID, event.StandingZoneInput{Name: "Umum", Capacity: 300, Price: 50_000}); err != nil {
		return err
	}
	if err := events.SubmitForReview(ctx, orgID, ev2.ID); err != nil {
		return err
	}
	h, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	if err := users.CreateUser(ctx, domain.User{ID: idgen.UUID(), Name: "Penyelenggara Baru", Email: "pending@ztix.local",
		Role: domain.RoleOrganizer, PasswordHash: h}); err != nil {
		return err
	}
	log.Info("seed selesai", "password_semua_akun", pw, "event_id", ev.ID)
	return nil
}
