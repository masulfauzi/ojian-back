package attendance

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// canViewAll menentukan cakupan REKAP: pemegang attendance_records.view (admin presensi, admin
// sekolah) dan Kepala Sekolah melihat seluruh sekolah. Selain itu (guru dengan attendance_reports.view)
// dibatasi kelas perwaliannya. Data harian, selfie, dan lokasi tetap butuh attendance_records.view.
func (s *Service) canViewAll(ctx context.Context, actor identity.Identity) (bool, error) {
	if actor.IsPrincipal() {
		return true, nil
	}
	ok, err := s.perms.HasPermission(ctx, actor.RoleID, menuRecords, "view")
	if err != nil {
		return false, apperror.Internal(err)
	}
	return ok, nil
}

func (s *Service) scope(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) (*schoolCtx, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	return s.school(ctx, schoolID)
}

func parseDate(field, raw string, fallback date.Date) (date.Date, error) {
	if strings.TrimSpace(raw) == "" {
		return fallback, nil
	}
	d, err := date.Parse(raw)
	if err != nil {
		return date.Date{}, apperror.Validation([]apperror.FieldError{{Field: field, Message: "format tanggal harus YYYY-MM-DD"}})
	}
	return d, nil
}

// Records adalah daftar presensi harian seluruh siswa berkelas (query 9.7). Izin: attendance_records.view.
func (s *Service) Records(ctx context.Context, actor identity.Identity, q RecordsQuery) ([]DailyItem, pagination.Meta, error) {
	sc, err := s.scope(ctx, actor, q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	d, err := parseDate("date", q.Date, sc.Today)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	switch q.Status {
	case "", "none", StatusPresent, StatusLate, StatusExcused, StatusSick, StatusAbsent:
	default:
		return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: "status",
			Message: "harus present, late, excused, sick, absent, atau none"}})
	}
	p := pagination.New(q.Page, q.Limit)
	sem, err := s.repo.SemesterAt(ctx, sc.ID, d)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	if sem == nil {
		return []DailyItem{}, pagination.NewMeta(p, 0), nil
	}
	rows, total, err := s.repo.Daily(ctx, DailyFilter{SchoolID: sc.ID, SemesterID: *sem, Date: d, ClassID: q.ClassID,
		Status: q.Status, Search: strings.TrimSpace(q.Search), Offset: p.Offset(), Limit: p.Limit})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]DailyItem, 0, len(rows))
	for _, r := range rows {
		out = append(out, DailyItem{StudentID: r.StudentID, NIS: r.NIS, Name: r.Name, ClassID: r.ClassID, ClassName: r.ClassName,
			Status: r.Status, Source: r.Source, CheckedInAt: inLoc(r.CheckedInAt, sc.Loc), LateMinutes: r.LateMinutes,
			WithinGeofence: r.WithinGeofence, HasSelfie: r.HasSelfie})
	}
	return out, pagination.NewMeta(p, total), nil
}

