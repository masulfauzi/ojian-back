package attendance

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/enrolment"
)

var (
	ErrNotFound = errors.New("data presensi tidak ditemukan")
	ErrInvalid  = errors.New("data presensi tidak valid")
)

// CheckInRow adalah parameter query 9.1.
type CheckInRow struct {
	SchoolID, StudentID, SemesterID, ClassID uuid.UUID
	Date                                     date.Date
	Status                                   string
	LateMinutes                              *int16
	CheckedInAt                              time.Time
	SelfieMediaID                            *uuid.UUID
	Latitude, Longitude, AccuracyM           *float64
	DistanceM                                *int
	WithinGeofence                           *bool
	IP, UserAgent                            *string
}

type DailyFilter struct {
	SchoolID   uuid.UUID
	SemesterID uuid.UUID
	Date       date.Date
	ClassID    *uuid.UUID
	Status     string
	Search     string
	Offset     int
	Limit      int
}

// Repository adalah satu-satunya pemakai GORM untuk tabel attendance_settings,
// attendance_records, attendance_record_logs, dan attendance_day_closures. Tabel modul lain
// (schools, students, users, classes, class_students, semesters, leave_requests) hanya dibaca.
// Tanggal "hari ini" selalu dikirim sebagai parameter (zona waktu sekolah), bukan now()/CURRENT_DATE.
type Repository interface {
	Timezone(ctx context.Context, schoolID uuid.UUID) (string, error)
	Settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error)
	UpdateSettings(ctx context.Context, s *Settings) error
	StudentByUser(ctx context.Context, userID uuid.UUID) (*StudentRef, error)
	StudentByID(ctx context.Context, schoolID, studentID uuid.UUID) (*StudentRef, error)
	SchoolDays(ctx context.Context, schoolID uuid.UUID, from, to date.Date) ([]SchoolDay, error)
	ClassOf(ctx context.Context, studentID, semesterID uuid.UUID) (*ClassRef, error)
	ClassByID(ctx context.Context, schoolID, classID uuid.UUID) (*ClassRef, error)
	Record(ctx context.Context, studentID uuid.UUID, d date.Date) (*Record, error)
	LeaveOf(ctx context.Context, leaveID uuid.UUID) (*LeaveRef, error)
	// CheckIn menjalankan query 9.1; nil bila siswa sudah punya baris selain izin hari itu.
	CheckIn(ctx context.Context, r CheckInRow) (*Record, error)
	Monthly(ctx context.Context, schoolID, studentID uuid.UUID, from, to date.Date) ([]DayRow, error)

	Daily(ctx context.Context, f DailyFilter) ([]DailyRow, int64, error)
	SaveManual(ctx context.Context, r *Record) error
	DeleteRecord(ctx context.Context, studentID uuid.UUID, d date.Date) error
	IsClosed(ctx context.Context, schoolID uuid.UUID, d date.Date) (bool, error)
	AddLogs(ctx context.Context, logs []Log) error
	Unassigned(ctx context.Context, schoolID, semesterID uuid.UUID) ([]UnassignedRow, error)
	ClassSummary(ctx context.Context, schoolID, semesterID uuid.UUID, d date.Date, classIDs []uuid.UUID) ([]ClassSummaryRow, error)
	ClassReport(ctx context.Context, schoolID, semesterID, classID uuid.UUID, from, to, today date.Date) ([]ClassReportRow, error)
	HomeroomClasses(ctx context.Context, schoolID, userID, semesterID uuid.UUID) ([]uuid.UUID, error)
	// SemesterAt: semester sekolah yang rentangnya memuat tanggal d (tanpa melihat hari libur).
	SemesterAt(ctx context.Context, schoolID uuid.UUID, d date.Date) (*uuid.UUID, error)
	// SemesterForMonth: semester (opsional dalam satu tahun pelajaran) yang beririsan dengan rentang;
	// bila dua, dipilih yang mulai paling akhir.
	SemesterForMonth(ctx context.Context, schoolID uuid.UUID, academicYearID *uuid.UUID, from, to date.Date) (*uuid.UUID, error)
	// ResetToAbsent mengganti baris menjadi alpa sistem (hapus pada hari yang sudah ditutup). false bila
	// siswa belum wajib presensi hari itu: baris tidak diubah dan harus dihapus oleh pemanggil.
	ResetToAbsent(ctx context.Context, studentID uuid.UUID, d date.Date) (bool, error)

	// CloseTargets: pasangan (sekolah, tanggal) yang perlu ditutup pada waktu now (susulan 14 hari).
	CloseTargets(ctx context.Context, now time.Time, grace time.Duration) ([]CloseTarget, error)
	// CloseDay menutup satu hari (idempoten) dan membuat baris alpa; mengembalikan jumlahnya.
	CloseDay(ctx context.Context, schoolID uuid.UUID, d date.Date) (int, bool, error)

	ApplyLeave(ctx context.Context, in ApplyLeaveInput, status string) ([]LeaveDay, error)
	RevokeLeave(ctx context.Context, leaveID uuid.UUID) ([]LeaveDay, error)
}

