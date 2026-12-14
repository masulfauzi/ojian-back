package journal

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/idtime"
)

// Format tampilan tanggal Indonesia (locale 0421) untuk sel bertipe tanggal sungguhan.
const idDateFormat = "[$-421]dddd, d mmmm yyyy"

// exportData adalah isi laporan yang sudah diambil dari database.
type exportData struct {
	School      string
	Teacher     string // kosong = semua guru
	Semester    string // mis. "2026/2027 Ganjil"
	Period      string // mis. "13 Juli 2026 s.d. 19 Desember 2026"
	Settings    *Settings
	Rows        []Row
	Counts      map[uuid.UUID]AttendanceCount
	Attendance  bool
	PrintDate   time.Time
	ByClass     []SummaryRow
	ByTeacher   []SummaryRow
	AllTeachers bool
}

// Export membuat laporan Excel. mine = ekspor guru (miliknya sendiri); selain itu ekspor admin
// dengan teacher_id opsional (kosong = semua guru).
func (s *Service) Export(ctx context.Context, actor identity.Identity, q ExportQuery, mine bool) (*ExportFile, error) {
	var schoolID uuid.UUID
	var err error
	if mine {
		if schoolID, err = writer(actor); err != nil {
			return nil, err
		}
		q.TeacherID = &actor.UserID
	} else if schoolID, err = actor.SchoolScope(q.SchoolID); err != nil {
		return nil, err
	}
	w, err := s.work(ctx, schoolID, q.SemesterID, q.Header)
	if err != nil {
		return nil, err
	}
	f, err := s.filter(w, "", q.From, q.To)
	if err != nil {
		return nil, err
	}
	f.TeacherID, f.ByTeacher = q.TeacherID, q.TeacherID == nil
	f.Offset, f.Limit = 0, s.maxRows+1
	rows, _, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if len(rows) > s.maxRows {
		return nil, unprocessable(CodeExportTooLarge, "Data melebihi "+strconv.Itoa(s.maxRows)+
			" baris; persempit rentang tanggal atau pilih satu guru")
	}
	d := exportData{School: w.School.Name, Semester: w.Semester.Label(), Settings: w.Settings, Rows: rows,
		Attendance: q.IncludeAttendance, PrintDate: s.clock.Now().In(w.Loc), AllTeachers: q.TeacherID == nil}
	from, to := w.Semester.StartDate, w.Semester.EndDate
	if f.From != nil {
		from = *f.From
	}
	if f.To != nil {
		to = *f.To
	}
	d.Period = idtime.ShortDate(from.Time) + " s.d. " + idtime.ShortDate(to.Time)
	if d.Attendance {
		ids := make([]uuid.UUID, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		if d.Counts, err = s.repo.Attendance(ctx, ids, w.Today); err != nil {
			return nil, apperror.Internal(err)
		}
	}
	var data []byte
	if d.AllTeachers {
		if d.ByTeacher, err = s.repo.SummaryByTeacher(ctx, f); err != nil {
			return nil, apperror.Internal(err)
		}
		data, err = buildSchoolWorkbook(d)
	} else {
		if d.Teacher, err = s.repo.UserName(ctx, schoolID, *q.TeacherID); err != nil {
			return nil, mapReadError(err)
		}
		if d.ByClass, err = s.repo.SummaryByClassSubject(ctx, f); err != nil {
			return nil, apperror.Internal(err)
		}
		data, err = buildTeacherWorkbook(d)
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	who := d.Teacher
	if d.AllTeachers {
		who = "semua-guru"
	}
	return &ExportFile{Filename: SanitizeFilename("jurnal-mengajar", who, w.Semester.Label()) + ".xlsx", Data: data}, nil
}

var unsafeChars = regexp.MustCompile(`[^a-z0-9]+`)

// SanitizeFilename menyusun nama berkas aman: huruf kecil, hanya a-z, 0-9, dan tanda hubung, bagian
// dipisah garis bawah.
func SanitizeFilename(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.Trim(unsafeChars.ReplaceAllString(strings.ToLower(p), "-"), "-")
		if len(p) > 60 {
			p = strings.Trim(p[:60], "-")
		}
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return "jurnal"
	}
	return strings.Join(out, "_")
}

func cell(col, row int) string {
	name, _ := excelize.CoordinatesToCellName(col, row)
	return name
}

type styles struct {
	title, bold, header, text, wrap, date, number, total int
}

func newStyles(f *excelize.File) (*styles, error) {
	border := []excelize.Border{{Type: "left", Color: "000000", Style: 1}, {Type: "right", Color: "000000", Style: 1},
		{Type: "top", Color: "000000", Style: 1}, {Type: "bottom", Color: "000000", Style: 1}}
	top := &excelize.Alignment{Vertical: "top"}
	mk := func(st *excelize.Style) (int, error) { return f.NewStyle(st) }
	var s styles
	var err error
	steps := []struct {
		dst *int
		st  *excelize.Style
	}{
		{&s.title, &excelize.Style{Font: &excelize.Font{Bold: true, Size: 14}, Alignment: &excelize.Alignment{Horizontal: "center"}}},
		{&s.bold, &excelize.Style{Font: &excelize.Font{Bold: true}}},
		{&s.header, &excelize.Style{Font: &excelize.Font{Bold: true}, Border: border,
			Fill:      excelize.Fill{Type: "pattern", Color: []string{"D9E2F3"}, Pattern: 1},
			Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center", WrapText: true}}},
		{&s.text, &excelize.Style{Border: border, Alignment: top}},
		{&s.wrap, &excelize.Style{Border: border, Alignment: &excelize.Alignment{Vertical: "top", WrapText: true}}},
		{&s.date, &excelize.Style{Border: border, Alignment: top, CustomNumFmt: strPtr(idDateFormat)}},
		{&s.number, &excelize.Style{Border: border, Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "top"}}},
		{&s.total, &excelize.Style{Font: &excelize.Font{Bold: true}, Border: border, Alignment: &excelize.Alignment{Horizontal: "center"}}},
	}
	for _, step := range steps {
		if *step.dst, err = mk(step.st); err != nil {
			return nil, err
		}
	}
	return &s, nil
}

func strPtr(s string) *string { return &s }

// printSetup: A4 lanskap, muat satu halaman lebar, baris judul tabel diulang di setiap halaman.
func printSetup(f *excelize.File, sheet string, headerRow int) error {
	size, orient, one, zero := 9, "landscape", 1, 0
	fit := true
	if err := f.SetSheetProps(sheet, &excelize.SheetPropsOptions{FitToPage: &fit}); err != nil {
		return err
	}
	if err := f.SetPageLayout(sheet, &excelize.PageLayoutOptions{Size: &size, Orientation: &orient,
		FitToWidth: &one, FitToHeight: &zero}); err != nil {
		return err
	}
	m, h := 0.5, 0.3
	if err := f.SetPageMargins(sheet, &excelize.PageLayoutMarginsOptions{Left: &m, Right: &m, Top: &m, Bottom: &m,
		Header: &h, Footer: &h}); err != nil {
		return err
	}
	row := strconv.Itoa(headerRow)
	return f.SetDefinedName(&excelize.DefinedName{Name: "_xlnm.Print_Titles", Scope: sheet,
		RefersTo: "'" + sheet + "'!$" + row + ":$" + row})
}

func journalHeaders(attendance, withTeacher bool) []string {
	h := []string{"No"}
	if withTeacher {
		h = append(h, "Guru")
	}
	h = append(h, "Hari", "Tanggal", "Jam Ke", "Kelas", "Mata Pelajaran", "Materi", "Jml JP")
	if attendance {
		h = append(h, "Siswa", "H", "T", "I", "S", "A")
	}
	return append(h, "Keterangan")
}

func notes(r *Row) string {
	if r.Notes == nil {
		return ""
	}
	return *r.Notes
}

// buildTeacherWorkbook: sheet "Jurnal Mengajar" (satu guru) dan "Rekap" per kelas dan mapel.
func buildTeacherWorkbook(d exportData) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Jurnal Mengajar"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	st, err := newStyles(f)
	if err != nil {
		return nil, err
	}
	headers := journalHeaders(d.Attendance, false)
	last := len(headers)

	_ = f.MergeCell(sheet, cell(1, 1), cell(last, 1))
	_ = f.SetCellStr(sheet, cell(1, 1), "JURNAL MENGAJAR GURU")
	_ = f.SetCellStyle(sheet, cell(1, 1), cell(1, 1), st.title)
	identity := [][2]string{{"Sekolah", d.School}, {"Nama Guru", d.Teacher}, {"Tahun Pelajaran / Semester", d.Semester},
		{"Periode", d.Period}}
	for i, kv := range identity {
		_ = f.SetCellStr(sheet, cell(1, 3+i), kv[0])
		_ = f.SetCellStr(sheet, cell(3, 3+i), ": "+kv[1])
		_ = f.SetCellStyle(sheet, cell(1, 3+i), cell(1, 3+i), st.bold)
	}
	const headerRow = 8
	for i, h := range headers {
		_ = f.SetCellStr(sheet, cell(i+1, headerRow), h)
	}
	_ = f.SetCellStyle(sheet, cell(1, headerRow), cell(last, headerRow), st.header)

	row, total := headerRow+1, 0
	for i := range d.Rows {
		r := &d.Rows[i]
		jp := int(r.PeriodTo-r.PeriodFrom) + 1
		total += jp
		col := 1
		_ = f.SetCellInt(sheet, cell(col, row), i+1)
		col++
		_ = f.SetCellStr(sheet, cell(col, row), idtime.DayName(int(r.DayOfWeek)))
		col++
		_ = f.SetCellValue(sheet, cell(col, row), r.JournalDate.Time)
		_ = f.SetCellStyle(sheet, cell(col, row), cell(col, row), st.date)
		col++
		_ = f.SetCellStr(sheet, cell(col, row), periodLabel(r))
		col++
		_ = f.SetCellStr(sheet, cell(col, row), r.ClassName)
		col++
		_ = f.SetCellStr(sheet, cell(col, row), r.SubjectName)
		col++
		_ = f.SetCellStr(sheet, cell(col, row), r.Topic)
		topicCol := col
		col++
		_ = f.SetCellInt(sheet, cell(col, row), jp)
		col++
		if d.Attendance {
			c := d.Counts[r.ID]
			for _, n := range []int{c.Total, c.Present, c.Late, c.Excused, c.Sick, c.Absent} {
				_ = f.SetCellInt(sheet, cell(col, row), n)
				col++
			}
		}
		_ = f.SetCellStr(sheet, cell(col, row), notes(r))
		_ = f.SetCellStyle(sheet, cell(1, row), cell(last, row), st.text)
		_ = f.SetCellStyle(sheet, cell(3, row), cell(3, row), st.date)
		_ = f.SetCellStyle(sheet, cell(topicCol, row), cell(topicCol, row), st.wrap)
		_ = f.SetCellStyle(sheet, cell(last, row), cell(last, row), st.wrap)
		row++
	}
	_ = f.MergeCell(sheet, cell(1, row), cell(7, row))
	_ = f.SetCellStr(sheet, cell(1, row), "Total Jam Pelajaran")
	_ = f.SetCellInt(sheet, cell(8, row), total)
	_ = f.SetCellStyle(sheet, cell(1, row), cell(last, row), st.total)

	signature(f, sheet, row+2, last, d)

	widths := map[int]float64{1: 5, 2: 9, 3: 25, 4: 8, 5: 12, 6: 20, 7: 45, 8: 7}
	for c := 9; c <= last; c++ {
		widths[c] = 6
	}
	widths[last] = 28
	for c, wd := range widths {
		name, _ := excelize.ColumnNumberToName(c)
		_ = f.SetColWidth(sheet, name, name, wd)
	}
	if err := printSetup(f, sheet, headerRow); err != nil {
		return nil, err
	}

	// Sheet Rekap: per kelas dan mata pelajaran.
	const recap = "Rekap"
	if _, err := f.NewSheet(recap); err != nil {
		return nil, err
	}
	for i, h := range []string{"No", "Kelas", "Mata Pelajaran", "Pertemuan", "Jml JP"} {
		_ = f.SetCellStr(recap, cell(i+1, 1), h)
	}
	_ = f.SetCellStyle(recap, "A1", "E1", st.header)
	for i, r := range d.ByClass {
		_ = f.SetCellInt(recap, cell(1, i+2), i+1)
		_ = f.SetCellStr(recap, cell(2, i+2), r.ClassName)
		_ = f.SetCellStr(recap, cell(3, i+2), r.SubjectName)
		_ = f.SetCellInt(recap, cell(4, i+2), r.Meetings)
		_ = f.SetCellInt(recap, cell(5, i+2), r.Periods)
		_ = f.SetCellStyle(recap, cell(1, i+2), cell(5, i+2), st.text)
	}
	_ = f.SetColWidth(recap, "B", "C", 24)
	_ = f.SetColWidth(recap, "D", "E", 12)
	f.SetActiveSheet(0)
	return writeFile(f)
}

// signature menulis blok tanda tangan: kiri kepala sekolah, kanan guru (NIP diisi tangan).
func signature(f *excelize.File, sheet string, row, last int, d exportData) {
	right := last - 2
	city := ""
	if d.Settings.ReportCity != nil {
		city = *d.Settings.ReportCity + ", "
	}
	principal, nip := "", ""
	if d.Settings.PrincipalName != nil {
		principal = *d.Settings.PrincipalName
	}
	if d.Settings.PrincipalNIP != nil {
		nip = *d.Settings.PrincipalNIP
	}
	_ = f.SetCellStr(sheet, cell(2, row), "Mengetahui,")
	_ = f.SetCellStr(sheet, cell(2, row+1), "Kepala Sekolah")
	_ = f.SetCellStr(sheet, cell(2, row+5), principal)
	_ = f.SetCellStr(sheet, cell(2, row+6), "NIP. "+nip)
	_ = f.SetCellStr(sheet, cell(right, row), city+idtime.ShortDate(d.PrintDate))
	_ = f.SetCellStr(sheet, cell(right, row+1), "Guru Mata Pelajaran")
	_ = f.SetCellStr(sheet, cell(right, row+5), d.Teacher)
	_ = f.SetCellStr(sheet, cell(right, row+6), "NIP.")
}

func periodLabel(r *Row) string {
	if r.PeriodFrom == r.PeriodTo {
		return strconv.Itoa(int(r.PeriodFrom))
	}
	return strconv.Itoa(int(r.PeriodFrom)) + "-" + strconv.Itoa(int(r.PeriodTo))
}

// buildSchoolWorkbook: ekspor admin semua guru memakai StreamWriter (data besar): sheet "Jurnal"
// dengan kolom Guru dan sheet "Rekap Guru".
func buildSchoolWorkbook(d exportData) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	const sheet = "Jurnal"
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	st, err := newStyles(f)
	if err != nil {
		return nil, err
	}
	sw, err := f.NewStreamWriter(sheet)
	if err != nil {
		return nil, err
	}
	headers := journalHeaders(d.Attendance, true)
	widths := []float64{5, 22, 9, 25, 8, 12, 20, 45, 7}
	for i := range headers {
		wd := 6.0
		if i < len(widths) {
			wd = widths[i]
		}
		if i == len(headers)-1 {
			wd = 28
		}
		if err := sw.SetColWidth(i+1, i+1, wd); err != nil {
			return nil, err
		}
	}
	str := func(v string, style int) excelize.Cell { return excelize.Cell{Value: v, StyleID: style} }
	num := func(v int, style int) excelize.Cell { return excelize.Cell{Value: v, StyleID: style} }
	_ = sw.SetRow("A1", []interface{}{str("JURNAL MENGAJAR GURU", st.title)})
	_ = sw.SetRow("A2", []interface{}{str("Sekolah: "+d.School, st.bold)})
	_ = sw.SetRow("A3", []interface{}{str("Tahun Pelajaran / Semester: "+d.Semester+"   Periode: "+d.Period, 0)})
	hdr := make([]interface{}, len(headers))
	for i, h := range headers {
		hdr[i] = str(h, st.header)
	}
	const headerRow = 5
	_ = sw.SetRow(cell(1, headerRow), hdr)
	total := 0
	for i := range d.Rows {
		r := &d.Rows[i]
		jp := int(r.PeriodTo-r.PeriodFrom) + 1
		total += jp
		vals := []interface{}{num(i+1, st.number), str(r.TeacherName, st.text), str(idtime.DayName(int(r.DayOfWeek)), st.text),
			excelize.Cell{Value: r.JournalDate.Time, StyleID: st.date}, str(periodLabel(r), st.number),
			str(r.ClassName, st.text), str(r.SubjectName, st.text), str(r.Topic, st.wrap), num(jp, st.number)}
		if d.Attendance {
			c := d.Counts[r.ID]
			for _, n := range []int{c.Total, c.Present, c.Late, c.Excused, c.Sick, c.Absent} {
				vals = append(vals, num(n, st.number))
			}
		}
		vals = append(vals, str(notes(r), st.wrap))
		if err := sw.SetRow(cell(1, headerRow+1+i), vals); err != nil {
			return nil, err
		}
	}
	totalRow := []interface{}{str("Total Jam Pelajaran", st.total)}
	for i := 0; i < 7; i++ {
		totalRow = append(totalRow, str("", st.total))
	}
	_ = sw.SetRow(cell(1, headerRow+1+len(d.Rows)), append(totalRow, num(total, st.total)))
	if err := sw.Flush(); err != nil {
		return nil, err
	}
	if err := printSetup(f, sheet, headerRow); err != nil {
		return nil, err
	}

	const recap = "Rekap Guru"
	if _, err := f.NewSheet(recap); err != nil {
		return nil, err
	}
	for i, h := range []string{"No", "Guru", "Pertemuan", "Jml JP"} {
		_ = f.SetCellStr(recap, cell(i+1, 1), h)
	}
	_ = f.SetCellStyle(recap, "A1", "D1", st.header)
	for i, r := range d.ByTeacher {
		_ = f.SetCellInt(recap, cell(1, i+2), i+1)
		_ = f.SetCellStr(recap, cell(2, i+2), r.TeacherName)
		_ = f.SetCellInt(recap, cell(3, i+2), r.Meetings)
		_ = f.SetCellInt(recap, cell(4, i+2), r.Periods)
		_ = f.SetCellStyle(recap, cell(1, i+2), cell(4, i+2), st.text)
	}
	_ = f.SetColWidth(recap, "B", "B", 28)
	_ = f.SetColWidth(recap, "C", "D", 12)
	f.SetActiveSheet(0)
	return writeFile(f)
}

func writeFile(f *excelize.File) ([]byte, error) {
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