// correctionTarget memvalidasi tanggal koreksi manual: hari sekolah, tidak di masa depan.
func (s *Service) correctionTarget(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, studentID uuid.UUID, rawDate string) (*schoolCtx, date.Date, *ClassRef, uuid.UUID, error) {
	sc, err := s.scope(ctx, actor, schoolParam)
	if err != nil {
		return nil, date.Date{}, nil, uuid.Nil, err
	}
	if actor.IsPlatform() {
		// changed_by di riwayat memakai FK (user, sekolah); akun platform tidak terikat sekolah.
		return nil, date.Date{}, nil, uuid.Nil, apperror.Forbidden("Koreksi presensi hanya oleh pengguna sekolah")
	}
	d, err := date.Parse(rawDate)
	if err != nil {
		return nil, date.Date{}, nil, uuid.Nil, apperror.Validation([]apperror.FieldError{{Field: "date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	if d.After(sc.Today) {
		return nil, date.Date{}, nil, uuid.Nil, apperror.Validation([]apperror.FieldError{{Field: "date", Message: "tidak boleh setelah hari ini"}})
	}
	if _, err := s.repo.StudentByID(ctx, sc.ID, studentID); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, date.Date{}, nil, uuid.Nil, apperror.NotFound("Siswa tidak ditemukan")
		}
		return nil, date.Date{}, nil, uuid.Nil, apperror.Internal(err)
	}
	sem, err := s.schoolDay(ctx, sc.ID, d)
	if err != nil {
		return nil, date.Date{}, nil, uuid.Nil, err
	}
	if sem == nil {
		return nil, date.Date{}, nil, uuid.Nil, unprocessable(CodeNotSchoolDay, "Tanggal tersebut bukan hari sekolah")
	}
	class, err := s.repo.ClassOf(ctx, studentID, *sem)
	if errors.Is(err, ErrNotFound) {
		return nil, date.Date{}, nil, uuid.Nil, unprocessable(CodeNoClass, "Siswa belum terdaftar di kelas pada semester tersebut")
	}
	if err != nil {
		return nil, date.Date{}, nil, uuid.Nil, apperror.Internal(err)
	}
	return sc, d, class, *sem, nil
}

// Correct menambah atau mengubah presensi secara manual (source = admin), wajib beralasan, dan
// dicatat di riwayat. Menambah baris baru juga butuh hak attendance_records.create.
func (s *Service) Correct(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, studentID uuid.UUID, rawDate string, req CorrectionRequest) (*RecordView, error) {
	sc, d, class, sem, err := s.correctionTarget(ctx, actor, schoolParam, studentID, rawDate)
	if err != nil {
		return nil, err
	}
	var late *int16
	if req.Status == StatusLate {
		if req.LateMinutes == nil || *req.LateMinutes < 1 {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "late_minutes", Message: "wajib minimal 1 untuk status late"}})
		}
		late = req.LateMinutes
	}
	existing, err := s.repo.Record(ctx, studentID, d)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, apperror.Internal(err)
	}
	action, oldStatus := ActionCreate, (*string)(nil)
	if existing != nil {
		action, oldStatus = ActionUpdate, &existing.Status
	} else {
		ok, err := s.perms.HasPermission(ctx, actor.RoleID, menuRecords, "create")
		if err != nil {
			return nil, apperror.Internal(err)
		}
		if !ok {
			return nil, apperror.Forbidden("Anda tidak memiliki hak menambah presensi")
		}
	}
	rec := &Record{SchoolID: sc.ID, StudentID: studentID, AttendanceDate: d, SemesterID: sem, ClassID: class.ID,
		Status: req.Status, LateMinutes: late, Note: optional(req.Note)}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.SaveManual(ctx, rec); err != nil {
			return err
		}
		return s.repo.AddLogs(ctx, []Log{{SchoolID: sc.ID, StudentID: studentID, AttendanceDate: d, Action: action,
			OldStatus: oldStatus, NewStatus: strPtr(req.Status), Reason: strings.TrimSpace(req.Reason), ChangedBy: actor.UserID}})
	})
	if errors.Is(err, ErrInvalid) {
		return nil, apperror.BadRequest("Data presensi tidak valid")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	saved, err := s.repo.Record(ctx, studentID, d)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return toRecordView(saved, sc.Loc), nil
}

