package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/config"
	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/academic"
	"github.com/masulfauzi/ojian-back/internal/modules/attempt"
	"github.com/masulfauzi/ojian-back/internal/modules/attendance"
	"github.com/masulfauzi/ojian-back/internal/modules/auditlog"
	"github.com/masulfauzi/ojian-back/internal/modules/auth"
	"github.com/masulfauzi/ojian-back/internal/modules/billing"
	holidaycal "github.com/masulfauzi/ojian-back/internal/modules/calendar"
	"github.com/masulfauzi/ojian-back/internal/modules/classroom"
	"github.com/masulfauzi/ojian-back/internal/modules/exam"
	"github.com/masulfauzi/ojian-back/internal/modules/examevent"
	"github.com/masulfauzi/ojian-back/internal/modules/journal"
	"github.com/masulfauzi/ojian-back/internal/modules/learningdoc"
	"github.com/masulfauzi/ojian-back/internal/modules/leave"
	"github.com/masulfauzi/ojian-back/internal/modules/media"
	"github.com/masulfauzi/ojian-back/internal/modules/menu"
	"github.com/masulfauzi/ojian-back/internal/modules/platform"
	"github.com/masulfauzi/ojian-back/internal/modules/question"
	"github.com/masulfauzi/ojian-back/internal/modules/role"
	"github.com/masulfauzi/ojian-back/internal/modules/schedule"
	"github.com/masulfauzi/ojian-back/internal/modules/school"
	"github.com/masulfauzi/ojian-back/internal/modules/student"
	"github.com/masulfauzi/ojian-back/internal/modules/subject"
	"github.com/masulfauzi/ojian-back/internal/modules/teachingassignment"
	"github.com/masulfauzi/ojian-back/internal/modules/teachingschedule"
	"github.com/masulfauzi/ojian-back/internal/modules/user"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/scheduler"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
	"github.com/masulfauzi/ojian-back/internal/storage"
)

// Background adalah pekerjaan latar belakang in-process yang dijalankan dan dihentikan oleh main.
type Background interface {
	Start(ctx context.Context)
	Stop()
}

// Module adalah kontrak minimal setiap modul fitur.
type Module interface {
	RegisterRoutes(router fiber.Router)
}

