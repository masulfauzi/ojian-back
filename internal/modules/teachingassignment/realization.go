package teachingassignment

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// Status kecocokan jadwal mengajar terhadap tugas mengajar.
const (
	ScheduleMatch       = "match"
	ScheduleUnscheduled = "unscheduled" // ditugaskan, belum ada di jadwal
	ScheduleUnder       = "under"       // JP terjadwal per minggu kurang dari JP ditugaskan
	ScheduleOver        = "over"        // JP terjadwal per minggu lebih dari JP ditugaskan
	ScheduleUnassigned  = "unassigned"  // terjadwal tanpa tugas mengajar
)

// Triple adalah guru × kelas × mapel.
type Triple struct {
	TeacherID, ClassID, SubjectID uuid.UUID
}

// PairTotal adalah total JP satu guru × kelas × mapel dari jurnal (JP terlaksana) atau jadwal
// mengajar (JP per minggu), beserta nama untuk laporan.
type PairTotal struct {
	TeacherID   uuid.UUID
	ClassID     uuid.UUID
	SubjectID   uuid.UUID
	Hours       int
	Meetings    int
	TeacherName string
	ClassName   string
	GradeLevel  int16
	SubjectCode string
	SubjectName string
}

func (p PairTotal) key() Triple { return Triple{p.TeacherID, p.ClassID, p.SubjectID} }

// RealizationRow adalah hasil hitung satu tugas mengajar.
type RealizationRow struct {
	Assignment *AssignmentRow
	Planned    float64
	Realized   int
	Meetings   int
	Percent    float64
	Scheduled  int
	Schedule   string
}

// Mismatch adalah ketidakcocokan jadwal mengajar (per minggu) terhadap tugas mengajar.
type Mismatch struct {
	Pair      PairTotal // nama dari tugas atau jadwal
	Assigned  int
	Scheduled int
	Status    string
}

func round1(f float64) float64 { return math.Round(f*10) / 10 }

// EffectiveWeeks = hari sekolah efektif / hari sekolah per minggu (satu desimal).
func EffectiveWeeks(days, perWeek int) float64 {
	if perWeek <= 0 || days <= 0 {
		return 0
	}
	return round1(float64(days) / float64(perWeek))
}

func scheduleStatus(assigned, scheduled int) string {
	switch {
	case scheduled == 0:
		return ScheduleUnscheduled
	case scheduled < assigned:
		return ScheduleUnder
	case scheduled > assigned:
		return ScheduleOver
	}
	return ScheduleMatch
}

// Realize menghitung realisasi per tugas mengajar: rencana = JP/minggu × minggu efektif, terlaksana
// = jumlah JP jurnal (jam akhir - jam awal + 1). Mengembalikan juga ketidakcocokan jadwal (termasuk
// jadwal tanpa tugas) dan jurnal tanpa tugas mengajar.
func Realize(assignments []AssignmentRow, journals, schedules []PairTotal, weeks float64) ([]RealizationRow, []Mismatch, []PairTotal) {
	jm := make(map[Triple]PairTotal, len(journals))
	for _, j := range journals {
		jm[j.key()] = j
	}
	sm := make(map[Triple]PairTotal, len(schedules))
	for _, s := range schedules {
		sm[s.key()] = s
	}
	assigned := make(map[Triple]bool, len(assignments))
	rows := make([]RealizationRow, 0, len(assignments))
	mismatches := []Mismatch{}
	for i := range assignments {
		a := &assignments[i]
		k := Triple{a.TeacherID, a.ClassID, a.SubjectID}
		assigned[k] = true
		r := RealizationRow{Assignment: a, Planned: round1(float64(a.HoursPerWeek) * weeks)}
		if j, ok := jm[k]; ok {
			r.Realized, r.Meetings = j.Hours, j.Meetings
		}
		if r.Planned > 0 {
			r.Percent = round1(float64(r.Realized) * 100 / r.Planned)
		}
		r.Scheduled = sm[k].Hours
		r.Schedule = scheduleStatus(int(a.HoursPerWeek), r.Scheduled)
		if r.Schedule != ScheduleMatch {
			mismatches = append(mismatches, Mismatch{Pair: PairTotal{TeacherID: a.TeacherID, ClassID: a.ClassID,
				SubjectID: a.SubjectID, TeacherName: a.TeacherName, ClassName: a.ClassName, GradeLevel: a.GradeLevel,
				SubjectCode: a.SubjectCode, SubjectName: a.SubjectName}, Assigned: int(a.HoursPerWeek),
				Scheduled: r.Scheduled, Status: r.Schedule})
		}
		rows = append(rows, r)
	}
	for _, s := range schedules {
		if !assigned[s.key()] {
			mismatches = append(mismatches, Mismatch{Pair: s, Scheduled: s.Hours, Status: ScheduleUnassigned})
		}
	}
	unassigned := []PairTotal{}
	for _, j := range journals {
		if !assigned[j.key()] {
			unassigned = append(unassigned, j)
		}
	}
	byName := func(a, b PairTotal) bool {
		if a.TeacherName != b.TeacherName {
			return a.TeacherName < b.TeacherName
		}
		if a.SubjectName != b.SubjectName {
			return a.SubjectName < b.SubjectName
		}
		return a.ClassName < b.ClassName
	}
	sort.SliceStable(mismatches, func(i, j int) bool { return byName(mismatches[i].Pair, mismatches[j].Pair) })
	sort.SliceStable(unassigned, func(i, j int) bool { return byName(unassigned[i], unassigned[j]) })
	return rows, mismatches, unassigned
}

