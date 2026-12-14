package teachingassignment

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"
	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/idtime"
	"github.com/masulfauzi/ojian-back/internal/shared/semesterctx"
)

const (
	xlsxType = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	pdfType  = "application/pdf"
)

// skLine adalah satu mapel yang diajar guru beserta kelas-kelasnya.
type skLine struct {
	Subject string
	Classes []string
	Hours   int
}

type skTeacher struct {
	Name      string
	NIP       string
	Lines     []skLine
	Teaching  int
	Duties    []string // "Wali Kelas X-1 (2 JP)"
	DutyHours float64
	Total     float64
}

// skDoc adalah isi lampiran SK pembagian tugas mengajar.
type skDoc struct {
	School        string
	Semester      string // "Ganjil"
	AcademicYear  string // "2026/2027"
	Number        string
	Date          string // "13 Juli 2026"
	City          string
	PrincipalName string
	PrincipalNIP  string
	Teachers      []skTeacher
	TotalTeaching int
}

var nipPattern = regexp.MustCompile(`^[0-9]{18}$`)

// nipOf: username dianggap NIP bila 18 digit (format NIP PNS); selain itu kosong.
func nipOf(username string) string {
	if nipPattern.MatchString(username) {
		return username
	}
	return ""
}

func loadLocation(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	return time.FixedZone("WIB", 7*3600)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// fmtHours menampilkan JP tanpa desimal bila bulat ("2", "1.5").
func fmtHours(h float64) string { return strconv.FormatFloat(RoundHours(h), 'f', -1, 64) }

func (s *Service) skData(ctx context.Context, schoolID uuid.UUID, sem *semesterctx.Semester, p SKParams) (*skDoc, error) {
	school, err := s.repo.School(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	set, err := s.settings(ctx, schoolID)
	if err != nil {
		return nil, err
	}
	loc := loadLocation(school.Timezone)
	day := s.clock.Now().In(loc)
	if p.Date != "" {
		t, err := time.ParseInLocation("2006-01-02", p.Date, loc)
		if err != nil {
			return nil, apperror.Validation([]apperror.FieldError{{Field: "sk_date", Message: "format tanggal YYYY-MM-DD"}})
		}
		day = t
	}
	doc := &skDoc{School: school.Name, Semester: sem.TermName(), AcademicYear: sem.AcademicYear,
		Number: firstNonEmpty(p.Number, "..................."), Date: idtime.ShortDate(day),
		City:          firstNonEmpty(p.City, deref(set.SKCity), deref(school.City)),
		PrincipalName: firstNonEmpty(p.PrincipalName, deref(set.PrincipalName), "..............................."),
		PrincipalNIP:  firstNonEmpty(p.PrincipalNIP, deref(set.PrincipalNIP))}

	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: sem.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	duties, err := s.repo.ListDuties(ctx, schoolID, sem.ID, nil)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	index := map[uuid.UUID]int{}
	teacher := func(id uuid.UUID, name, username string) *skTeacher {
		i, ok := index[id]
		if !ok {
			i = len(doc.Teachers)
			index[id] = i
			doc.Teachers = append(doc.Teachers, skTeacher{Name: name, NIP: nipOf(username)})
		}
		return &doc.Teachers[i]
	}
	// rows terurut nama guru, mapel, tingkat, kelas.
	for _, r := range rows {
		t := teacher(r.TeacherID, r.TeacherName, r.TeacherUsername)
		if n := len(t.Lines); n == 0 || t.Lines[n-1].Subject != r.SubjectName {
			t.Lines = append(t.Lines, skLine{Subject: r.SubjectName})
		}
		l := &t.Lines[len(t.Lines)-1]
		label := r.ClassName
		if r.Role == RoleTeam {
			label += "*"
		}
		l.Classes = append(l.Classes, label)
		l.Hours += int(r.HoursPerWeek)
		t.Teaching += int(r.HoursPerWeek)
		doc.TotalTeaching += int(r.HoursPerWeek)
	}
	for _, d := range duties {
		t := teacher(d.TeacherID, d.TeacherName, d.TeacherUsername)
		t.Duties = append(t.Duties, d.Name+" ("+fmtHours(d.EquivalentHours)+" JP)")
		t.DutyHours += d.EquivalentHours
	}
	for i := range doc.Teachers {
		t := &doc.Teachers[i]
		t.DutyHours = RoundHours(t.DutyHours)
		t.Total = RoundHours(float64(t.Teaching) + t.DutyHours)
	}
	return doc, nil
}

// ExportSK membuat lampiran SK Pembagian Tugas Mengajar (format xlsx atau pdf).
func (s *Service) ExportSK(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, format string, p SKParams, semQ, semH string) (*File, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	if format == "" {
		format = "pdf"
	}
	if format != "pdf" && format != "xlsx" {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "format", Message: "harus pdf atau xlsx"}})
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	doc, err := s.skData(ctx, schoolID, sem, p)
	if err != nil {
		return nil, err
	}
	name := sanitize("sk-pembagian-tugas-mengajar", sem.Label())
	if format == "xlsx" {
		data, err := buildSKWorkbook(doc)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		return &File{Filename: name + ".xlsx", ContentType: xlsxType, Data: data}, nil
	}
	data, err := RenderSKPDF(doc)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return &File{Filename: name + ".pdf", ContentType: pdfType, Data: data}, nil
}

