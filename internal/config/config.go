// Package config memuat konfigurasi aplikasi dari environment (dan file .env bila ada).
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const (
	EnvDevelopment = "development"
	EnvProduction  = "production"

	minJWTSecretLength = 32
)

type Config struct {
	App         AppConfig
	DB          DBConfig
	JWT         JWTConfig
	BcryptCost  int
	Seed        SeedConfig
	Storage     StorageConfig
	Attendance  AttendanceConfig
	Jobs        JobsConfig
	Journal     JournalConfig
	Exam        ExamConfig
	Billing     BillingConfig
	LearningDoc LearningDocConfig
}

// LearningDocConfig mengatur unggahan perangkat pembelajaran (modul learningdoc).
type LearningDocConfig struct {
	MaxFileBytes int64
	// MaxFiles: jumlah berkas maksimal per pengumpulan.
	MaxFiles int
}

// BillingConfig mengatur penagihan & langganan (modul billing).
type BillingConfig struct {
	// GraceDays: masa tenggang produk semester sejak awal semester (hari).
	GraceDays int
	// TrialDays: trial administrasi + pembelajaran saat pendaftaran mandiri sekolah (hari).
	TrialDays int
	// TrialExamMaxParticipants: batas peserta event ujian gratis (jatah trial).
	TrialExamMaxParticipants int
	// InvoiceDueDays: jatuh tempo invoice sejak terbit (hari).
	InvoiceDueDays int
	// CacheTTL: umur cache status produk.
	CacheTTL time.Duration
}

// ExamConfig mengatur event ujian. PricePerParticipant (rupiah) hanya cadangan bila belum ada paket
// ujian aktif di tabel plans.
type ExamConfig struct {
	PricePerParticipant int
}

// JournalConfig mengatur ekspor Excel jurnal mengajar.
type JournalConfig struct {
	ExportMaxRows   int
	ExportPerMinute int
}

// AttendanceConfig mengatur unggahan selfie dan bukti izin serta pembatasan laju presensi.
type AttendanceConfig struct {
	// SignedURLTTL: umur URL bertanda tangan selfie dan bukti izin (data pribadi, sengaja pendek).
	SignedURLTTL       time.Duration
	MaxSelfieBytes     int64
	MaxLeaveFileBytes  int64
	SelfieMaxDimension int
	SelfieJPEGQuality  int
	MaxImagePixels     int
	ImageConcurrency   int
	CheckinPerMinute   int
	UploadPerMinute    int
}

// JobsConfig mengatur pekerjaan latar belakang berinterval (internal/shared/scheduler).
type JobsConfig struct {
	Enabled           bool
	CloseDaysInterval time.Duration
	CleanupInterval   time.Duration
	// CloseEventsInterval: interval penutupan otomatis event ujian yang sudah lewat ends_on, juga
	// pembatalan event yang belum dibayar sampai ends_on lewat.
	CloseEventsInterval time.Duration
	// BillingInterval: interval penandaan entitlement yang kedaluwarsa.
	BillingInterval time.Duration
}

// StorageConfig mengatur penyimpanan objek (MinIO/S3) untuk media soal.
type StorageConfig struct {
	Endpoint string
	// PublicEndpoint adalah host pada URL bertanda tangan (yang dapat dijangkau browser).
	PublicEndpoint string
	AccessKey      string
	SecretKey      string
	Bucket         string
	UseSSL         bool
	// URLTTL adalah umur URL bertanda tangan.
	URLTTL time.Duration
	// MaxSizeBytes adalah batas ukuran satu file unggahan.
	MaxSizeBytes int64
}

type AppConfig struct {
	Name               string
	Env                string
	Port               string
	CORSAllowedOrigins string
}

func (a AppConfig) IsProduction() bool { return a.Env == EnvProduction }

type DBConfig struct {
	Host            string
	Port            string
	User            string
	Password        string
	Name            string
	SSLMode         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

// DSN mengembalikan connection string dalam format key=value untuk driver PostgreSQL.
func (d DBConfig) DSN() string {
	return fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=%s",
		d.Host, d.Port, d.User, d.Password, d.Name, d.SSLMode)
}

