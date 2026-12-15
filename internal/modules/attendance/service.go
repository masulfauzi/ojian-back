package attendance

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Kode error presensi (issue-presensi.md, tabel kode error).
const (
	CodeNotSchoolDay       apperror.Code = "NOT_SCHOOL_DAY"
	CodeNoClass            apperror.Code = "NO_CLASS"
	CodeNotOpen            apperror.Code = "ATTENDANCE_NOT_OPEN"
	CodeClosed             apperror.Code = "ATTENDANCE_CLOSED"
	CodeLocationRequired   apperror.Code = "LOCATION_REQUIRED"
	CodeLocationInaccurate apperror.Code = "LOCATION_INACCURATE"
	CodeOutsideGeofence    apperror.Code = "OUTSIDE_GEOFENCE"
	CodeSelfieRequired     apperror.Code = "SELFIE_REQUIRED"
)

// Kode menu untuk aturan data yang bergantung pada hak akses role aktif.
const (
	menuRecords = "attendance_records"
	menuReports = "attendance_reports"
)

func unprocessable(code apperror.Code, msg string) error {
	return apperror.Coded(code, http.StatusUnprocessableEntity, msg)
}

// SelfieStore menyimpan selfie lewat modul media (pipeline: buang EXIF, perkecil, hash).
type SelfieStore interface {
	StoreSelfie(ctx context.Context, in SelfieInput) (uuid.UUID, error)
	SignedURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error)
}

// SelfieInput adalah foto presensi yang belum diproses.
type SelfieInput struct {
	SchoolID, StudentID, UploadedBy uuid.UUID
	Date                            time.Time
	Data                            []byte
	Size                            int64
	ExpiresAt                       time.Time
}

// PermissionChecker memeriksa hak akses role aktif pada menu (aturan data wali kelas).
type PermissionChecker interface {
	HasPermission(ctx context.Context, roleID uuid.UUID, menuCode, action string) (bool, error)
}

type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi aturan presensi. Waktu selalu dari Clock dan ditafsirkan menurut schools.timezone.
type Service struct {
	repo  Repository
	media SelfieStore
	perms PermissionChecker
	tx    Transactor
	clock clock.Clock
}

func NewService(repo Repository, media SelfieStore, perms PermissionChecker, tx Transactor, clk clock.Clock) *Service {
	return &Service{repo: repo, media: media, perms: perms, tx: tx, clock: clk}
}

var locations sync.Map

func loadLocation(name string) *time.Location {
	if v, ok := locations.Load(name); ok {
		return v.(*time.Location)
	}
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc, _ = time.LoadLocation("Asia/Jakarta")
	}
	locations.Store(name, loc)
	return loc
}

// schoolCtx adalah keadaan sekolah pada saat permintaan: zona waktu, waktu sekarang, tanggal lokal.
type schoolCtx struct {
	ID    uuid.UUID
	Loc   *time.Location
	Now   time.Time
	Today date.Date
}

