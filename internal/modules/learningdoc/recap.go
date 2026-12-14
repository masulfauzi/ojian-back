package learningdoc

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

type recap struct {
	sem   *semesterctx.Semester
	loc   *time.Location
	today date.Date
	obs   []Obligation
	res   *CompletenessResponse
}

func (s *Service) recap(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*recap, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	loc, err := s.location(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	today := date.Of(s.clock.Now().In(loc))
	obs, _, err := s.obligations(ctx, schoolID, sem.ID, nil)
	if err != nil {
		return nil, err
	}
	school, teachers, subjects, types := Completeness(obs, today)
	res := &CompletenessResponse{Semester: semRef(sem), Today: today, School: school,
		ByTeacher: make([]TeacherCompleteness, 0, len(teachers)), BySubject: make([]SubjectCompleteness, 0, len(subjects)),
		ByDocType: make([]DocTypeCompleteness, 0, len(types))}
	for _, g := range teachers {
		res.ByTeacher = append(res.ByTeacher, TeacherCompleteness{Teacher: TeacherRef{ID: g.ID, Name: g.Name, Username: g.Extra},
			Counts: g.Counts})
	}
	for _, g := range subjects {
		res.BySubject = append(res.BySubject, SubjectCompleteness{Subject: SubjectRef{ID: g.ID, Code: g.Extra, Name: g.Name},
			Counts: g.Counts})
	}
	rules := map[uuid.UUID]TypeRule{}
	for _, o := range obs {
		rules[o.DocTypeID] = o.Rule
	}
	for _, g := range types {
		r := rules[g.ID]
		res.ByDocType = append(res.ByDocType, DocTypeCompleteness{DocType: typeRef(&r.Type), DueDate: r.DueDate, Counts: g.Counts})
	}
	return &recap{sem: sem, loc: loc, today: today, obs: obs, res: res}, nil
}

// Completeness: rekap kelengkapan perangkat wajib semester kerja per guru, per mapel, per jenis,
// dan sekolah; termasuk jumlah yang lewat batas waktu.
func (s *Service) Completeness(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*CompletenessResponse, error) {
	r, err := s.recap(ctx, actor, schoolParam, semQ, semH)
	if err != nil {
		return nil, err
	}
	return r.res, nil
}

var statusLabel = map[string]string{StatusPending: "Belum", StatusSubmitted: "Diajukan", StatusRevision: "Revisi",
	StatusApproved: "Diterima"}

// ExportCompleteness membuat rekap kelengkapan (.xlsx): Ringkasan, Per Guru, Per Mapel, Per Jenis, Rincian.
func (s *Service) ExportCompleteness(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*File, error) {
	r, err := s.recap(ctx, actor, schoolParam, semQ, semH)
	if err != nil {
		return nil, err
	}
	f := excelize.NewFile()
	defer f.Close()
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	head, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"EBEEF2"}}})
	title := []string{"REKAP KELENGKAPAN PERANGKAT PEMBELAJARAN", "Semester " + r.sem.Label(), "Per tanggal " + r.today.String()}

	sheet := func(name string, headers []string, widths []float64) (string, int) {
		if f.GetSheetName(0) == "Sheet1" {
			_ = f.SetSheetName("Sheet1", name)
		} else {
			_, _ = f.NewSheet(name)
		}
		for i, t := range title {
			cell := "A" + strconv.Itoa(i+1)
			_ = f.SetCellStr(name, cell, t)
			_ = f.SetCellStyle(name, cell, cell, bold)
		}
		row := len(title) + 2
		for i, h := range headers {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = f.SetCellStr(name, col+strconv.Itoa(row), h)
			_ = f.SetColWidth(name, col, col, widths[i])
		}
		last, _ := excelize.ColumnNumberToName(len(headers))
		_ = f.SetCellStyle(name, "A"+strconv.Itoa(row), last+strconv.Itoa(row), head)
		return name, row + 1
	}
	countHeaders := []string{"Wajib", "Belum", "Diajukan", "Revisi", "Diterima", "Lewat Batas", "% Diterima", "% Progres"}
	countWidths := []float64{8, 8, 10, 8, 10, 12, 11, 11}
	writeCounts := func(sh string, row, col int, c Counts) {
		vals := []float64{float64(c.Required), float64(c.Pending), float64(c.Submitted), float64(c.Revision),
			float64(c.Approved), float64(c.Overdue), c.CompletionPercent, c.ProgressPercent}
		for i, v := range vals {
			cell, _ := excelize.CoordinatesToCellName(col+i, row)
			_ = f.SetCellValue(sh, cell, v)
		}
	}

	sh, row := sheet("Ringkasan", append([]string{"Cakupan"}, countHeaders...), append([]float64{20}, countWidths...))
	_ = f.SetCellStr(sh, "A"+strconv.Itoa(row), "Sekolah")
	writeCounts(sh, row, 2, r.res.School)

	sh, row = sheet("Per Guru", append([]string{"No", "Nama Guru", "Username/NIP"}, countHeaders...),
		append([]float64{5, 30, 22}, countWidths...))
	for i, g := range r.res.ByTeacher {
		_ = f.SetCellInt(sh, "A"+strconv.Itoa(row+i), i+1)
		_ = f.SetCellStr(sh, "B"+strconv.Itoa(row+i), g.Teacher.Name)
		_ = f.SetCellStr(sh, "C"+strconv.Itoa(row+i), g.Teacher.Username)
		writeCounts(sh, row+i, 4, g.Counts)
	}

	sh, row = sheet("Per Mapel", append([]string{"No", "Kode", "Mata Pelajaran"}, countHeaders...),
		append([]float64{5, 10, 30}, countWidths...))
	for i, g := range r.res.BySubject {
		_ = f.SetCellInt(sh, "A"+strconv.Itoa(row+i), i+1)
		_ = f.SetCellStr(sh, "B"+strconv.Itoa(row+i), g.Subject.Code)
		_ = f.SetCellStr(sh, "C"+strconv.Itoa(row+i), g.Subject.Name)
		writeCounts(sh, row+i, 4, g.Counts)
	}

	sh, row = sheet("Per Jenis", append([]string{"No", "Kode", "Jenis Perangkat", "Batas Waktu"}, countHeaders...),
		append([]float64{5, 12, 30, 12}, countWidths...))
	for i, g := range r.res.ByDocType {
		_ = f.SetCellInt(sh, "A"+strconv.Itoa(row+i), i+1)
		_ = f.SetCellStr(sh, "B"+strconv.Itoa(row+i), g.DocType.Code)
		_ = f.SetCellStr(sh, "C"+strconv.Itoa(row+i), g.DocType.Name)
		if g.DueDate != nil {
			_ = f.SetCellStr(sh, "D"+strconv.Itoa(row+i), g.DueDate.String())
		}
		writeCounts(sh, row+i, 5, g.Counts)
	}

	sh, row = sheet("Rincian", []string{"No", "Nama Guru", "Mata Pelajaran", "Tingkat", "Kelas", "Jenis Perangkat", "Wajib",
		"Batas Waktu", "Status", "Lewat Batas", "Versi", "Diajukan", "Catatan Peninjau"},
		[]float64{5, 28, 24, 8, 18, 28, 7, 12, 10, 11, 7, 18, 40})
	for i := range r.obs {
		o := &r.obs[i]
		n := strconv.Itoa(row + i)
		classes := o.ClassName
		if o.Rule.Type.Scope != ScopeClass {
			classes = strings.Join(o.Classes, ", ")
		}
		yes := func(b bool) string {
			if b {
				return "Ya"
			}
			return "Tidak"
		}
		vals := []any{i + 1, o.Teacher.TeacherName, o.SubjectName, int(o.GradeLevel), classes, o.Rule.Type.Name,
			yes(o.Rule.Type.IsRequired), "", statusLabel[o.Status()], yes(o.Overdue(r.today)), 0, "", ""}
		if o.Rule.DueDate != nil {
			vals[7] = o.Rule.DueDate.String()
		}
		if sub := o.Submission; sub != nil {
			vals[10] = sub.Version
			if sub.SubmittedAt != nil {
				vals[11] = sub.SubmittedAt.In(r.loc).Format("2006-01-02 15:04")
			}
			if sub.ReviewNote != nil {
				vals[12] = *sub.ReviewNote
			}
		}
		for j, v := range vals {
			col, _ := excelize.ColumnNumberToName(j + 1)
			_ = f.SetCellValue(sh, col+n, v)
		}
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, apperror.Internal(err)
	}
	return &File{Filename: "rekap-perangkat-" + strings.ReplaceAll(r.sem.Label(), "/", "-") + ".xlsx",
		ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Data: buf.Bytes()}, nil
}