type gormRepository struct{ db *gorm.DB }

func NewRepository(db *gorm.DB) Repository { return &gormRepository{db: db} }

// conn memakai transaksi dari context bila ada (lihat database.Transactor).
func (r *gormRepository) conn(ctx context.Context) *gorm.DB { return database.Conn(ctx, r.db) }

func scanOne[T any](res *gorm.DB, v *T) (*T, error) {
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return v, nil
}

func (r *gormRepository) Timezone(ctx context.Context, schoolID uuid.UUID) (string, error) {
	var row struct{ Timezone string }
	_, err := scanOne(r.conn(ctx).Raw(`SELECT timezone FROM schools WHERE id = ? AND deleted_at IS NULL`, schoolID).Scan(&row), &row)
	return row.Timezone, err
}

func (r *gormRepository) Settings(ctx context.Context, schoolID uuid.UUID) (*Settings, error) {
	var s Settings
	return scanOne(r.conn(ctx).Where("school_id = ?", schoolID).Limit(1).Find(&s), &s)
}

func (r *gormRepository) UpdateSettings(ctx context.Context, s *Settings) error {
	res := r.conn(ctx).Model(&Settings{}).Where("school_id = ?", s.SchoolID).Updates(map[string]any{
		"work_days": s.WorkDays, "opens_at": s.OpensAt, "on_time_until": s.OnTimeUntil, "closes_at": s.ClosesAt,
		"require_selfie": s.RequireSelfie, "geofence_mode": s.GeofenceMode, "latitude": s.Latitude,
		"longitude": s.Longitude, "geofence_radius_m": s.GeofenceRadiusM, "max_gps_accuracy_m": s.MaxGPSAccuracyM,
		"selfie_retention_days": s.SelfieRetentionDays, "leave_proof_required": s.LeaveProofRequired,
		"leave_max_days": s.LeaveMaxDays, "leave_backdate_days": s.LeaveBackdateDays,
	})
	if errors.Is(res.Error, gorm.ErrCheckConstraintViolated) {
		return ErrInvalid
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

const studentSelect = `SELECT s.id, s.school_id, s.user_id, u.name, s.nis
	FROM students s JOIN users u ON u.id = s.user_id
	WHERE s.status = 'active' AND s.deleted_at IS NULL`

func (r *gormRepository) StudentByUser(ctx context.Context, userID uuid.UUID) (*StudentRef, error) {
	var s StudentRef
	return scanOne(r.conn(ctx).Raw(studentSelect+` AND s.user_id = ?`, userID).Scan(&s), &s)
}

func (r *gormRepository) StudentByID(ctx context.Context, schoolID, studentID uuid.UUID) (*StudentRef, error) {
	var s StudentRef
	return scanOne(r.conn(ctx).Raw(`SELECT s.id, s.school_id, s.user_id, u.name, s.nis
		FROM students s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.school_id = ? AND s.deleted_at IS NULL`, studentID, schoolID).Scan(&s), &s)
}

func (r *gormRepository) SchoolDays(ctx context.Context, schoolID uuid.UUID, from, to date.Date) ([]SchoolDay, error) {
	rows := []SchoolDay{}
	err := r.conn(ctx).Raw(`SELECT school_date, sem_id FROM school_days(?, ?::date, ?::date) ORDER BY school_date`,
		schoolID, from, to).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ClassOf(ctx context.Context, studentID, semesterID uuid.UUID) (*ClassRef, error) {
	var c ClassRef
	return scanOne(r.conn(ctx).Raw(`SELECT c.id, c.name, c.homeroom_user_id, c.academic_year_id
		FROM class_students cs JOIN classes c ON c.id = cs.class_id
		WHERE cs.student_id = ? AND cs.semester_id = ?`, studentID, semesterID).Scan(&c), &c)
}

func (r *gormRepository) ClassByID(ctx context.Context, schoolID, classID uuid.UUID) (*ClassRef, error) {
	var c ClassRef
	return scanOne(r.conn(ctx).Raw(`SELECT id, name, homeroom_user_id, academic_year_id FROM classes
		WHERE id = ? AND school_id = ?`, classID, schoolID).Scan(&c), &c)
}

func (r *gormRepository) Record(ctx context.Context, studentID uuid.UUID, d date.Date) (*Record, error) {
	var rec Record
	return scanOne(r.conn(ctx).Where("student_id = ? AND attendance_date = ?", studentID, d).Limit(1).Find(&rec), &rec)
}

func (r *gormRepository) LeaveOf(ctx context.Context, leaveID uuid.UUID) (*LeaveRef, error) {
	var l LeaveRef
	return scanOne(r.conn(ctx).Raw(`SELECT id, leave_type, start_date, end_date FROM leave_requests WHERE id = ?`,
		leaveID).Scan(&l), &l)
}

func (r *gormRepository) CheckIn(ctx context.Context, in CheckInRow) (*Record, error) {
	var out struct {
		Status      string
		CheckedInAt time.Time
		LateMinutes *int16
	}
	// Query 9.1; checked_in_at dari Clock (parameter), bukan now().
	res := r.conn(ctx).Raw(`
		INSERT INTO attendance_records
		    (school_id, student_id, attendance_date, semester_id, class_id, status, source,
		     checked_in_at, late_minutes, selfie_media_id,
		     latitude, longitude, accuracy_m, distance_m, within_geofence, ip_address, user_agent)
		VALUES
		    (?, ?, ?::date, ?, ?, ?, 'selfie',
		     ?, ?, ?,
		     ?, ?, ?, ?, ?, ?::inet, ?)
		ON CONFLICT (student_id, attendance_date) DO UPDATE
		   SET status = EXCLUDED.status,
		       source = 'selfie',
		       leave_request_id = NULL,
		       checked_in_at = EXCLUDED.checked_in_at,
		       late_minutes = EXCLUDED.late_minutes,
		       selfie_media_id = EXCLUDED.selfie_media_id,
		       latitude = EXCLUDED.latitude, longitude = EXCLUDED.longitude,
		       accuracy_m = EXCLUDED.accuracy_m, distance_m = EXCLUDED.distance_m,
		       within_geofence = EXCLUDED.within_geofence,
		       ip_address = EXCLUDED.ip_address, user_agent = EXCLUDED.user_agent
		   WHERE attendance_records.source = 'leave'
		RETURNING status, checked_in_at, late_minutes`,
		in.SchoolID, in.StudentID, in.Date, in.SemesterID, in.ClassID, in.Status,
		in.CheckedInAt, in.LateMinutes, in.SelfieMediaID,
		in.Latitude, in.Longitude, in.AccuracyM, in.DistanceM, in.WithinGeofence, in.IP, in.UserAgent).Scan(&out)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, nil
	}
	return r.Record(ctx, in.StudentID, in.Date)
}

func (r *gormRepository) Monthly(ctx context.Context, schoolID, studentID uuid.UUID, from, to date.Date) ([]DayRow, error) {
	// Query 9.6 tanpa penurunan status; status hari lalu tanpa baris dihitung di service. not_required:
	// siswa belum wajib presensi (atau tidak berkelas) pada hari itu.
	rows := []DayRow{}
	err := r.conn(ctx).Raw(`
		SELECT sd.school_date AS date, ar.status, ar.source, ar.checked_in_at, ar.late_minutes,
		       NOT COALESCE(cs.student_id IS NOT NULL AND sd.school_date >= `+enrolment.RequiredSince+`, false) AS not_required
		FROM school_days(?, ?::date, ?::date) sd
		JOIN students s ON s.id = ?
		JOIN schools sc ON sc.id = s.school_id
		LEFT JOIN class_students cs ON cs.student_id = s.id AND cs.semester_id = sd.sem_id
		LEFT JOIN attendance_records ar
		       ON ar.student_id = s.id AND ar.attendance_date = sd.school_date
		ORDER BY sd.school_date`, schoolID, from, to, studentID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) Daily(ctx context.Context, f DailyFilter) ([]DailyRow, int64, error) {
	// Query 9.7 dengan filter status, pencarian, dan paginasi.
	where := `s.school_id = @school AND cs.semester_id = @semester
		AND (CAST(@class AS uuid) IS NULL OR cs.class_id = @class)`
	args := map[string]any{"school": f.SchoolID, "semester": f.SemesterID, "date": f.Date, "class": f.ClassID}
	switch f.Status {
	case "":
	case "none":
		where += ` AND ar.status IS NULL`
	default:
		where += ` AND ar.status = @status`
		args["status"] = f.Status
	}
	if f.Search != "" {
		where += ` AND (u.name ILIKE @search OR s.nis ILIKE @search)`
		args["search"] = "%" + f.Search + "%"
	}
	from := `
		FROM class_students cs
		JOIN students s ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		JOIN users u    ON u.id = s.user_id
		JOIN classes c  ON c.id = cs.class_id
		LEFT JOIN attendance_records ar
		       ON ar.student_id = s.id AND ar.attendance_date = CAST(@date AS date)
		WHERE ` + where
	var total int64
	if err := r.conn(ctx).Raw(`SELECT count(*) `+from, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []DailyRow{}
	if total == 0 {
		return rows, 0, nil
	}
	args["limit"], args["offset"] = f.Limit, f.Offset
	err := r.conn(ctx).Raw(`
		SELECT s.id AS student_id, s.nis, u.name, c.id AS class_id, c.name AS class_name,
		       ar.status, ar.source, ar.checked_in_at, ar.late_minutes, ar.within_geofence,
		       ar.selfie_media_id IS NOT NULL AS has_selfie `+from+`
		ORDER BY c.name, u.name
		LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error
	return rows, total, err
}

func (r *gormRepository) SaveManual(ctx context.Context, rec *Record) error {
	err := r.conn(ctx).Exec(`
		INSERT INTO attendance_records
		    (school_id, student_id, attendance_date, semester_id, class_id, status, source, late_minutes, note)
		VALUES (?, ?, ?::date, ?, ?, ?, 'admin', ?, ?)
		ON CONFLICT (student_id, attendance_date) DO UPDATE
		   SET status = EXCLUDED.status, source = 'admin', leave_request_id = NULL,
		       late_minutes = EXCLUDED.late_minutes, note = EXCLUDED.note,
		       semester_id = EXCLUDED.semester_id, class_id = EXCLUDED.class_id`,
		rec.SchoolID, rec.StudentID, rec.AttendanceDate, rec.SemesterID, rec.ClassID, rec.Status,
		rec.LateMinutes, rec.Note).Error
	if errors.Is(err, gorm.ErrCheckConstraintViolated) {
		return ErrInvalid
	}
	return err
}

func (r *gormRepository) DeleteRecord(ctx context.Context, studentID uuid.UUID, d date.Date) error {
	res := r.conn(ctx).Where("student_id = ? AND attendance_date = ?", studentID, d).Delete(&Record{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) IsClosed(ctx context.Context, schoolID uuid.UUID, d date.Date) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("attendance_day_closures").
		Where("school_id = ? AND attendance_date = ?", schoolID, d).Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) AddLogs(ctx context.Context, logs []Log) error {
	if len(logs) == 0 {
		return nil
	}
	return r.conn(ctx).Omit("id", "created_at").Create(&logs).Error
}

func (r *gormRepository) Unassigned(ctx context.Context, schoolID, semesterID uuid.UUID) ([]UnassignedRow, error) {
	rows := []UnassignedRow{}
	err := r.conn(ctx).Raw(`
		SELECT s.id AS student_id, s.nis, s.nisn, u.name
		FROM students s JOIN users u ON u.id = s.user_id
		WHERE s.school_id = ? AND s.status = 'active' AND s.deleted_at IS NULL
		  AND NOT EXISTS (SELECT 1 FROM class_students cs WHERE cs.student_id = s.id AND cs.semester_id = ?)
		ORDER BY u.name`, schoolID, semesterID).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ClassSummary(ctx context.Context, schoolID, semesterID uuid.UUID, d date.Date, classIDs []uuid.UUID) ([]ClassSummaryRow, error) {
	// Query 9.8; classIDs nil = semua kelas (admin), terisi = kelas perwalian (guru).
	q := `
		SELECT c.id AS class_id, c.name AS class_name, count(*) AS total,
		       count(*) FILTER (WHERE ar.status = 'present') AS present,
		       count(*) FILTER (WHERE ar.status = 'late')    AS late,
		       count(*) FILTER (WHERE ar.status = 'excused') AS excused,
		       count(*) FILTER (WHERE ar.status = 'sick')    AS sick,
		       count(*) FILTER (WHERE ar.status = 'absent')  AS absent,
		       count(*) FILTER (WHERE ar.status IS NULL)     AS not_yet
		FROM class_students cs
		JOIN students s ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		JOIN classes c  ON c.id = cs.class_id
		LEFT JOIN attendance_records ar
		       ON ar.student_id = s.id AND ar.attendance_date = ?::date
		WHERE s.school_id = ? AND cs.semester_id = ?`
	args := []any{d, schoolID, semesterID}
	if classIDs != nil {
		if len(classIDs) == 0 {
			return []ClassSummaryRow{}, nil
		}
		q += ` AND c.id IN ?`
		args = append(args, classIDs)
	}
	rows := []ClassSummaryRow{}
	err := r.conn(ctx).Raw(q+` GROUP BY c.id, c.name ORDER BY c.name`, args...).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) ClassReport(ctx context.Context, schoolID, semesterID, classID uuid.UUID, from, to, today date.Date) ([]ClassReportRow, error) {
	// Query 9.9. Penyesuaian: tanggal hari ini sebagai parameter, dan hari sekolah dibatasi pada
	// semester kelas itu (sd.sem_id) agar hari dari semester lain tidak terhitung alpa. Hari tanpa baris
	// sebelum siswa wajib presensi tidak dihitung, sehingga school_days bisa berbeda antar siswa.
	rows := []ClassReportRow{}
	err := r.conn(ctx).Raw(`
		WITH days AS (
		    SELECT sd.school_date
		    FROM school_days(@school, CAST(@from AS date), CAST(@to AS date)) sd
		    WHERE sd.sem_id = @semester
		      AND (sd.school_date < CAST(@today AS date)
		           OR EXISTS (SELECT 1 FROM attendance_records x
		                      WHERE x.class_id = @class AND x.attendance_date = sd.school_date))
		)
		SELECT s.id AS student_id, s.nis, u.name,
		       count(*) FILTER (WHERE st.status = 'present') AS present,
		       count(*) FILTER (WHERE st.status = 'late')    AS late,
		       count(*) FILTER (WHERE st.status = 'excused') AS excused,
		       count(*) FILTER (WHERE st.status = 'sick')    AS sick,
		       count(*) FILTER (WHERE st.status = 'absent')  AS absent,
		       count(st.status)                              AS school_days
		FROM class_students cs
		JOIN students s ON s.id = cs.student_id AND s.status = 'active' AND s.deleted_at IS NULL
		JOIN schools sc ON sc.id = s.school_id
		JOIN users u    ON u.id = s.user_id
		LEFT JOIN days d ON true
		LEFT JOIN attendance_records ar
		       ON ar.student_id = s.id AND ar.attendance_date = d.school_date
		CROSS JOIN LATERAL (
		    SELECT COALESCE(ar.status, CASE WHEN d.school_date >= `+enrolment.RequiredSince+` THEN 'absent' END) AS status
		) st
		WHERE cs.class_id = @class AND cs.semester_id = @semester
		GROUP BY s.id, s.nis, u.name
		ORDER BY u.name`, map[string]any{"school": schoolID, "from": from, "to": to, "semester": semesterID,
		"class": classID, "today": today}).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) HomeroomClasses(ctx context.Context, schoolID, userID, semesterID uuid.UUID) ([]uuid.UUID, error) {
	rows := []struct{ ID uuid.UUID }{}
	err := r.conn(ctx).Raw(`
		SELECT c.id FROM classes c
		JOIN semesters sm ON sm.id = ? AND sm.academic_year_id = c.academic_year_id
		WHERE c.school_id = ? AND c.homeroom_user_id = ?`, semesterID, schoolID, userID).Scan(&rows).Error
	out := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out, err
}

func (r *gormRepository) CloseTargets(ctx context.Context, now time.Time, grace time.Duration) ([]CloseTarget, error) {
	// Query job penutupan dari issue, dengan now dari Clock (parameter) menggantikan now(). Hanya hari
	// setelah tanggal pendaftaran sekolah (zona waktu sekolah): hari pendaftaran sendiri tidak ditutup
	// karena sekolah bisa mendaftar saat jendela presensi sudah berjalan atau lewat.
	rows := []CloseTarget{}
	err := r.conn(ctx).Raw(`
		SELECT s.id AS school_id, d.day::date AS attendance_date
		FROM schools s
		JOIN attendance_settings a ON a.school_id = s.id
		CROSS JOIN LATERAL generate_series(
		        ((CAST(@now AS timestamptz) AT TIME ZONE s.timezone)::date - 14)::timestamp,
		        (CAST(@now AS timestamptz) AT TIME ZONE s.timezone)::date::timestamp,
		        interval '1 day') AS d(day)
		WHERE s.is_active AND s.deleted_at IS NULL
		  AND d.day::date > (s.created_at AT TIME ZONE s.timezone)::date
		  AND (d.day::date < (CAST(@now AS timestamptz) AT TIME ZONE s.timezone)::date
		       OR (CAST(@now AS timestamptz) AT TIME ZONE s.timezone)::time
		          >= a.closes_at + make_interval(secs => @grace))
		  AND NOT EXISTS (SELECT 1 FROM attendance_day_closures c
		                  WHERE c.school_id = s.id AND c.attendance_date = d.day::date)
		  AND EXISTS (SELECT 1 FROM school_days(s.id, d.day::date, d.day::date))
		ORDER BY 2, 1`, map[string]any{"now": now, "grace": grace.Seconds()}).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) CloseDay(ctx context.Context, schoolID uuid.UUID, d date.Date) (int, bool, error) {
	generated, closedNow := 0, false
	err := r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		var ins []struct{ One int }
		if err := tx.Raw(`INSERT INTO attendance_day_closures (school_id, attendance_date)
			VALUES (?, ?::date) ON CONFLICT DO NOTHING RETURNING 1 AS one`, schoolID, d).Scan(&ins).Error; err != nil {
			return err
		}
		if len(ins) == 0 {
			return nil // sudah ditutup instance lain
		}
		closedNow = true
		var day []SchoolDay
		if err := tx.Raw(`SELECT school_date, sem_id FROM school_days(?, ?::date, ?::date)`, schoolID, d, d).
			Scan(&day).Error; err != nil {
			return err
		}
		if len(day) == 0 {
			return nil
		}
		// Query 9.5, hanya siswa yang sudah wajib presensi pada tanggal itu.
		res := tx.Exec(`
			INSERT INTO attendance_records
			    (school_id, student_id, attendance_date, semester_id, class_id, status, source)
			SELECT s.school_id, s.id, ?::date, cs.semester_id, cs.class_id, 'absent', 'system'
			FROM students s
			JOIN schools sc ON sc.id = s.school_id
			JOIN class_students cs ON cs.student_id = s.id AND cs.semester_id = ?
			WHERE s.school_id = ?
			  AND s.status = 'active'
			  AND s.deleted_at IS NULL
			  AND ?::date >= `+enrolment.RequiredSince+`
			ON CONFLICT (student_id, attendance_date) DO NOTHING`, d, day[0].SemesterID, schoolID, d)
		if res.Error != nil {
			return res.Error
		}
		generated = int(res.RowsAffected)
		return tx.Exec(`UPDATE attendance_day_closures SET absent_generated = ? WHERE school_id = ? AND attendance_date = ?::date`,
			generated, schoolID, d).Error
	})
	return generated, closedNow, err
}

func (r *gormRepository) ApplyLeave(ctx context.Context, in ApplyLeaveInput, status string) ([]LeaveDay, error) {
	// Query 9.3. old_status ditangkap lewat CTE agar riwayat mencatat absent → izin.
	rows := []LeaveDay{}
	err := r.conn(ctx).Raw(`
		WITH prev AS (
		    SELECT attendance_date, status FROM attendance_records
		    WHERE student_id = @student AND attendance_date BETWEEN CAST(@from AS date) AND CAST(@to AS date)
		), up AS (
		    INSERT INTO attendance_records
		        (school_id, student_id, attendance_date, semester_id, class_id, status, source, leave_request_id)
		    SELECT @school, @student, sd.school_date, sd.sem_id, cs.class_id, @status, 'leave', @leave
		    FROM school_days(@school, CAST(@from AS date), CAST(@to AS date)) sd
		    JOIN class_students cs ON cs.student_id = @student AND cs.semester_id = sd.sem_id
		    ON CONFLICT (student_id, attendance_date) DO UPDATE
		       SET status = EXCLUDED.status,
		           source = 'leave',
		           leave_request_id = EXCLUDED.leave_request_id,
		           checked_in_at = NULL, late_minutes = NULL
		       WHERE attendance_records.status = 'absent'
		    RETURNING attendance_date, xmax = 0 AS inserted
		)
		SELECT up.attendance_date, up.inserted, prev.status AS old_status
		FROM up LEFT JOIN prev ON prev.attendance_date = up.attendance_date
		ORDER BY up.attendance_date`, map[string]any{"school": in.SchoolID, "student": in.StudentID,
		"from": in.StartDate, "to": in.EndDate, "status": status, "leave": in.LeaveID}).Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) RevokeLeave(ctx context.Context, leaveID uuid.UUID) ([]LeaveDay, error) {
	db := r.conn(ctx)
	rows := []LeaveDay{}
	// Catat keadaan sebelum diubah: status lama, apakah hari sudah ditutup, dan apakah siswa wajib
	// presensi hari itu.
	if err := db.Raw(`
		SELECT ar.attendance_date, ar.status AS old_status,
		       EXISTS (SELECT 1 FROM attendance_day_closures c
		               WHERE c.school_id = ar.school_id AND c.attendance_date = ar.attendance_date) AS closed,
		       `+enrolment.RecordRequired+` AS required
		FROM attendance_records ar WHERE ar.leave_request_id = ?
		ORDER BY ar.attendance_date`, leaveID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	// Query 9.4: hari yang sudah ditutup menjadi alpa, lalu sisanya (belum ditutup, atau siswa belum
	// wajib presensi) dihapus.
	if err := db.Exec(`
		UPDATE attendance_records ar
		SET status = 'absent', source = 'system', leave_request_id = NULL
		WHERE ar.leave_request_id = ?
		  AND `+enrolment.RecordRequired+`
		  AND EXISTS (
		      SELECT 1 FROM attendance_day_closures c
		      WHERE c.school_id = ar.school_id AND c.attendance_date = ar.attendance_date
		  )`, leaveID).Error; err != nil {
		return nil, err
	}
	if err := db.Exec(`DELETE FROM attendance_records WHERE leave_request_id = ?`, leaveID).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *gormRepository) SemesterAt(ctx context.Context, schoolID uuid.UUID, d date.Date) (*uuid.UUID, error) {
	rows := []struct{ ID uuid.UUID }{}
	err := r.conn(ctx).Raw(`SELECT id FROM semesters WHERE school_id = ? AND ?::date BETWEEN start_date AND end_date`,
		schoolID, d).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0].ID, nil
}

func (r *gormRepository) SemesterForMonth(ctx context.Context, schoolID uuid.UUID, academicYearID *uuid.UUID, from, to date.Date) (*uuid.UUID, error) {
	rows := []struct{ ID uuid.UUID }{}
	err := r.conn(ctx).Raw(`
		SELECT id FROM semesters
		WHERE school_id = ? AND start_date <= ?::date AND end_date >= ?::date
		  AND (CAST(? AS uuid) IS NULL OR academic_year_id = ?)
		ORDER BY start_date DESC LIMIT 1`, schoolID, to, from, academicYearID, academicYearID).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0].ID, nil
}

func (r *gormRepository) ResetToAbsent(ctx context.Context, studentID uuid.UUID, d date.Date) (bool, error) {
	res := r.conn(ctx).Exec(`
		UPDATE attendance_records ar
		SET status = 'absent', source = 'system', leave_request_id = NULL, checked_in_at = NULL,
		    late_minutes = NULL, note = NULL
		WHERE ar.student_id = ? AND ar.attendance_date = ?::date
		  AND `+enrolment.RecordRequired, studentID, d)
	return res.RowsAffected > 0, res.Error
}