func pairRefs(p PairTotal) (TeacherRef, ClassRef, SubjectRef) {
	return TeacherRef{ID: p.TeacherID, Name: p.TeacherName}, ClassRef{ID: p.ClassID, Name: p.ClassName, GradeLevel: p.GradeLevel},
		SubjectRef{ID: p.SubjectID, Code: p.SubjectCode, Name: p.SubjectName}
}

// Realization: laporan realisasi vs rencana JP per tugas mengajar pada semester kerja sampai
// tanggal until (bawaan hari ini, dibatasi rentang semester), serta kecocokan jadwal mengajar.
// teacherID nil = semua guru.
func (s *Service) realization(ctx context.Context, schoolID uuid.UUID, teacherID *uuid.UUID, untilRaw, semQ, semH string) (*RealizationResponse, error) {
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	school, err := s.repo.School(ctx, schoolID)
	if err != nil {
		return nil, internal(err)
	}
	until := date.Of(s.clock.Now().In(location(school.Timezone)))
	if untilRaw != "" {
		if until, err = date.Parse(untilRaw); err != nil {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "until", Message: "format tanggal harus YYYY-MM-DD"}})
		}
	}
	if until.After(sem.EndDate) {
		until = sem.EndDate
	}
	days, perWeek := 0, 0
	if !until.Before(sem.StartDate) {
		if days, perWeek, err = s.repo.SchoolDays(ctx, schoolID, sem.StartDate, until); err != nil {
			return nil, apperror.Internal(err)
		}
	}
	weeks := EffectiveWeeks(days, perWeek)
	assignments, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: sem.ID, TeacherID: teacherID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	journals, err := s.repo.JournalTotals(ctx, schoolID, sem.ID, until, teacherID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	schedules, err := s.repo.ScheduleTotals(ctx, schoolID, sem.ID, teacherID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	rows, mismatches, unassigned := Realize(assignments, journals, schedules, weeks)

	res := &RealizationResponse{Semester: semRef(sem), Until: until, EffectiveDays: days, DaysPerWeek: perWeek,
		EffectiveWeeks: weeks, Items: make([]RealizationItem, 0, len(rows)),
		ScheduleMismatches: make([]ScheduleMismatchItem, 0, len(mismatches)),
		UnassignedJournals: make([]UnassignedJournalItem, 0, len(unassigned))}
	for _, r := range rows {
		a := r.Assignment
		res.Summary.PlannedHours += r.Planned
		res.Summary.RealizedHours += r.Realized
		res.Items = append(res.Items, RealizationItem{AssignmentID: a.ID,
			Teacher: TeacherRef{ID: a.TeacherID, Name: a.TeacherName, Username: a.TeacherUsername},
			Class:   ClassRef{ID: a.ClassID, Name: a.ClassName, GradeLevel: a.GradeLevel},
			Subject: SubjectRef{ID: a.SubjectID, Code: a.SubjectCode, Name: a.SubjectName}, Role: a.Role,
			HoursPerWeek: a.HoursPerWeek, PlannedHours: r.Planned, RealizedHours: r.Realized, Meetings: r.Meetings,
			Percent: r.Percent, ScheduledHoursPerWeek: r.Scheduled, ScheduleStatus: r.Schedule})
	}
	res.Summary.Assignments = len(rows)
	res.Summary.PlannedHours = round1(res.Summary.PlannedHours)
	if res.Summary.PlannedHours > 0 {
		res.Summary.Percent = round1(float64(res.Summary.RealizedHours) * 100 / res.Summary.PlannedHours)
	}
	for _, m := range mismatches {
		t, c, sb := pairRefs(m.Pair)
		res.ScheduleMismatches = append(res.ScheduleMismatches, ScheduleMismatchItem{Teacher: t, Class: c, Subject: sb,
			AssignedHoursPerWeek: m.Assigned, ScheduledHoursPerWeek: m.Scheduled, Status: m.Status})
	}
	for _, j := range unassigned {
		t, c, sb := pairRefs(j)
		res.UnassignedJournals = append(res.UnassignedJournals, UnassignedJournalItem{Teacher: t, Class: c, Subject: sb,
			RealizedHours: j.Hours, Meetings: j.Meetings})
	}
	res.Summary.ScheduleMismatches, res.Summary.UnassignedJournals = len(mismatches), len(unassigned)
	return res, nil
}

// Realization untuk pengelola (teaching_assignments.view): semua guru atau satu guru (teacher_id).
func (s *Service) Realization(ctx context.Context, actor identity.Identity, schoolParam, teacherID *uuid.UUID, until, semQ, semH string) (*RealizationResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	return s.realization(ctx, schoolID, teacherID, until, semQ, semH)
}

// MyRealization: realisasi tugas mengajar guru yang login.
func (s *Service) MyRealization(ctx context.Context, actor identity.Identity, until, semQ, semH string) (*RealizationResponse, error) {
	schoolID, err := mine(actor)
	if err != nil {
		return nil, err
	}
	return s.realization(ctx, schoolID, &actor.UserID, until, semQ, semH)
}

func location(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil || name == "" {
		loc, _ = time.LoadLocation("Asia/Jakarta")
	}
	return loc
}