func (s *Service) school(ctx context.Context, schoolID uuid.UUID) (*schoolCtx, error) {
	tz, err := s.repo.Timezone(ctx, schoolID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Sekolah tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	loc := loadLocation(tz)
	now := s.clock.Now()
	return &schoolCtx{ID: schoolID, Loc: loc, Now: now, Today: date.Of(now.In(loc))}, nil
}

func (s *Service) settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error) {
	st, err := s.repo.Settings(ctx, schoolID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Pengaturan presensi sekolah belum ada")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return st, nil
}

// schoolDay mengembalikan semester bila d adalah hari sekolah.
func (s *Service) schoolDay(ctx context.Context, schoolID uuid.UUID, d date.Date) (*uuid.UUID, error) {
	days, err := s.repo.SchoolDays(ctx, schoolID, d, d)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if len(days) == 0 {
		return nil, nil
	}
	return &days[0].SemesterID, nil
}

func (s *Service) currentStudent(ctx context.Context, actor identity.Identity) (*StudentRef, error) {
	st, err := s.repo.StudentByUser(ctx, actor.UserID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.Forbidden("Presensi hanya untuk akun siswa aktif")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return st, nil
}

// ---- siswa ----

// Today mengembalikan keadaan presensi hari ini untuk siswa yang login.
func (s *Service) Today(ctx context.Context, actor identity.Identity) (*TodayResponse, error) {
	st, err := s.currentStudent(ctx, actor)
	if err != nil {
		return nil, err
	}
	sc, err := s.school(ctx, st.SchoolID)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, st.SchoolID)
	if err != nil {
		return nil, err
	}
	res := &TodayResponse{Date: sc.Today, RequireSelfie: set.RequireSelfie, GeofenceMode: set.GeofenceMode,
		ServerTime: sc.Now.In(sc.Loc),
		Window:     WindowView{OpensAt: set.OpensAt.String(), OnTimeUntil: set.OnTimeUntil.String(), ClosesAt: set.ClosesAt.String()}}

	sem, err := s.schoolDay(ctx, st.SchoolID, sc.Today)
	if err != nil {
		return nil, err
	}
	if sem == nil {
		res.State = "not_school_day"
		return res, nil
	}
	res.IsSchoolDay = true
	state, _ := Evaluate(sc.Now, sc.Loc, windowOf(set))
	switch state {
	case StateNotOpen:
		res.State = "not_open"
	case StateClosed:
		res.State = "closed"
	default:
		res.State = "open"
	}

	rec, err := s.repo.Record(ctx, st.ID, sc.Today)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, apperror.Internal(err)
	}
	if rec != nil {
		switch rec.Status {
		case StatusPresent, StatusLate:
			res.State, res.Record = "done", toRecordView(rec, sc.Loc)
		case StatusAbsent:
			res.State, res.Record = "closed", toRecordView(rec, sc.Loc)
		default: // izin/sakit: siswa tetap boleh presensi bila masih dalam jendela
			res.Record = toRecordView(rec, sc.Loc)
			if rec.LeaveRequestID != nil {
				if l, err := s.repo.LeaveOf(ctx, *rec.LeaveRequestID); err == nil {
					res.Leave = &LeaveView{ID: l.ID, LeaveType: l.LeaveType, StartDate: l.StartDate, EndDate: l.EndDate}
				}
			}
		}
	}
	return res, nil
}

