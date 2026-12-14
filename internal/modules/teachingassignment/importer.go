package teachingassignment

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// MaxImportRows membatasi jumlah baris data per file impor.
const MaxImportRows = 2000

// importColumns adalah kolom template impor, berurutan.
var importColumns = []struct {
	Key      string
	Required bool
	Example  string
	Width    float64
}{
	{"guru", true, "198501012010012001", 26},
	{"kelas", true, "X-1", 12},
	{"mapel", true, "MTK", 14},
	{"jp", true, "4", 6},
	{"peran", false, "utama", 10},
	{"catatan", false, "", 30},
}

const (
	importSheet = "Pembagian Tugas"
	refSheet    = "Referensi"
)

// ImportTemplate menghasilkan template .xlsx: sheet isian (header + satu contoh) dan sheet
// Referensi berisi guru aktif, kelas pada tahun pelajaran semester kerja, dan mapel aktif.
func (s *Service) ImportTemplate(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, semQ, semH string) (*File, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	teachers, err := s.repo.SchoolTeachers(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	classes, err := s.repo.Classes(ctx, schoolID, sem.AcademicYearID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	subjects, err := s.repo.Subjects(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}

	f := excelize.NewFile()
	defer f.Close()
	_ = f.SetSheetName(f.GetSheetName(0), importSheet)
	text, _ := f.NewStyle(&excelize.Style{NumFmt: 49})
	bold, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	for i, col := range importColumns {
		name, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColStyle(importSheet, name, text)
		_ = f.SetColWidth(importSheet, name, name, col.Width)
		_ = f.SetCellStr(importSheet, name+"1", col.Key)
		_ = f.SetCellStr(importSheet, name+"2", col.Example)
	}
	_ = f.SetCellStyle(importSheet, "A1", "F1", bold)

	if _, err := f.NewSheet(refSheet); err != nil {
		return nil, apperror.Internal(err)
	}
	put := func(col string, row int, v string) { _ = f.SetCellStr(refSheet, col+strconv.Itoa(row), v) }
	put("A", 1, "Petunjuk: kolom guru diisi username/NIP (atau nama lengkap bila unik); kelas = nama kelas "+
		sem.AcademicYear+"; mapel = kode atau nama; jp = 1-40; peran = utama/tim (kosong: utama bila belum ada).")
	for i, h := range []string{"Nama guru", "Username/NIP", "", "Kelas", "Tingkat", "", "Kode mapel", "Nama mapel"} {
		name, _ := excelize.ColumnNumberToName(i + 1)
		put(name, 3, h)
	}
	_ = f.SetCellStyle(refSheet, "A3", "H3", bold)
	for i, t := range teachers {
		put("A", i+4, t.Name)
		put("B", i+4, t.Username)
	}
	for i, c := range classes {
		put("D", i+4, c.Name)
		_ = f.SetCellInt(refSheet, "E"+strconv.Itoa(i+4), int(c.GradeLevel))
	}
	row := 4
	for _, sb := range subjects {
		if !sb.IsActive {
			continue
		}
		put("G", row, sb.Code)
		put("H", row, sb.Name)
		row++
	}
	for _, w := range []struct {
		col   string
		width float64
	}{{"A", 30}, {"B", 22}, {"D", 14}, {"E", 8}, {"G", 12}, {"H", 30}} {
		_ = f.SetColWidth(refSheet, w.col, w.col, w.width)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, apperror.Internal(err)
	}
	return &File{Filename: "template-pembagian-tugas-mengajar.xlsx",
		ContentType: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", Data: buf.Bytes()}, nil
}

type sheetRow struct {
	Number int
	Values map[string]string
}

// readSheet membaca sheet pertama: baris 1 header, baris berikutnya data; baris kosong dilewati.
func readSheet(r io.Reader) ([]sheetRow, error) {
	f, err := excelize.OpenReader(r)
	if err != nil {
		return nil, apperror.BadRequest("File bukan Excel .xlsx yang valid")
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, apperror.BadRequest("File Excel tidak memiliki sheet")
	}
	raw, err := f.GetRows(sheets[0], excelize.Options{RawCellValue: true})
	if err != nil {
		return nil, apperror.BadRequest("Gagal membaca isi file Excel")
	}
	if len(raw) == 0 {
		return nil, apperror.BadRequest("File Excel kosong")
	}
	index := map[string]int{}
	for i, h := range raw[0] {
		index[strings.ToLower(strings.TrimSpace(h))] = i
	}
	var missing []string
	for _, col := range importColumns {
		if _, ok := index[col.Key]; !ok && col.Required {
			missing = append(missing, col.Key)
		}
	}
	if len(missing) > 0 {
		return nil, apperror.BadRequest("Kolom wajib tidak ditemukan di baris pertama: " + strings.Join(missing, ", ") + ". Gunakan template impor.")
	}
	var rows []sheetRow
	for i, cells := range raw[1:] {
		values := map[string]string{}
		empty := true
		for _, col := range importColumns {
			idx, ok := index[col.Key]
			if !ok || idx >= len(cells) {
				continue
			}
			v := strings.TrimSpace(cells[idx])
			values[col.Key] = v
			if v != "" {
				empty = false
			}
		}
		if empty {
			continue
		}
		rows = append(rows, sheetRow{Number: i + 2, Values: values})
		if len(rows) > MaxImportRows {
			return nil, apperror.BadRequest("Maksimal " + strconv.Itoa(MaxImportRows) + " baris data per file")
		}
	}
	if len(rows) == 0 {
		return nil, apperror.BadRequest("Tidak ada baris data di file Excel")
	}
	return rows, nil
}

// resolver mencocokkan isian teks impor ke id guru, kelas, dan mapel.
type resolver struct {
	teacherByUsername map[string]uuid.UUID
	teacherByName     map[string][]uuid.UUID
	classByName       map[string]uuid.UUID
	subjectByCode     map[string]SubjectInfo
	subjectByName     map[string]SubjectInfo
}

func newResolver(teachers []TeacherInfo, classes map[uuid.UUID]ClassInfo, subjects map[uuid.UUID]SubjectInfo) *resolver {
	r := &resolver{teacherByUsername: map[string]uuid.UUID{}, teacherByName: map[string][]uuid.UUID{},
		classByName: map[string]uuid.UUID{}, subjectByCode: map[string]SubjectInfo{}, subjectByName: map[string]SubjectInfo{}}
	for _, t := range teachers {
		r.teacherByUsername[strings.ToLower(t.Username)] = t.ID
		r.teacherByName[classKey(t.Name)] = append(r.teacherByName[classKey(t.Name)], t.ID)
	}
	for _, c := range classes {
		r.classByName[classKey(c.Name)] = c.ID
	}
	for _, sb := range subjects {
		r.subjectByCode[strings.ToLower(sb.Code)] = sb
		r.subjectByName[classKey(sb.Name)] = sb
	}
	return r
}

// row menerjemahkan satu baris impor menjadi AssignmentRequest; error berisi kesalahan per kolom.
func (r *resolver) row(v map[string]string) (AssignmentRequest, error) {
	var req AssignmentRequest
	var fields []apperror.FieldError
	bad := func(f, m string) { fields = append(fields, apperror.FieldError{Field: f, Message: m}) }

	switch g := v["guru"]; {
	case g == "":
		bad("guru", "wajib diisi")
	default:
		if id, ok := r.teacherByUsername[strings.ToLower(g)]; ok {
			req.TeacherID = id
		} else if ids := r.teacherByName[classKey(g)]; len(ids) == 1 {
			req.TeacherID = ids[0]
		} else if len(ids) > 1 {
			bad("guru", "nama guru ganda; gunakan username/NIP")
		} else {
			bad("guru", "tidak ditemukan sebagai guru aktif (isi username/NIP atau nama lengkap)")
		}
	}
	if k := v["kelas"]; k == "" {
		bad("kelas", "wajib diisi")
	} else if id, ok := r.classByName[classKey(k)]; ok {
		req.ClassID = id
	} else {
		bad("kelas", "kelas "+k+" tidak ada di tahun pelajaran semester ini")
	}
	if m := v["mapel"]; m == "" {
		bad("mapel", "wajib diisi")
	} else if sb, ok := r.subjectByCode[strings.ToLower(m)]; ok {
		req.SubjectID = sb.ID
	} else if sb, ok := r.subjectByName[classKey(m)]; ok {
		req.SubjectID = sb.ID
	} else {
		bad("mapel", "mapel "+m+" tidak ditemukan (isi kode atau nama)")
	}
	if n, err := strconv.ParseFloat(strings.ReplaceAll(v["jp"], ",", "."), 64); err != nil || n != float64(int(n)) || n < 1 || n > 40 {
		bad("jp", "wajib bilangan bulat 1 sampai 40")
	} else {
		req.HoursPerWeek = int16(n)
	}
	switch strings.ToLower(v["peran"]) {
	case "":
	case "utama", "main", "guru utama":
		req.Role = RoleMain
	case "tim", "team", "team teaching", "pendamping":
		req.Role = RoleTeam
	default:
		bad("peran", "isi utama atau tim")
	}
	if len(v["catatan"]) > 500 {
		bad("catatan", "maksimal 500 karakter")
	}
	req.Notes = v["catatan"]
	if len(fields) > 0 {
		return req, apperror.Validation(fields)
	}
	return req, nil
}

// Import memproses file Excel pada semester kerja. Setiap baris punya savepoint sendiri: baris yang
// gagal tidak membatalkan baris lain, dan alokasi kurikulum memperhitungkan baris sebelumnya.
// apply=false = pratinjau: hasil per baris sama persis, lalu seluruh perubahan dibatalkan.
func (s *Service) Import(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, r io.Reader, semQ, semH string, apply bool) (*ImportReport, error) {
	schoolID, err := writer(actor, schoolParam)
	if err != nil {
		return nil, err
	}
	sem, err := s.semester(ctx, schoolID, semQ, semH)
	if err != nil {
		return nil, err
	}
	rows, err := readSheet(r)
	if err != nil {
		return nil, err
	}
	b, err := s.newBatch(ctx, schoolID, sem, actor.UserID)
	if err != nil {
		return nil, err
	}
	teachers, err := s.repo.SchoolTeachers(ctx, schoolID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for _, t := range teachers {
		b.teachers[t.ID] = t
	}
	res := newResolver(teachers, b.classes, b.subjects)

	report := &ImportReport{Semester: semRef(sem), Applied: apply, Rows: make([]ImportRowResult, 0, len(rows))}
	reqs := make([]*AssignmentRequest, len(rows))
	var pairs []Pair
	for i, row := range rows {
		report.Total++
		report.Rows = append(report.Rows, ImportRowResult{Row: row.Number, Teacher: row.Values["guru"],
			Class: row.Values["kelas"], Subject: row.Values["mapel"]})
		req, err := res.row(row.Values)
		if err != nil {
			report.Rows[i].Status, report.Rows[i].Message = "failed", errorMessage(err)
			continue
		}
		reqs[i] = &req
		pairs = append(pairs, Pair{ClassID: req.ClassID, SubjectID: req.SubjectID})
	}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.lockPairs(ctx, sem.ID, pairs); err != nil {
			return err
		}
		for i, req := range reqs {
			if req == nil {
				continue
			}
			if _, err := b.add(ctx, *req); err != nil {
				if ae, ok := apperror.As(err); !ok || ae.Code == apperror.CodeInternal {
					return err
				}
				report.Rows[i].Status, report.Rows[i].Message = "failed", errorMessage(err)
				continue
			}
			report.Rows[i].Status = "created"
		}
		if !apply {
			return errRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRollback) {
		return nil, internal(err)
	}
	for _, row := range report.Rows {
		if row.Status == "created" {
			report.Created++
		} else {
			report.Failed++
		}
	}
	return report, nil
}