var unsafeChars = regexp.MustCompile(`[^a-z0-9]+`)

func sanitize(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.Trim(unsafeChars.ReplaceAllString(strings.ToLower(p), "-"), "-"); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "_")
}

func skTitle(d *skDoc) []string {
	return []string{
		"LAMPIRAN KEPUTUSAN KEPALA " + strings.ToUpper(d.School),
		"NOMOR: " + d.Number + "    TANGGAL: " + d.Date,
		"TENTANG PEMBAGIAN TUGAS MENGAJAR GURU",
		"SEMESTER " + strings.ToUpper(d.Semester) + " TAHUN PELAJARAN " + d.AcademicYear,
	}
}

var skHeaders = []string{"No", "Nama Guru / NIP", "Mata Pelajaran", "Kelas", "JP", "Jumlah JP", "Tugas Tambahan", "Total JP"}

func buildSKWorkbook(d *skDoc) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sh := "Lampiran SK"
	_ = f.SetSheetName(f.GetSheetName(0), sh)
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Alignment: &excelize.Alignment{Horizontal: "center"}})
	border := []excelize.Border{{Type: "left", Style: 1}, {Type: "right", Style: 1}, {Type: "top", Style: 1}, {Type: "bottom", Style: 1}}
	head, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Border: border,
		Fill:      excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"EBEEF2"}},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}})
	cell, _ := f.NewStyle(&excelize.Style{Border: border, Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}})
	num, _ := f.NewStyle(&excelize.Style{Border: border, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "top"}})
	for i, w := range []float64{5, 32, 26, 28, 6, 9, 32, 9} {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColWidth(sh, col, col, w)
	}
	for i, t := range skTitle(d) {
		r := strconv.Itoa(i + 1)
		_ = f.MergeCell(sh, "A"+r, "H"+r)
		_ = f.SetCellStr(sh, "A"+r, t)
		_ = f.SetCellStyle(sh, "A"+r, "A"+r, bold)
	}
	row := 6
	for i, h := range skHeaders {
		col, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetCellStr(sh, col+strconv.Itoa(row), h)
	}
	_ = f.SetCellStyle(sh, "A6", "H6", head)
	row++
	for i, t := range d.Teachers {
		n := len(t.Lines)
		if n == 0 {
			n = 1
		}
		start, end := strconv.Itoa(row), strconv.Itoa(row+n-1)
		nameText := t.Name
		if t.NIP != "" {
			nameText += "\nNIP. " + t.NIP
		}
		_ = f.SetCellInt(sh, "A"+start, i+1)
		_ = f.SetCellStr(sh, "B"+start, nameText)
		_ = f.SetCellInt(sh, "F"+start, t.Teaching)
		_ = f.SetCellStr(sh, "G"+start, strings.Join(t.Duties, "\n"))
		_ = f.SetCellFloat(sh, "H"+start, t.Total, -1, 64)
		for j, l := range t.Lines {
			r := strconv.Itoa(row + j)
			_ = f.SetCellStr(sh, "C"+r, l.Subject)
			_ = f.SetCellStr(sh, "D"+r, strings.Join(l.Classes, ", "))
			_ = f.SetCellInt(sh, "E"+r, l.Hours)
		}
		if n > 1 {
			for _, c := range []string{"A", "B", "F", "G", "H"} {
				_ = f.MergeCell(sh, c+start, c+end)
			}
		}
		_ = f.SetCellStyle(sh, "A"+start, "H"+end, cell)
		_ = f.SetCellStyle(sh, "A"+start, "A"+end, num)
		_ = f.SetCellStyle(sh, "E"+start, "F"+end, num)
		_ = f.SetCellStyle(sh, "H"+start, "H"+end, num)
		row += n
	}
	r := strconv.Itoa(row)
	_ = f.MergeCell(sh, "A"+r, "E"+r)
	_ = f.SetCellStr(sh, "A"+r, "Jumlah JP mengajar")
	_ = f.SetCellInt(sh, "F"+r, d.TotalTeaching)
	_ = f.SetCellStyle(sh, "A"+r, "H"+r, head)
	row += 2
	_ = f.SetCellStr(sh, "A"+strconv.Itoa(row), "* team teaching")
	row += 2
	sign := []string{d.City + ", " + d.Date, "Kepala Sekolah", "", "", "", d.PrincipalName}
	if d.PrincipalNIP != "" {
		sign = append(sign, "NIP. "+d.PrincipalNIP)
	}
	for i, t := range sign {
		_ = f.SetCellStr(sh, "G"+strconv.Itoa(row+i), strings.TrimPrefix(t, ", "))
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderSKPDF menggambar lampiran SK pada A4 landscape dengan fpdf (font inti, penerjemah cp1252).
func RenderSKPDF(d *skDoc) ([]byte, error) {
	pdf := fpdf.New("L", "mm", "A4", "")
	pdf.SetTitle("Lampiran SK Pembagian Tugas Mengajar", true)
	pdf.SetMargins(10, 12, 10)
	pdf.SetAutoPageBreak(false, 12)
	tr := pdf.UnicodeTranslatorFromDescriptor("")
	widths := []float64{10, 62, 50, 55, 12, 18, 52, 18}
	const lineH = 5.0
	_, pageH := pdf.GetPageSize()
	bottom := pageH - 14

	header := func() {
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetFillColor(235, 238, 242)
		for i, h := range skHeaders {
			pdf.CellFormat(widths[i], 8, tr(h), "1", 0, "C", true, 0, "")
		}
		pdf.Ln(-1)
		pdf.SetFont("Helvetica", "", 9)
	}
	pdf.AddPage()
	for i, t := range skTitle(d) {
		size := 11.0
		if i == 1 {
			size = 10
		}
		pdf.SetFont("Helvetica", "B", size)
		pdf.CellFormat(0, 6, tr(t), "", 1, "C", false, 0, "")
	}
	pdf.Ln(4)
	header()

	for i, t := range d.Teachers {
		// Susun baris teks blok guru: kolom kiri (nama/NIP), tengah (mapel/kelas/JP), kanan (tugas tambahan).
		type textRow struct{ subject, classes, hours string }
		var mid []textRow
		pdf.SetFont("Helvetica", "", 9)
		for _, l := range t.Lines {
			chunks := pdf.SplitText(tr(strings.Join(l.Classes, ", ")), widths[3]-2)
			subj := pdf.SplitText(tr(l.Subject), widths[2]-2)
			n := len(chunks)
			if len(subj) > n {
				n = len(subj)
			}
			for k := 0; k < n; k++ {
				r := textRow{}
				if k < len(subj) {
					r.subject = subj[k]
				}
				if k < len(chunks) {
					r.classes = chunks[k]
				}
				if k == 0 {
					r.hours = strconv.Itoa(l.Hours)
				}
				mid = append(mid, r)
			}
		}
		left := pdf.SplitText(tr(t.Name), widths[1]-2)
		if t.NIP != "" {
			left = append(left, "NIP. "+t.NIP)
		}
		var right []string
		for _, du := range t.Duties {
			right = append(right, pdf.SplitText(tr(du), widths[6]-2)...)
		}
		n := len(mid)
		if len(left) > n {
			n = len(left)
		}
		if len(right) > n {
			n = len(right)
		}
		if n == 0 {
			n = 1
		}
		if pdf.GetY()+float64(n)*lineH > bottom {
			pdf.AddPage()
			header()
		}
		x0, y0 := pdf.GetX(), pdf.GetY()
		for k := 0; k < n; k++ {
			cells := make([]string, 8)
			if k == 0 {
				cells[0] = strconv.Itoa(i + 1)
				cells[5] = strconv.Itoa(t.Teaching)
				cells[7] = fmtHours(t.Total)
			}
			if k < len(left) {
				cells[1] = left[k]
			}
			if k < len(mid) {
				cells[2], cells[3], cells[4] = mid[k].subject, mid[k].classes, mid[k].hours
			}
			if k < len(right) {
				cells[6] = right[k]
			}
			for c, v := range cells {
				align := "L"
				if c == 0 || c == 4 || c == 5 || c == 7 {
					align = "C"
				}
				pdf.CellFormat(widths[c], lineH, v, "LR", 0, align, false, 0, "")
			}
			pdf.Ln(-1)
		}
		total := 0.0
		for _, w := range widths {
			total += w
		}
		pdf.Line(x0, y0, x0+total, y0)
		pdf.Line(x0, pdf.GetY(), x0+total, pdf.GetY())
	}
	pdf.SetFont("Helvetica", "B", 9)
	pdf.CellFormat(widths[0]+widths[1]+widths[2]+widths[3]+widths[4], 7, tr("Jumlah JP mengajar"), "1", 0, "R", false, 0, "")
	pdf.CellFormat(widths[5], 7, strconv.Itoa(d.TotalTeaching), "1", 0, "C", false, 0, "")
	pdf.CellFormat(widths[6]+widths[7], 7, "", "1", 1, "C", false, 0, "")
	pdf.SetFont("Helvetica", "I", 8)
	pdf.CellFormat(0, 5, tr("* team teaching"), "", 1, "L", false, 0, "")

	// Tanda tangan.
	if pdf.GetY()+40 > bottom {
		pdf.AddPage()
	}
	pdf.Ln(4)
	pdf.SetFont("Helvetica", "", 10)
	x := 200.0
	place := d.Date
	if d.City != "" {
		place = d.City + ", " + d.Date
	}
	for _, line := range []string{place, "Kepala Sekolah"} {
		pdf.SetX(x)
		pdf.CellFormat(80, 5, tr(line), "", 1, "L", false, 0, "")
	}
	pdf.Ln(18)
	pdf.SetX(x)
	pdf.SetFont("Helvetica", "BU", 10)
	pdf.CellFormat(80, 5, tr(d.PrincipalName), "", 1, "L", false, 0, "")
	if d.PrincipalNIP != "" {
		pdf.SetFont("Helvetica", "", 10)
		pdf.SetX(x)
		pdf.CellFormat(80, 5, tr("NIP. "+d.PrincipalNIP), "", 1, "L", false, 0, "")
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ExportWorkload membuat rekap beban mengajar per guru (.xlsx): Rekap, Rincian, Tugas Tambahan.
func (s *Service) ExportWorkload(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*File, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	recap, err := s.Workload(ctx, actor, &schoolID, sem.ID.String(), "")
	if err != nil {
		return nil, err
	}
	school, err := s.repo.School(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	rows, err := s.repo.ListAssignments(ctx, AssignmentFilter{SchoolID: schoolID, SemesterID: sem.ID})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	duties, err := s.repo.ListDuties(ctx, schoolID, sem.ID, nil)
	if err != nil {
		return nil, apperror.Internal(err)
	}

	f := excelize.NewFile()
	defer f.Close()
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	head, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"EBEEF2"}}})
	statusLabel := map[string]string{LoadBelow: "Kurang", LoadOK: "Sesuai", LoadAbove: "Lebih"}

	sheet := func(name string, title []string, headers []string, widths []float64) string {
		if f.GetSheetName(0) == "Sheet1" {
			_ = f.SetSheetName("Sheet1", name)
		} else {
			_, _ = f.NewSheet(name)
		}
		for i, t := range title {
			_ = f.SetCellStr(name, "A"+strconv.Itoa(i+1), t)
			_ = f.SetCellStyle(name, "A"+strconv.Itoa(i+1), "A"+strconv.Itoa(i+1), bold)
		}
		r := strconv.Itoa(len(title) + 2)
		for i, h := range headers {
			col, _ := excelize.ColumnNumberToName(i + 1)
			_ = f.SetCellStr(name, col+r, h)
			_ = f.SetColWidth(name, col, col, widths[i])
		}
		last, _ := excelize.ColumnNumberToName(len(headers))
		_ = f.SetCellStyle(name, "A"+r, last+r, head)
		return name
	}
	title := []string{"REKAP BEBAN MENGAJAR GURU", school.Name, "Semester " + sem.Label(),
		"Ambang: " + strconv.Itoa(int(recap.Thresholds.MinWeeklyHours)) + "–" + strconv.Itoa(int(recap.Thresholds.MaxWeeklyHours)) + " JP/minggu"}
	sh := sheet("Rekap", title, []string{"No", "Nama Guru", "Username/NIP", "JP Mengajar", "Ekuivalensi Tugas Tambahan",
		"Total JP", "Jumlah Kelas", "Status"}, []float64{5, 32, 22, 12, 16, 10, 12, 10})
	r := len(title) + 3
	for i, it := range recap.Items {
		row := strconv.Itoa(r + i)
		_ = f.SetCellInt(sh, "A"+row, i+1)
		_ = f.SetCellStr(sh, "B"+row, it.Teacher.Name)
		_ = f.SetCellStr(sh, "C"+row, it.Teacher.Username)
		_ = f.SetCellInt(sh, "D"+row, it.TeachingHours)
		_ = f.SetCellFloat(sh, "E"+row, it.DutyHours, -1, 64)
		_ = f.SetCellFloat(sh, "F"+row, it.TotalHours, -1, 64)
		_ = f.SetCellInt(sh, "G"+row, it.Classes)
		_ = f.SetCellStr(sh, "H"+row, statusLabel[it.Status])
	}

	sh = sheet("Rincian", title[:3], []string{"Nama Guru", "Mata Pelajaran", "Kelas", "Tingkat", "JP", "Peran"},
		[]float64{32, 28, 14, 8, 6, 10})
	r = 3 + 2
	for i, a := range rows {
		row := strconv.Itoa(r + i)
		role := "Utama"
		if a.Role == RoleTeam {
			role = "Tim"
		}
		_ = f.SetCellStr(sh, "A"+row, a.TeacherName)
		_ = f.SetCellStr(sh, "B"+row, a.SubjectName)
		_ = f.SetCellStr(sh, "C"+row, a.ClassName)
		_ = f.SetCellInt(sh, "D"+row, int(a.GradeLevel))
		_ = f.SetCellInt(sh, "E"+row, int(a.HoursPerWeek))
		_ = f.SetCellStr(sh, "F"+row, role)
	}

	sh = sheet("Tugas Tambahan", title[:3], []string{"Nama Guru", "Tugas", "Ekuivalensi JP", "Catatan"},
		[]float64{32, 32, 14, 30})
	for i, d := range duties {
		row := strconv.Itoa(r + i)
		_ = f.SetCellStr(sh, "A"+row, d.TeacherName)
		_ = f.SetCellStr(sh, "B"+row, d.Name)
		_ = f.SetCellFloat(sh, "C"+row, d.EquivalentHours, -1, 64)
		_ = f.SetCellStr(sh, "D"+row, deref(d.Notes))
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, apperror.Internal(err)
	}
	return &File{Filename: sanitize("rekap-beban-mengajar", sem.Label()) + ".xlsx", ContentType: xlsxType, Data: buf.Bytes()}, nil
}