// CheckIn mencatat presensi selfie (urutan pemeriksaan issue-presensi.md). Idempoten: siswa yang
// sudah presensi menerima data yang ada dengan already_checked_in = true.
func (s *Service) CheckIn(ctx context.Context, actor identity.Identity, in CheckInInput) (*CheckInResponse, error) {
	// 1. siswa aktif
	st, err := s.currentStudent(ctx, actor)
	if err != nil {
		return nil, err
	}
	sc, err := s.school(ctx, st.SchoolID)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, st.SchoolID)
	if err != nil {
		return nil, err
	}
	// 2. hari sekolah (tanggal lokal sekolah), sekaligus semester hari itu
	sem, err := s.schoolDay(ctx, st.SchoolID, sc.Today)
	if err != nil {
		return nil, err
	}
	if sem == nil {
		return nil, unprocessable(CodeNotSchoolDay, "Hari ini bukan hari sekolah")
	}
	// 3. keanggotaan kelas pada semester itu
	class, err := s.repo.ClassOf(ctx, st.ID, *sem)
	if errors.Is(err, ErrNotFound) {
		return nil, unprocessable(CodeNoClass, "Anda belum terdaftar di kelas pada semester ini; hubungi admin")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	// 4. jendela waktu
	state, late := Evaluate(sc.Now, sc.Loc, windowOf(set))
	switch state {
	case StateNotOpen:
		return nil, unprocessable(CodeNotOpen, "Presensi belum dibuka (mulai "+set.OpensAt.String()+")")
	case StateClosed:
		return nil, unprocessable(CodeClosed, "Presensi sudah ditutup ("+set.ClosesAt.String()+")")
	}
	// 5. sudah presensi → kembalikan yang ada
	if rec, err := s.repo.Record(ctx, st.ID, sc.Today); err == nil && (rec.Status == StatusPresent || rec.Status == StatusLate) {
		return checkInResponse(rec, sc.Loc, true), nil
	} else if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, apperror.Internal(err)
	}

	row := CheckInRow{SchoolID: st.SchoolID, StudentID: st.ID, SemesterID: *sem, ClassID: class.ID, Date: sc.Today,
		Status: state, CheckedInAt: sc.Now, IP: optional(in.IP), UserAgent: optional(truncate(in.UserAgent, 300))}
	if state == StateLate {
		lm := int16(late)
		row.LateMinutes = &lm
	}
	// 6. lokasi (tidak disimpan sama sekali bila geofence nonaktif)
	if set.GeofenceMode != GeofenceOff {
		if err := applyGeofence(set, in, &row); err != nil {
			return nil, err
		}
	}
	// 7. selfie
	if len(in.Selfie) == 0 && set.RequireSelfie {
		return nil, unprocessable(CodeSelfieRequired, "Foto selfie wajib dilampirkan")
	}
	if len(in.Selfie) > 0 {
		mediaID, err := s.media.StoreSelfie(ctx, SelfieInput{SchoolID: st.SchoolID, StudentID: st.ID, UploadedBy: actor.UserID,
			Date: sc.Today.Time, Data: in.Selfie, Size: in.SelfieSize,
			ExpiresAt: sc.Now.Add(time.Duration(set.SelfieRetentionDays) * 24 * time.Hour)})
		if err != nil {
			return nil, err
		}
		row.SelfieMediaID = &mediaID
	}
	// 8. catat (query 9.1); kalah balapan → kembalikan baris yang ada
	rec, err := s.repo.CheckIn(ctx, row)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if rec == nil {
		existing, err := s.repo.Record(ctx, st.ID, sc.Today)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		return checkInResponse(existing, sc.Loc, true), nil
	}
	return checkInResponse(rec, sc.Loc, false), nil
}

func applyGeofence(set *Settings, in CheckInInput, row *CheckInRow) error {
	if in.Latitude == nil || in.Longitude == nil || in.Accuracy == nil {
		return unprocessable(CodeLocationRequired, "Lokasi wajib dikirim (izinkan akses lokasi di perangkat)")
	}
	if *in.Latitude < -90 || *in.Latitude > 90 || *in.Longitude < -180 || *in.Longitude > 180 || *in.Accuracy < 0 {
		return apperror.Validation([]apperror.FieldError{{Field: "latitude", Message: "koordinat tidak valid"}})
	}
	if *in.Accuracy > float64(set.MaxGPSAccuracyM) {
		return unprocessable(CodeLocationInaccurate, fmt.Sprintf(
			"Akurasi lokasi %.0f m terlalu rendah (maksimal %d m); coba di tempat terbuka", *in.Accuracy, set.MaxGPSAccuracyM))
	}
	dist := int(math.Round(Haversine(*in.Latitude, *in.Longitude, *set.Latitude, *set.Longitude)))
	within := dist <= *set.GeofenceRadiusM
	if !within && set.GeofenceMode == GeofenceEnforce {
		return unprocessable(CodeOutsideGeofence, fmt.Sprintf(
			"Anda berada %d m dari sekolah, di luar radius %d m", dist, *set.GeofenceRadiusM))
	}
	acc := math.Round(*in.Accuracy*10) / 10
	row.Latitude, row.Longitude, row.AccuracyM = in.Latitude, in.Longitude, &acc
	row.DistanceM, row.WithinGeofence = &dist, &within
	return nil
}