type JWTConfig struct {
	Secret     string
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	// ImpersonationTTL: umur access token impersonasi admin sekolah oleh super admin (tanpa refresh).
	ImpersonationTTL time.Duration
}

// SeedConfig hanya dipakai oleh cmd/seed, sehingga tidak divalidasi di Load().
type SeedConfig struct {
	AdminName     string
	AdminUsername string
	AdminEmail    string
	AdminPassword string
}

// Load membaca .env (bila ada) lalu environment. Gagal cepat bila variabel wajib kosong atau tidak valid.
func Load() (*Config, error) {
	// .env bersifat opsional: di production variabel biasanya diset langsung di environment.
	if err := godotenv.Load(); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("membaca .env: %w", err)
	}

	l := &loader{}
	cfg := &Config{
		App: AppConfig{
			Name:               l.str("APP_NAME", "exam-api"),
			Env:                l.str("APP_ENV", EnvDevelopment),
			Port:               l.str("APP_PORT", "8080"),
			CORSAllowedOrigins: l.str("CORS_ALLOWED_ORIGINS", "http://localhost:5173"),
		},
		DB: DBConfig{
			Host:            l.required("DB_HOST"),
			Port:            l.str("DB_PORT", "5432"),
			User:            l.required("DB_USER"),
			Password:        l.required("DB_PASSWORD"),
			Name:            l.required("DB_NAME"),
			SSLMode:         l.str("DB_SSLMODE", "disable"),
			MaxOpenConns:    l.int("DB_MAX_OPEN_CONNS", 25),
			MaxIdleConns:    l.int("DB_MAX_IDLE_CONNS", 10),
			ConnMaxLifetime: time.Duration(l.int("DB_CONN_MAX_LIFETIME_MINUTES", 30)) * time.Minute,
		},
		JWT: JWTConfig{
			Secret:           l.required("JWT_SECRET"),
			AccessTTL:        time.Duration(l.int("JWT_ACCESS_TTL_MINUTES", 15)) * time.Minute,
			RefreshTTL:       time.Duration(l.int("JWT_REFRESH_TTL_HOURS", 168)) * time.Hour,
			ImpersonationTTL: time.Duration(l.int("JWT_IMPERSONATION_TTL_MINUTES", 30)) * time.Minute,
		},
		BcryptCost: l.int("BCRYPT_COST", 10),
		Storage: StorageConfig{
			Endpoint:     l.required("MINIO_ENDPOINT"),
			AccessKey:    l.required("MINIO_ACCESS_KEY"),
			SecretKey:    l.required("MINIO_SECRET_KEY"),
			Bucket:       l.str("MINIO_BUCKET", "exam-media"),
			UseSSL:       l.bool("MINIO_USE_SSL", false),
			URLTTL:       time.Duration(l.int("MEDIA_URL_TTL_MINUTES", 15)) * time.Minute,
			MaxSizeBytes: int64(l.int("MEDIA_MAX_SIZE_MB", 20)) * 1024 * 1024,
		},
		Attendance: AttendanceConfig{
			SignedURLTTL:       time.Duration(l.int("SIGNED_URL_TTL_SECONDS", 300)) * time.Second,
			MaxSelfieBytes:     int64(l.int("MAX_SELFIE_UPLOAD_MB", 3)) * 1024 * 1024,
			MaxLeaveFileBytes:  int64(l.int("MAX_LEAVE_FILE_MB", 5)) * 1024 * 1024,
			SelfieMaxDimension: l.int("SELFIE_MAX_DIMENSION", 640),
			SelfieJPEGQuality:  l.int("SELFIE_JPEG_QUALITY", 65),
			MaxImagePixels:     l.int("MAX_IMAGE_PIXELS", 16000000),
			ImageConcurrency:   l.int("IMAGE_PROCESSING_CONCURRENCY", 4),
			CheckinPerMinute:   l.int("RATE_LIMIT_CHECKIN_PER_MINUTE", 5),
			UploadPerMinute:    l.int("RATE_LIMIT_UPLOAD_PER_MINUTE", 20),
		},
		Jobs: JobsConfig{
			Enabled:             l.bool("JOBS_ENABLED", true),
			CloseDaysInterval:   time.Duration(l.int("JOB_CLOSE_DAYS_INTERVAL_SECONDS", 300)) * time.Second,
			CleanupInterval:     time.Duration(l.int("JOB_CLEANUP_INTERVAL_MINUTES", 60)) * time.Minute,
			CloseEventsInterval: time.Duration(l.int("JOB_CLOSE_EVENTS_INTERVAL_SECONDS", 300)) * time.Second,
			BillingInterval:     time.Duration(l.int("JOB_BILLING_INTERVAL_SECONDS", 300)) * time.Second,
		},
		Billing: BillingConfig{
			GraceDays:                l.int("BILLING_GRACE_DAYS", 14),
			TrialDays:                l.int("BILLING_TRIAL_DAYS", 30),
			TrialExamMaxParticipants: l.int("BILLING_TRIAL_EXAM_MAX_PARTICIPANTS", 50),
			InvoiceDueDays:           l.int("BILLING_INVOICE_DUE_DAYS", 14),
			CacheTTL:                 time.Duration(l.int("BILLING_CACHE_SECONDS", 60)) * time.Second,
		},
		Exam: ExamConfig{
			PricePerParticipant: l.int("EXAM_PRICE_PER_PARTICIPANT", 0),
		},
		Journal: JournalConfig{
			ExportMaxRows:   l.int("EXPORT_MAX_ROWS", 50000),
			ExportPerMinute: l.int("RATE_LIMIT_EXPORT_PER_MINUTE", 5),
		},
		LearningDoc: LearningDocConfig{
			MaxFileBytes: int64(l.int("LEARNING_DOC_MAX_FILE_MB", 10)) * 1024 * 1024,
			MaxFiles:     l.int("LEARNING_DOC_MAX_FILES", 10),
		},
		Seed: SeedConfig{
			AdminName:     l.str("SEED_ADMIN_NAME", "Administrator"),
			AdminUsername: l.str("SEED_ADMIN_USERNAME", "admin"),
			AdminEmail:    l.str("SEED_ADMIN_EMAIL", ""),
			AdminPassword: l.str("SEED_ADMIN_PASSWORD", ""),
		},
	}

	if cfg.App.Env != EnvDevelopment && cfg.App.Env != EnvProduction {
		l.errs = append(l.errs, fmt.Sprintf("APP_ENV harus %q atau %q", EnvDevelopment, EnvProduction))
	}
	if cfg.JWT.Secret != "" && len(cfg.JWT.Secret) < minJWTSecretLength {
		l.errs = append(l.errs, fmt.Sprintf("JWT_SECRET minimal %d karakter", minJWTSecretLength))
	}
	if cfg.JWT.AccessTTL <= 0 || cfg.JWT.RefreshTTL <= 0 || cfg.JWT.ImpersonationTTL <= 0 {
		l.errs = append(l.errs, "JWT_ACCESS_TTL_MINUTES, JWT_REFRESH_TTL_HOURS, dan JWT_IMPERSONATION_TTL_MINUTES harus lebih dari 0")
	}
	if cfg.BcryptCost < 4 || cfg.BcryptCost > 31 {
		l.errs = append(l.errs, "BCRYPT_COST harus di antara 4 dan 31")
	}

	cfg.Storage.PublicEndpoint = l.str("MINIO_PUBLIC_ENDPOINT", cfg.Storage.Endpoint)
	if cfg.Storage.URLTTL <= 0 || cfg.Storage.MaxSizeBytes <= 0 {
		l.errs = append(l.errs, "MEDIA_URL_TTL_MINUTES dan MEDIA_MAX_SIZE_MB harus lebih dari 0")
	}

	a := cfg.Attendance
	switch {
	case a.SignedURLTTL < 10*time.Second:
		l.errs = append(l.errs, "SIGNED_URL_TTL_SECONDS minimal 10")
	case a.MaxSelfieBytes <= 0 || a.MaxLeaveFileBytes <= 0:
		l.errs = append(l.errs, "MAX_SELFIE_UPLOAD_MB dan MAX_LEAVE_FILE_MB harus lebih dari 0")
	case a.SelfieMaxDimension < 64 || a.SelfieMaxDimension > 4096:
		l.errs = append(l.errs, "SELFIE_MAX_DIMENSION harus 64 sampai 4096")
	case a.SelfieJPEGQuality < 1 || a.SelfieJPEGQuality > 100:
		l.errs = append(l.errs, "SELFIE_JPEG_QUALITY harus 1 sampai 100")
	case a.MaxImagePixels < 1000000:
		l.errs = append(l.errs, "MAX_IMAGE_PIXELS minimal 1000000")
	case a.ImageConcurrency < 1 || a.CheckinPerMinute < 1 || a.UploadPerMinute < 1:
		l.errs = append(l.errs, "IMAGE_PROCESSING_CONCURRENCY dan RATE_LIMIT_* minimal 1")
	}
	if cfg.LearningDoc.MaxFileBytes <= 0 || cfg.LearningDoc.MaxFileBytes > 20*1024*1024 || cfg.LearningDoc.MaxFiles < 1 {
		l.errs = append(l.errs, "LEARNING_DOC_MAX_FILE_MB harus 1 sampai 20 dan LEARNING_DOC_MAX_FILES minimal 1")
	}
	if cfg.Jobs.CloseDaysInterval < 10*time.Second || cfg.Jobs.CleanupInterval < time.Minute {
		l.errs = append(l.errs, "JOB_CLOSE_DAYS_INTERVAL_SECONDS minimal 10 dan JOB_CLEANUP_INTERVAL_MINUTES minimal 1")
	}

	if cfg.Jobs.CloseEventsInterval < 10*time.Second {
		l.errs = append(l.errs, "JOB_CLOSE_EVENTS_INTERVAL_SECONDS minimal 10")
	}
	if cfg.Jobs.BillingInterval < 10*time.Second {
		l.errs = append(l.errs, "JOB_BILLING_INTERVAL_SECONDS minimal 10")
	}
	if b := cfg.Billing; b.GraceDays < 0 || b.TrialDays < 0 || b.TrialExamMaxParticipants < 0 ||
		b.InvoiceDueDays < 1 || b.CacheTTL < time.Second {
		l.errs = append(l.errs, "BILLING_GRACE_DAYS, BILLING_TRIAL_DAYS, BILLING_TRIAL_EXAM_MAX_PARTICIPANTS tidak boleh negatif; "+
			"BILLING_INVOICE_DUE_DAYS dan BILLING_CACHE_SECONDS minimal 1")
	}
	if cfg.Exam.PricePerParticipant < 0 {
		l.errs = append(l.errs, "EXAM_PRICE_PER_PARTICIPANT tidak boleh negatif")
	}

	if cfg.Journal.ExportMaxRows < 100 || cfg.Journal.ExportPerMinute < 1 {
		l.errs = append(l.errs, "EXPORT_MAX_ROWS minimal 100 dan RATE_LIMIT_EXPORT_PER_MINUTE minimal 1")
	}

	if len(l.errs) > 0 {
		return nil, fmt.Errorf("konfigurasi tidak valid: %s", strings.Join(l.errs, "; "))
	}
	return cfg, nil
}

// loader mengumpulkan semua kesalahan konfigurasi agar dilaporkan sekaligus.
type loader struct {
	errs []string
}

func (l *loader) str(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func (l *loader) required(key string) string {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		l.errs = append(l.errs, key+" wajib diisi")
	}
	return v
}

func (l *loader) bool(key string, def bool) bool {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		l.errs = append(l.errs, key+" harus true atau false")
		return def
	}
	return v
}

func (l *loader) int(key string, def int) int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		l.errs = append(l.errs, key+" harus berupa angka")
		return def
	}
	return v
}
