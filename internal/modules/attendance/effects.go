package attendance

import (
	"context"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// ApplyLeave mewujudkan izin yang disetujui menjadi baris presensi (query 9.3) dan mencatatnya di
// riwayat. Dipanggil modul leave di dalam transaksi persetujuan. Hari present/late tidak diubah.
func (s *Service) ApplyLeave(ctx context.Context, in ApplyLeaveInput) (int, error) {
	status := StatusExcused
	if in.LeaveType == "sick" {
		status = StatusSick
	}
	days, err := s.repo.ApplyLeave(ctx, in, status)
	if err != nil {
		return 0, err
	}
	reason := "Izin disetujui (" + in.LeaveID.String() + ")"
	logs := make([]Log, 0, len(days))
	for _, d := range days {
		var old *string
		if !d.Inserted {
			old = d.OldStatus
		}
		logs = append(logs, Log{SchoolID: in.SchoolID, StudentID: in.StudentID, AttendanceDate: d.AttendanceDate,
			Action: ActionLeave, OldStatus: old, NewStatus: strPtr(status), Reason: reason, ChangedBy: in.ActorID})
	}
	if err := s.repo.AddLogs(ctx, logs); err != nil {
		return 0, err
	}
	return len(days), nil
}

// RevokeLeave membatalkan dampak izin (query 9.4): hari yang sudah ditutup menjadi alpa; hari yang
// belum ditutup, atau sebelum siswa wajib presensi, dihapus. Dipanggil di dalam transaksi pembatalan.
func (s *Service) RevokeLeave(ctx context.Context, in RevokeLeaveInput) (int, error) {
	days, err := s.repo.RevokeLeave(ctx, in.LeaveID)
	if err != nil {
		return 0, err
	}
	reason := "Izin dibatalkan (" + in.LeaveID.String() + "): " + in.Reason
	logs := make([]Log, 0, len(days))
	for _, d := range days {
		var newStatus *string
		if d.Closed && d.Required {
			newStatus = strPtr(StatusAbsent)
		}
		logs = append(logs, Log{SchoolID: in.SchoolID, StudentID: in.StudentID, AttendanceDate: d.AttendanceDate,
			Action: ActionLeave, OldStatus: d.OldStatus, NewStatus: newStatus, Reason: reason, ChangedBy: in.ActorID})
	}
	if err := s.repo.AddLogs(ctx, logs); err != nil {
		return 0, err
	}
	return len(days), nil
}

// LeaveRules mengembalikan aturan pengajuan izin dan tanggal lokal hari ini untuk modul leave.
func (s *Service) LeaveRules(ctx context.Context, schoolID uuid.UUID) (*LeaveSettings, date.Date, error) {
	sc, err := s.school(ctx, schoolID)
	if err != nil {
		return nil, date.Date{}, err
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, date.Date{}, err
	}
	return &LeaveSettings{ProofRequired: set.LeaveProofRequired, MaxDays: int(set.LeaveMaxDays),
		BackdateDays: int(set.LeaveBackdateDays), Timezone: sc.Loc.String()}, sc.Today, nil
}

// CountSchoolDays menghitung hari sekolah dalam rentang (dipakai validasi pengajuan izin).
func (s *Service) CountSchoolDays(ctx context.Context, schoolID uuid.UUID, from, to date.Date) (int, error) {
	days, err := s.repo.SchoolDays(ctx, schoolID, from, to)
	if err != nil {
		return 0, apperror.Internal(err)
	}
	return len(days), nil
}

func strPtr(s string) *string { return &s }