// Delete menghapus presensi. Pada hari yang sudah ditutup baris diganti alpa sistem (hari tetap
// punya baris); pada hari yang belum ditutup, atau sebelum siswa wajib presensi, baris benar-benar
// dihapus.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, studentID uuid.UUID, rawDate string, req DeleteRequest) error {
	sc, d, _, _, err := s.correctionTarget(ctx, actor, schoolParam, studentID, rawDate)
	if err != nil {
		return err
	}
	existing, err := s.repo.Record(ctx, studentID, d)
	if errors.Is(err, ErrNotFound) {
		return apperror.NotFound("Presensi tidak ditemukan")
	}
	if err != nil {
		return apperror.Internal(err)
	}
	closed, err := s.repo.IsClosed(ctx, sc.ID, d)
	if err != nil {
		return apperror.Internal(err)
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		var newStatus *string
		absent := false
		if closed {
			var err error
			if absent, err = s.repo.ResetToAbsent(ctx, studentID, d); err != nil {
				return err
			}
		}
		if absent {
			newStatus = strPtr(StatusAbsent)
		} else if err := s.repo.DeleteRecord(ctx, studentID, d); err != nil {
			return err
		}
		return s.repo.AddLogs(ctx, []Log{{SchoolID: sc.ID, StudentID: studentID, AttendanceDate: d, Action: ActionDelete,
			OldStatus: &existing.Status, NewStatus: newStatus, Reason: strings.TrimSpace(req.Reason), ChangedBy: actor.UserID}})
	})
	if err != nil {
		return apperror.Internal(err)
	}
	return nil
}

// SelfieURL mengembalikan URL bertanda tangan berumur pendek untuk selfie presensi. Izin:
// attendance_records.view (guru biasa tidak).
func (s *Service) SelfieURL(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, studentID uuid.UUID, rawDate string) (*SignedURLResponse, error) {
	sc, err := s.scope(ctx, actor, schoolParam)
	if err != nil {
		return nil, err
	}
	d, err := date.Parse(rawDate)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "date", Message: "format tanggal harus YYYY-MM-DD"}})
	}
	rec, err := s.repo.Record(ctx, studentID, d)
	if errors.Is(err, ErrNotFound) || (err == nil && rec.SchoolID != sc.ID) {
		return nil, apperror.NotFound("Presensi tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if rec.SelfieMediaID == nil {
		return nil, apperror.NotFound("Presensi ini tidak memiliki foto selfie")
	}
	url, exp, err := s.media.SignedURL(ctx, sc.ID, *rec.SelfieMediaID)
	if apperror.HasCode(err, apperror.CodeNotFound) {
		return nil, apperror.NotFound("Foto selfie sudah dihapus sesuai masa simpan")
	}
	if err != nil {
		return nil, err
	}
	return &SignedURLResponse{URL: url, ExpiresAt: exp}, nil
}

