package student

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

// MaxImportRows membatasi jumlah baris data per file impor.
const MaxImportRows = 2000

// importColumns adalah kolom template impor, berurutan. Kolom wajib: nisn, nis, nama.
var importColumns = []struct {
	Key      string
	Header   string
	Required bool
	Example  string
}{
	{"nisn", "nisn", true, "0012345678"},
	{"nis", "nis", true, "2026001"},
	{"nama", "nama", true, "Siti Aminah"},
	{"jenis_kelamin", "jenis_kelamin", false, "P"},
	{"tempat_lahir", "tempat_lahir", false, "Semarang"},
	{"tanggal_lahir", "tanggal_lahir", false, "2010-05-17"},
	{"tanggal_masuk", "tanggal_masuk", false, "2026-07-13"},
	{"kelas", "kelas", false, "X-1"},
	{"email", "email", false, ""},
	{"password", "password", false, ""},
}

// Import memproses file Excel baris per baris dengan alur yang sama seperti Create. Setiap baris
// punya transaksinya sendiri: baris yang gagal tidak membatalkan baris lain.
func (s *Service) Import(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, r io.Reader) (*ImportReport, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	rows, err := readSheet(r)
	if err != nil {
		return nil, err
	}

	report := &ImportReport{Rows: []ImportRowResult{}}
	classIDs := map[string]uuid.UUID{} // cache nama kelas → id
	for _, row := range rows {
		report.Total++
		res := ImportRowResult{Row: row.Number, NISN: normalizeNISN(row.Values["nisn"]), Name: row.Values["nama"]}
		created, err := s.importRow(ctx, schoolID, row.Values, classIDs)
		if err != nil {
			res.Status, res.Message = "failed", errorMessage(err)
			report.Failed++
		} else {
			res.Status, res.InitialPassword = "created", created.InitialPassword
			report.Created++
		}
		report.Rows = append(report.Rows, res)
	}
	return report, nil
}

func (s *Service) importRow(ctx context.Context, schoolID uuid.UUID, v map[string]string, classIDs map[string]uuid.UUID) (*CreateStudentResponse, error) {
	birth, err := normalizeDate(v["tanggal_lahir"])
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "tanggal_lahir", Message: err.Error()}})
	}
	admission, err := normalizeDate(v["tanggal_masuk"])
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "tanggal_masuk", Message: err.Error()}})
	}
	req := CreateStudentRequest{
		StudentInput: StudentInput{
			Name: v["nama"], NISN: normalizeNISN(v["nisn"]), NIS: v["nis"], Gender: normalizeGender(v["jenis_kelamin"]),
			BirthPlace: v["tempat_lahir"], BirthDate: birth, AdmissionDate: admission, Email: v["email"],
		},
		Password: v["password"],
	}
	if err := s.validate(req); err != nil {
		return nil, err
	}
	if name := strings.TrimSpace(v["kelas"]); name != "" {
		key := strings.ToLower(name)
		id, ok := classIDs[key]
		if !ok {
			if id, err = s.classes.ClassIDByName(ctx, schoolID, name); err != nil {
				return nil, err
			}
			classIDs[key] = id
		}
		req.ClassID = &id
	}
	return s.create(ctx, schoolID, req)
}

// Template menghasilkan file Excel kosong berisi header dan satu baris contoh.
func (s *Service) Template() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	_ = f.SetSheetName(sheet, "Siswa")
	sheet = "Siswa"

	// Format teks agar NISN/NIS tidak kehilangan angka nol di depan dan tanggal tidak diubah Excel.
	textStyle, err := f.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	headerStyle, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	for i, col := range importColumns {
		name, _ := excelize.ColumnNumberToName(i + 1)
		_ = f.SetColStyle(sheet, name, textStyle)
		_ = f.SetColWidth(sheet, name, name, 18)
		_ = f.SetCellStr(sheet, name+"1", col.Header)
		_ = f.SetCellStr(sheet, name+"2", col.Example)
	}
	_ = f.SetCellStyle(sheet, "A1", fmt.Sprintf("%s1", mustColumnName(len(importColumns))), headerStyle)

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, apperror.Internal(err)
	}
	return buf.Bytes(), nil
}

type sheetRow struct {
	Number int
	Values map[string]string
}

// readSheet membaca sheet pertama: baris 1 header (nama kolom dari template), baris
// berikutnya data. Baris kosong dilewati.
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
	// RawCellValue: tanggal dibaca sebagai serial Excel, bukan teks berformat lokal.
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
		return nil, apperror.BadRequest("Tidak ada baris data siswa di file Excel")
	}
	return rows, nil
}

// normalizeNISN mengembalikan nol di depan yang hilang bila sel Excel berformat angka. Hanya
// berlaku untuk 7-9 digit agar nilai yang memang salah (mis. "123") tetap ditolak validasi.
func normalizeNISN(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 7 && len(v) < 10 && isDigits(v) {
		return strings.Repeat("0", 10-len(v)) + v
	}
	return v
}

func normalizeGender(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "l", "laki-laki", "laki laki", "pria":
		return "L"
	case "p", "perempuan", "wanita":
		return "P"
	default:
		return strings.TrimSpace(v)
	}
}

// normalizeDate menerima YYYY-MM-DD, DD/MM/YYYY, DD-MM-YYYY, atau serial tanggal Excel.
func normalizeDate(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", nil
	}
	for _, layout := range []string{"2006-01-02", "02/01/2006", "02-01-2006", "2/1/2006"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	if serial, err := strconv.ParseFloat(v, 64); err == nil {
		if t, err := excelize.ExcelDateToTime(serial, false); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("format tanggal tidak dikenal (gunakan YYYY-MM-DD)")
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func mustColumnName(n int) string {
	name, _ := excelize.ColumnNumberToName(n)
	return name
}

// errorMessage meringkas error baris impor menjadi satu kalimat.
func errorMessage(err error) string {
	appErr, ok := apperror.As(err)
	if !ok {
		return apperror.InternalMessage
	}
	if appErr.Code == apperror.CodeInternal {
		return apperror.InternalMessage
	}
	if len(appErr.Fields) == 0 {
		return appErr.Message
	}
	parts := make([]string, 0, len(appErr.Fields))
	for _, f := range appErr.Fields {
		parts = append(parts, f.Field+": "+f.Message)
	}
	return strings.Join(parts, "; ")
}