// registerModules merakit dependency setiap modul secara manual (tanpa DI framework)
// lalu mendaftarkan route-nya di bawah /api/v1. Kebutuhan lintas modul disambungkan
// lewat adapter di adapters.go sehingga modul tidak saling import.
func registerModules(api fiber.Router, cfg *config.Config, db *gorm.DB, store storage.Storage, logger *slog.Logger) []Background {
	validate := validator.New()

	// Repository
	schoolRepo := school.NewRepository(db)
	roleRepo := role.NewRepository(db)
	userRepo := user.NewRepository(db)
	menuRepo := menu.NewRepository(db)

	// Service
	access := role.NewAccessService(roleRepo)
	schoolCheck := schoolChecker{repo: schoolRepo}
	userService := user.NewService(userRepo, userRoleLookup{repo: roleRepo}, schoolCheck, cfg.BcryptCost)
	schoolService := school.NewService(schoolRepo, userService)
	roleService := role.NewService(roleRepo, access, schoolCheck)
	menuService := menu.NewService(menuRepo, access)

	// Penagihan & langganan. billing dan examevent saling membutuhkan: events.events diisi setelah
	// examevent.Service dibuat.
	tx := database.NewTransactor(db)
	clk := clock.Real{}
	events := &billingEvents{}
	billingService := billing.NewService(billing.NewRepository(db), events, tx, clk, billing.Options{
		GracePeriod:              time.Duration(cfg.Billing.GraceDays) * 24 * time.Hour,
		TrialPeriod:              time.Duration(cfg.Billing.TrialDays) * 24 * time.Hour,
		TrialExamMaxParticipants: cfg.Billing.TrialExamMaxParticipants,
		DuePeriod:                time.Duration(cfg.Billing.InvoiceDueDays) * 24 * time.Hour,
		CacheTTL:                 cfg.Billing.CacheTTL,
		FallbackExamPrice:        float64(cfg.Exam.PricePerParticipant),
	})

	// Audit log: dicatat service di dalam transaksinya; sesi impersonasi dibaca dari audit log.
	auditRec := audit.NewStore(db)
	auditService := auditlog.NewService(auditlog.NewRepository(db))
	sessions := impersonationSessions{audit: auditService}

	tokens := auth.NewTokenManager(cfg.JWT.Secret, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL)
	authService := auth.NewService(
		authUserFinder{users: userRepo, roles: roleRepo},
		authSchoolFinder{repo: schoolRepo},
		authAccessProvider{access: access},
		schoolRegistrar{tx: tx, schools: schoolService, users: userService, billing: billingService},
		billingService,
		tokens,
		cfg.BcryptCost,
	)
	authService.UseAudit(auditRec, sessions, cfg.JWT.ImpersonationTTL)
	billingService.UseAudit(auditRec)
	userService.UseAudit(auditRec, tx)
	roleService.UseAudit(auditRec, tx)

	// Akademik. student dan classroom saling membutuhkan: classPlacer.classes diisi setelah
	// classroom.Service dibuat.
	academicService := academic.NewService(academic.NewRepository(db))
	calendar := academicCalendar{academic: academicService}
	classPlacer := &studentClassPlacer{calendar: calendar}
	studentService := student.NewService(student.NewRepository(db), studentAccounts{users: userService},
		classPlacer, tx, validate.Struct)
	classroomService := classroom.NewService(classroom.NewRepository(db), calendar, schoolLevel{repo: schoolRepo},
		teacherChecker{users: userRepo, roles: roleRepo}, studentDirectory{students: studentService}, tx)
	classPlacer.classes = classroomService

	// Bank soal. media dan question saling membutuhkan: mediaUsage.questions diisi setelah
	// question.Service dibuat.
	subjectService := subject.NewService(subject.NewRepository(db))
	usage := &mediaUsage{}
	mediaService := media.NewService(media.NewRepository(db), store, usage, cfg.Storage.URLTTL, cfg.Storage.MaxSizeBytes)
	mediaService.ConfigureAttendance(media.AttendanceOptions{
		Clock: clk, SignedURLTTL: cfg.Attendance.SignedURLTTL,
		MaxSelfieBytes: cfg.Attendance.MaxSelfieBytes, MaxProofBytes: cfg.Attendance.MaxLeaveFileBytes,
		Selfie: media.ImageLimits{MaxPixels: cfg.Attendance.MaxImagePixels, MaxDimension: cfg.Attendance.SelfieMaxDimension,
			Quality: cfg.Attendance.SelfieJPEGQuality},
		Concurrency: cfg.Attendance.ImageConcurrency,
	})
	questionService := question.NewService(question.NewRepository(db), subjectService, mediaService)
	usage.questions = questionService

	// Ujian: event, paket, jadwal, dan pengerjaan. schedule dan attempt saling membutuhkan:
	// deadlines.attempts diisi setelah attempt.Service dibuat. Harga dan invoice event dari billing.
	examEventService := examevent.NewService(examevent.NewRepository(db), examEventCalendar{academic: academicService},
		examEventPrices{billing: billingService}, examEventInvoices{billing: billingService}, tx, clk)
	events.events = examEventService
	examEventService.UseAudit(auditRec)
	examService := exam.NewService(exam.NewRepository(db), examQuestions{questions: questionService}, subjectService, tx)
	deadlines := &attemptDeadlines{}
	scheduleService := schedule.NewService(schedule.NewRepository(db), scheduleExams{exams: examService},
		scheduleEvents{events: examEventService}, deadlines, tx)
	attemptService := attempt.NewService(attempt.NewRepository(db), attemptStudents{students: studentService},
		attemptSchedules{schedules: scheduleService}, attemptExams{exams: examService},
		attemptBank{questions: questionService}, attemptGrader{}, tx)
	deadlines.attempts = attemptService
	scheduleService.UseAudit(auditRec)
	attemptService.UseAudit(auditRec)
	worker := attempt.NewWorker(attemptService, logger)

	// Autentikasi (validasi role aktif per request) + otorisasi berbasis menu.
	guard := middleware.NewGuard(tokens, activeRoleChecker{users: userService, access: access}, access)
	guard.UseProducts(billingService)
	guard.UseAudit(auditRec, sessions)

	// Presensi dan izin.
	perms := permissionAdapter{guard: guard}
	attendanceService := attendance.NewService(attendance.NewRepository(db), attendanceMedia{media: mediaService}, perms, tx, clk)
	leaveService := leave.NewService(leave.NewRepository(db), leaveEffects{attendance: attendanceService},
		leaveProofs{media: mediaService}, perms, tx, clk)

	// Jurnal mengajar.
	journalService := journal.NewService(journal.NewRepository(db), subjectService, perms, clk, cfg.Journal.ExportMaxRows)
	teachingScheduleService := teachingschedule.NewService(teachingschedule.NewRepository(db), subjectService, tx, clk)

	// Administrasi: struktur kurikulum, pembagian tugas mengajar, tugas tambahan, rekap beban.
	teachingAssignmentService := teachingassignment.NewService(teachingassignment.NewRepository(db), tx, clk)
	teachingAssignmentService.UseAudit(auditRec)
	// Jurnal: pilihan kelas-mapel dan peringatan di luar tugas mengajar bila Administrasi aktif.
	journalService.UseAssignments(journalAssignments{billing: billingService, assignments: teachingAssignmentService})
	// Perangkat pembelajaran: kewajiban diturunkan dari pembagian tugas mengajar, berkas di media.
	learningDocService := learningdoc.NewService(learningdoc.NewRepository(db),
		learningDocAssignments{assignments: teachingAssignmentService}, learningDocFiles{media: mediaService}, perms, tx, clk,
		learningdoc.Options{MaxFileBytes: cfg.LearningDoc.MaxFileBytes, MaxFiles: cfg.LearningDoc.MaxFiles})
	learningDocService.UseAudit(auditRec)

	jobs := []Background{worker}
	if cfg.Jobs.Enabled {
		jobs = append(jobs, scheduler.New(logger,
			scheduler.Job{Name: "attendance:close_days", Interval: cfg.Jobs.CloseDaysInterval, Run: func(ctx context.Context) error {
				days, absents, err := attendanceService.CloseDays(ctx)
				if days > 0 {
					logger.Info("hari presensi ditutup", slog.Int("hari", days), slog.Int("alpa", absents))
				}
				return err
			}},
			scheduler.Job{Name: "exam:close_events", Interval: cfg.Jobs.CloseEventsInterval, Run: func(ctx context.Context) error {
				n, err := examEventService.CloseExpired(ctx)
				if n > 0 {
					logger.Info("event ujian ditutup", slog.Int("event", n))
				}
				return err
			}},
			scheduler.Job{Name: "exam:cancel_unpaid_events", Interval: cfg.Jobs.CloseEventsInterval, Run: func(ctx context.Context) error {
				n, err := examEventService.CancelUnpaidExpired(ctx)
				if n > 0 {
					logger.Info("event ujian belum dibayar dibatalkan", slog.Int("event", n))
				}
				return err
			}},
			scheduler.Job{Name: "billing:expire_entitlements", Interval: cfg.Jobs.BillingInterval, Run: func(ctx context.Context) error {
				n, err := billingService.ExpireEntitlements(ctx)
				if n > 0 {
					logger.Info("langganan kedaluwarsa ditandai", slog.Int("langganan", n))
				}
				return err
			}},
			scheduler.Job{Name: "media:cleanup_expired", Interval: cfg.Jobs.CleanupInterval, Run: func(ctx context.Context) error {
				_, err := mediaService.CleanupExpired(ctx)
				return err
			}},
			scheduler.Job{Name: "media:cleanup_orphans", Interval: cfg.Jobs.CleanupInterval, Run: func(ctx context.Context) error {
				_, err := mediaService.CleanupOrphans(ctx)
				return err
			}},
		))
	}

	modules := []Module{
		auth.New(authService, validate, guard),
		school.New(schoolService, validate, guard),
		user.New(userService, validate, guard),
		role.New(roleService, validate, guard),
		menu.New(menuService, validate, guard),
		academic.New(academicService, validate, guard),
		student.New(studentService, validate, guard),
		classroom.New(classroomService, validate, guard),
		subject.New(subjectService, validate, guard),
		media.New(mediaService, guard, cfg.Attendance.UploadPerMinute),
		question.New(questionService, validate, guard),
		examevent.New(examEventService, validate, guard),
		billing.New(billingService, validate, guard),
		exam.New(examService, validate, guard),
		schedule.New(scheduleService, validate, guard),
		attempt.New(attemptService, validate, guard),
		holidaycal.New(holidaycal.NewService(holidaycal.NewRepository(db)), validate, guard),
		attendance.New(attendanceService, validate, guard, attendance.Options{
			MaxSelfieBytes: cfg.Attendance.MaxSelfieBytes, CheckinPerMinute: cfg.Attendance.CheckinPerMinute}),
		leave.New(leaveService, validate, guard),
		journal.New(journalService, validate, guard, cfg.Journal.ExportPerMinute),
		teachingschedule.New(teachingScheduleService, validate, guard),
		teachingassignment.New(teachingAssignmentService, validate, guard),
		learningdoc.New(learningDocService, validate, guard),
		auditlog.New(auditService, guard),
		platform.New(platform.NewService(platform.NewRepository(db), tx, clk, auditRec), validate, guard),
	}
	for _, m := range modules {
		m.RegisterRoutes(api)
	}
	return jobs
}