// Monthly adalah rekap bulanan siswa yang login (query 9.6).
func (s *Service) Monthly(ctx context.Context, actor identity.Identity, month string) (*MonthlyResponse, error) {
	st, err := s.currentStudent(ctx, actor)
	if err != nil {
		return nil, err
	}
	return s.monthlyFor(ctx, st, month, false)
}

func (s *Service) monthlyFor(ctx context.Context, st *StudentRef, month string, withStudent bool) (*MonthlyResponse, error) {
	sc, err := s.school(ctx, st.SchoolID)
	if err != nil {
		return nil, err
	}
	from, to, err := monthRange(month, sc.Today)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.Monthly(ctx, st.SchoolID, st.ID, from, to)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &MonthlyResponse{Month: from.Format("2006-01"), Days: make([]MonthlyDay, 0, len(rows))}
	for _, r := range rows {
		if r.Date.After(sc.Today) && r.Status == nil {
			continue // hari mendatang tidak ditampilkan
		}
		status := r.Status
		if status == nil && r.Date.Before(sc.Today) {
			if r.NotRequired {
				continue // sebelum sekolah/siswa terdaftar: bukan alpa dan tidak dihitung
			}
			a := StatusAbsent // hari lalu tanpa baris dihitung alpa
			status = &a
		}
		res.Days = append(res.Days, MonthlyDay{Date: r.Date, Status: status, Source: r.Source,
			CheckedInAt: inLoc(r.CheckedInAt, sc.Loc), LateMinutes: r.LateMinutes})
		if status == nil {
			continue // hari ini dan belum presensi: tidak dihitung
		}
		res.Summary.SchoolDays++
		switch *status {
		case StatusPresent:
			res.Summary.Present++
		case StatusLate:
			res.Summary.Late++
		case StatusExcused:
			res.Summary.Excused++
		case StatusSick:
			res.Summary.Sick++
		case StatusAbsent:
			res.Summary.Absent++
		}
	}
	res.Summary.AttendancePercent = percent(res.Summary.Present+res.Summary.Late, res.Summary.SchoolDays)
	if withStudent {
		res.Student = &StudentView{ID: st.ID, Name: st.Name, NIS: st.NIS}
	}
	return res, nil
}

// ---- helper ----

// monthRange membaca "YYYY-MM" (kosong = bulan berjalan menurut tanggal lokal sekolah).
func monthRange(month string, today date.Date) (date.Date, date.Date, error) {
	if strings.TrimSpace(month) == "" {
		month = today.Format("2006-01")
	}
	t, err := time.Parse("2006-01", month)
	if err != nil {
		return date.Date{}, date.Date{}, apperror.Validation([]apperror.FieldError{{Field: "month", Message: "format bulan harus YYYY-MM"}})
	}
	from := date.Of(t)
	return from, date.Of(t.AddDate(0, 1, -1)), nil
}

func percent(n, total int) float64 {
	if total == 0 {
		return 0
	}
	return math.Round(float64(n)*1000/float64(total)) / 10
}

func toRecordView(r *Record, loc *time.Location) *RecordView {
	return &RecordView{Date: r.AttendanceDate, Status: r.Status, Source: r.Source, CheckedInAt: inLoc(r.CheckedInAt, loc),
		LateMinutes: r.LateMinutes, WithinGeofence: r.WithinGeofence}
}

func checkInResponse(r *Record, loc *time.Location, already bool) *CheckInResponse {
	res := &CheckInResponse{Date: r.AttendanceDate, Status: r.Status, LateMinutes: r.LateMinutes,
		WithinGeofence: r.WithinGeofence, AlreadyCheckedIn: already}
	if r.CheckedInAt != nil {
		res.CheckedInAt = r.CheckedInAt.In(loc)
	}
	return res
}

func inLoc(t *time.Time, loc *time.Location) *time.Time {
	if t == nil {
		return nil
	}
	v := t.In(loc)
	return &v
}

func optional(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