// Unassigned mengembalikan siswa aktif tanpa kelas pada semester hari ini (tidak bisa presensi dan
// tidak dibuatkan alpa).
func (s *Service) Unassigned(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) ([]UnassignedItem, error) {
	sc, err := s.scope(ctx, actor, schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.repo.SemesterAt(ctx, sc.ID, sc.Today)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := []UnassignedItem{}
	if sem == nil {
		return out, nil
	}
	rows, err := s.repo.Unassigned(ctx, sc.ID, *sem)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, r := range rows {
		out = append(out, UnassignedItem{StudentID: r.StudentID, NIS: r.NIS, NISN: r.NISN, Name: r.Name})
	}
	return out, nil
}

// SummaryToday adalah ringkasan per kelas hari ini (query 9.8). Guru hanya melihat kelas perwaliannya.
func (s *Service) SummaryToday(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) (*SummaryResponse, error) {
	sc, err := s.scope(ctx, actor, schoolParam)
	if err != nil {
		return nil, err
	}
	res := &SummaryResponse{Date: sc.Today, Classes: []ClassSummary{}}
	sem, err := s.schoolDay(ctx, sc.ID, sc.Today)
	if err != nil || sem == nil {
		return res, err
	}
	res.IsSchoolDay = true
	all, err := s.canViewAll(ctx, actor)
	if err != nil {
		return nil, err
	}
	var classIDs []uuid.UUID
	if !all {
		if classIDs, err = s.repo.HomeroomClasses(ctx, sc.ID, actor.UserID, *sem); err != nil {
			return nil, apperror.Internal(err)
		}
	}
	rows, err := s.repo.ClassSummary(ctx, sc.ID, *sem, sc.Today, classIDs)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, r := range rows {
		res.Classes = append(res.Classes, ClassSummary(r))
	}
	return res, nil
}

// ClassReport adalah rekap bulanan satu kelas (query 9.9) dengan pembatasan wali kelas.
func (s *Service) ClassReport(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, classID uuid.UUID, month string) (*ClassReportResponse, error) {
	sc, err := s.scope(ctx, actor, schoolParam)
	if err != nil {
		return nil, err
	}
	class, err := s.repo.ClassByID(ctx, sc.ID, classID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Kelas tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if err := s.requireHomeroom(ctx, actor, class); err != nil {
		return nil, err
	}
	from, to, err := monthRange(month, sc.Today)
	if err != nil {
		return nil, err
	}
	res := &ClassReportResponse{Month: from.Format("2006-01"), ClassID: class.ID, ClassName: class.Name, Students: []ClassReportItem{}}
	sem, err := s.repo.SemesterForMonth(ctx, sc.ID, &class.AcademicYearID, from, to)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if sem == nil {
		return res, nil
	}
	rows, err := s.repo.ClassReport(ctx, sc.ID, *sem, class.ID, from, to, sc.Today)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, r := range rows {
		res.Students = append(res.Students, ClassReportItem{StudentID: r.StudentID, NIS: r.NIS, Name: r.Name,
			Present: r.Present, Late: r.Late, Excused: r.Excused, Sick: r.Sick, Absent: r.Absent, SchoolDays: r.SchoolDays,
			AttendancePercent: percent(r.Present+r.Late, r.SchoolDays)})
	}
	return res, nil
}

// StudentReport adalah rekap bulanan satu siswa dengan pembatasan wali kelas.
func (s *Service) StudentReport(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, studentID uuid.UUID, month string) (*MonthlyResponse, error) {
	sc, err := s.scope(ctx, actor, schoolParam)
	if err != nil {
		return nil, err
	}
	st, err := s.repo.StudentByID(ctx, sc.ID, studentID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Siswa tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	from, to, err := monthRange(month, sc.Today)
	if err != nil {
		return nil, err
	}
	all, err := s.canViewAll(ctx, actor)
	if err != nil {
		return nil, err
	}
	var className string
	if sem, err := s.repo.SemesterForMonth(ctx, sc.ID, nil, from, to); err == nil && sem != nil {
		if c, err := s.repo.ClassOf(ctx, st.ID, *sem); err == nil {
			className = c.Name
			if !all && (c.HomeroomUserID == nil || *c.HomeroomUserID != actor.UserID) {
				return nil, forbiddenHomeroom()
			}
		} else if !all {
			return nil, forbiddenHomeroom()
		}
	} else if !all {
		return nil, forbiddenHomeroom()
	}
	res, err := s.monthlyFor(ctx, st, month, true)
	if err != nil {
		return nil, err
	}
	res.Student.ClassName = className
	return res, nil
}

func (s *Service) requireHomeroom(ctx context.Context, actor identity.Identity, class *ClassRef) error {
	all, err := s.canViewAll(ctx, actor)
	if err != nil || all {
		return err
	}
	if class.HomeroomUserID == nil || *class.HomeroomUserID != actor.UserID {
		return forbiddenHomeroom()
	}
	return nil
}

func forbiddenHomeroom() error {
	return apperror.Forbidden("Rekap hanya dapat dilihat oleh wali kelas siswa tersebut, Kepala Sekolah, atau admin presensi")
}

// ---- pengaturan ----

func (s *Service) GetSettings(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID) (*SettingsResponse, error) {
	sc, err := s.scope(ctx, actor, schoolParam)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, sc.ID)
	if err != nil {
		return nil, err
	}
	return toSettingsResponse(set, sc), nil
}

// UpdateSettings mengubah pengaturan presensi (zona waktu tidak diubah di sini). Perubahan jam
// berlaku untuk presensi berikutnya dan tidak mengubah status yang sudah tercatat.
func (s *Service) UpdateSettings(ctx context.Context, actor identity.Identity, req SettingsRequest) (*SettingsResponse, error) {
	sc, err := s.scope(ctx, actor, req.SchoolID)
	if err != nil {
		return nil, err
	}
	set, err := s.settings(ctx, sc.ID)
	if err != nil {
		return nil, err
	}
	var fields []apperror.FieldError
	times := map[string]*TimeOfDay{"opens_at": &set.OpensAt, "on_time_until": &set.OnTimeUntil, "closes_at": &set.ClosesAt}
	for field, raw := range map[string]string{"opens_at": req.OpensAt, "on_time_until": req.OnTimeUntil, "closes_at": req.ClosesAt} {
		t, err := ParseTimeOfDay(raw)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: field, Message: "format jam harus HH:MM"})
			continue
		}
		*times[field] = t
	}
	if len(fields) == 0 && !(set.OpensAt.Minutes < set.OnTimeUntil.Minutes && set.OnTimeUntil.Minutes <= set.ClosesAt.Minutes) {
		fields = append(fields, apperror.FieldError{Field: "on_time_until", Message: "harus opens_at < on_time_until <= closes_at"})
	}
	wd, err := WorkDays(req.WorkDays).Normalize()
	if err != nil {
		fields = append(fields, apperror.FieldError{Field: "work_days", Message: err.Error()})
	}
	if req.GeofenceMode != GeofenceOff && (req.Latitude == nil || req.Longitude == nil || req.GeofenceRadiusM == nil) {
		fields = append(fields, apperror.FieldError{Field: "geofence_mode", Message: "geofence membutuhkan latitude, longitude, dan geofence_radius_m"})
	}
	if len(fields) > 0 {
		return nil, apperror.Validation(fields)
	}
	set.WorkDays, set.RequireSelfie, set.GeofenceMode = wd, req.RequireSelfie, req.GeofenceMode
	set.Latitude, set.Longitude, set.GeofenceRadiusM = req.Latitude, req.Longitude, req.GeofenceRadiusM
	set.MaxGPSAccuracyM, set.SelfieRetentionDays = req.MaxGPSAccuracyM, req.SelfieRetentionDay
	set.LeaveProofRequired, set.LeaveMaxDays, set.LeaveBackdateDays = req.LeaveProofRequired, req.LeaveMaxDays, *req.LeaveBackdateDays
	if err := s.repo.UpdateSettings(ctx, set); err != nil {
		if errors.Is(err, ErrInvalid) {
			return nil, apperror.BadRequest("Pengaturan presensi tidak valid")
		}
		return nil, apperror.Internal(err)
	}
	return s.GetSettings(ctx, actor, &sc.ID)
}

func toSettingsResponse(set *Settings, sc *schoolCtx) *SettingsResponse {
	return &SettingsResponse{SchoolID: set.SchoolID, Timezone: sc.Loc.String(), WorkDays: set.WorkDays,
		OpensAt: set.OpensAt.String(), OnTimeUntil: set.OnTimeUntil.String(), ClosesAt: set.ClosesAt.String(),
		RequireSelfie: set.RequireSelfie, GeofenceMode: set.GeofenceMode, Latitude: set.Latitude, Longitude: set.Longitude,
		GeofenceRadiusM: set.GeofenceRadiusM, MaxGPSAccuracyM: set.MaxGPSAccuracyM, SelfieRetentionDays: set.SelfieRetentionDays,
		LeaveProofRequired: set.LeaveProofRequired, LeaveMaxDays: set.LeaveMaxDays, LeaveBackdateDays: set.LeaveBackdateDays,
		UpdatedAt: set.UpdatedAt.In(sc.Loc)}
}
