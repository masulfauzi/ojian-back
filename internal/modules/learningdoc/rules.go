package learningdoc

import (
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// Kode error modul perangkat pembelajaran.
const (
	CodeLocked        apperror.Code = "LEARNING_DOC_LOCKED"
	CodeInvalidStatus apperror.Code = "LEARNING_DOC_STATUS_INVALID"
	CodeEmpty         apperror.Code = "LEARNING_DOC_EMPTY"
	// CodeSelfReview: peninjau adalah pemilik perangkat (403).
	CodeSelfReview      apperror.Code = "LEARNING_DOC_SELF_REVIEW"
	CodeNotObligation   apperror.Code = "LEARNING_DOC_NOT_REQUIRED"
	CodeTooManyFiles    apperror.Code = "LEARNING_DOC_TOO_MANY_FILES"
	CodeUnsupportedType apperror.Code = "UNSUPPORTED_FILE_TYPE"
	CodeFileTooLarge    apperror.Code = "FILE_TOO_LARGE"
	CodeInUse           apperror.Code = "IN_USE"
)

// ---- preset jenis perangkat ----

// Preset adalah jenis perangkat bawaan.
type Preset struct {
	Code, Name, Description, Scope string
}

// Presets: daftar bawaan Kurikulum Merdeka dan K13. Sekolah dapat mengubahnya setelah dimuat.
var Presets = map[string][]Preset{
	"merdeka": {
		{"MODUL_AJAR", "Modul Ajar", "Modul ajar per mapel dan tingkat", ScopeSubject},
		{"ATP", "Alur Tujuan Pembelajaran", "ATP per mapel dan fase/tingkat", ScopeSubject},
		{"PROTA", "Program Tahunan", "Program tahunan", ScopeSubject},
		{"PROMES", "Program Semester", "Program semester", ScopeSubject},
		{"KKTP", "KKTP/Asesmen", "Kriteria ketercapaian tujuan pembelajaran dan instrumen asesmen", ScopeSubject},
	},
	"k13": {
		{"RPP", "Rencana Pelaksanaan Pembelajaran", "RPP per mapel dan tingkat", ScopeSubject},
		{"SILABUS", "Silabus", "Silabus per mapel dan tingkat", ScopeSubject},
		{"PROTA", "Program Tahunan", "Program tahunan", ScopeSubject},
		{"PROMES", "Program Semester", "Program semester", ScopeSubject},
		{"KKM", "Kriteria Ketuntasan Minimal", "KKM per mapel dan tingkat", ScopeSubject},
	},
}

// presetTypes membangun jenis perangkat dari preset; urutan sesuai daftar (10, 20, ...).
func presetTypes(schoolID uuid.UUID, name string) ([]DocType, bool) {
	list, ok := Presets[name]
	if !ok {
		return nil, false
	}
	out := make([]DocType, 0, len(list))
	for i, p := range list {
		desc := p.Description
		out = append(out, DocType{ID: uuid.New(), SchoolID: schoolID, Code: p.Code, Name: p.Name, Description: &desc,
			Scope: p.Scope, IsRequired: true, SortOrder: int16((i + 1) * 10), IsActive: true})
	}
	return out, true
}

// ---- status ----

// Next menghitung status setelah aksi. Unggah/hapus berkas dan ajukan hanya saat pending atau
// revisi; terima/revisi hanya dari submitted; buka ulang hanya dari approved.
func Next(status, action string) (string, error) {
	editable := status == StatusPending || status == StatusRevision
	switch action {
	case ActionUpload, ActionRemove:
		if editable {
			return status, nil
		}
		return "", lockedErr(status)
	case ActionSubmit:
		if editable {
			return StatusSubmitted, nil
		}
		return "", lockedErr(status)
	case ActionApprove, ActionRevision:
		if status == StatusSubmitted {
			if action == ActionApprove {
				return StatusApproved, nil
			}
			return StatusRevision, nil
		}
		return "", apperror.Coded(CodeInvalidStatus, http.StatusConflict, "Hanya perangkat yang sudah diajukan yang dapat diverifikasi")
	case ActionReopen:
		if status == StatusApproved {
			return StatusRevision, nil
		}
		return "", apperror.Coded(CodeInvalidStatus, http.StatusConflict, "Hanya perangkat yang sudah diterima yang dapat dibuka ulang")
	}
	return "", apperror.BadRequest("Aksi tidak dikenal")
}

func lockedErr(status string) error {
	msg := "Perangkat sedang diverifikasi; tunggu hasil verifikasi"
	if status == StatusApproved {
		msg = "Perangkat sudah diterima; minta peninjau membuka ulang untuk mengganti berkas"
	}
	return apperror.Coded(CodeLocked, http.StatusConflict, msg)
}

// ---- berkas ----

type fileKind struct {
	mime     string
	detected []string
}

// allowedFiles: PDF, dokumen Office (OOXML, terdeteksi sebagai zip), dan gambar.
var allowedFiles = map[string]fileKind{
	"pdf":  {"application/pdf", []string{"application/pdf"}},
	"docx": {"application/vnd.openxmlformats-officedocument.wordprocessingml.document", []string{"application/zip"}},
	"xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", []string{"application/zip"}},
	"pptx": {"application/vnd.openxmlformats-officedocument.presentationml.presentation", []string{"application/zip"}},
	"jpg":  {"image/jpeg", []string{"image/jpeg"}},
	"jpeg": {"image/jpeg", []string{"image/jpeg"}},
	"png":  {"image/png", []string{"image/png"}},
	"webp": {"image/webp", []string{"image/webp"}},
}

// AllowedExtensions untuk pesan error dan dokumentasi.
const AllowedExtensions = "pdf, docx, xlsx, pptx, jpg, jpeg, png, webp"

// TooLarge adalah error ukuran berkas melebihi batas.
func TooLarge(maxBytes int64) error {
	return apperror.Coded(CodeFileTooLarge, http.StatusRequestEntityTooLarge,
		"Ukuran berkas maksimal "+strconv.FormatInt(maxBytes/1024/1024, 10)+" MB")
}

// ValidateFile memeriksa ekstensi, isi (bukan dari klien), dan ukuran; mengembalikan tipe MIME.
func ValidateFile(filename string, data []byte, maxBytes int64) (string, error) {
	if len(data) == 0 {
		return "", apperror.BadRequest("Berkas kosong")
	}
	if int64(len(data)) > maxBytes {
		return "", TooLarge(maxBytes)
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filename)), ".")
	kind, ok := allowedFiles[ext]
	if !ok {
		return "", apperror.Coded(CodeUnsupportedType, http.StatusUnsupportedMediaType,
			"Jenis berkas tidak didukung. Gunakan "+AllowedExtensions)
	}
	detected := strings.SplitN(http.DetectContentType(data), ";", 2)[0]
	if !slices.Contains(kind.detected, detected) {
		return "", apperror.Coded(CodeUnsupportedType, http.StatusUnsupportedMediaType,
			"Isi berkas tidak sesuai dengan ekstensi ."+ext)
	}
	return kind.mime, nil
}

// ---- kewajiban ----

// TypeRule adalah jenis perangkat aktif beserta pengaturan semesternya.
type TypeRule struct {
	Type    DocType
	DueDate *date.Date
}

// Rules menggabungkan jenis perangkat dengan pengaturan semester: jenis nonaktif atau dinonaktifkan
// untuk semester itu tidak menghasilkan kewajiban.
func Rules(types []DocType, reqs []Requirement) []TypeRule {
	byType := make(map[uuid.UUID]Requirement, len(reqs))
	for _, r := range reqs {
		byType[r.DocTypeID] = r
	}
	out := []TypeRule{}
	for _, t := range types {
		if !t.IsActive {
			continue
		}
		rule := TypeRule{Type: t}
		if r, ok := byType[t.ID]; ok {
			if !r.IsActive {
				continue
			}
			rule.DueDate = r.DueDate
		}
		out = append(out, rule)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Type.SortOrder != out[j].Type.SortOrder {
			return out[i].Type.SortOrder < out[j].Type.SortOrder
		}
		return out[i].Type.Name < out[j].Type.Name
	})
	return out
}

// Key mengidentifikasi satu kewajiban: jenis × guru × mapel × (tingkat | kelas).
type Key struct {
	DocTypeID  uuid.UUID
	TeacherID  uuid.UUID
	SubjectID  uuid.UUID
	GradeLevel int16     // scope subject
	ClassID    uuid.UUID // scope class
}

// KeyOf adalah kunci kewajiban sebuah pengumpulan.
func KeyOf(s *Submission) Key {
	k := Key{DocTypeID: s.DocTypeID, TeacherID: s.TeacherID, SubjectID: s.SubjectID}
	if s.GradeLevel != nil {
		k.GradeLevel = *s.GradeLevel
	}
	if s.ClassID != nil {
		k.ClassID = *s.ClassID
	}
	return k
}

// Obligation adalah satu dokumen yang harus dikumpulkan guru, diturunkan dari tugas mengajar.
type Obligation struct {
	Key
	Rule        TypeRule
	Teacher     Assignment // field guru
	SubjectCode string
	SubjectName string
	GradeLevel  int16
	ClassName   string   // scope class
	Classes     []string // scope subject: kelas yang tercakup
	Submission  *SubmissionRow
}

// Status adalah status pengumpulan (pending bila belum ada baris).
func (o *Obligation) Status() string {
	if o.Submission == nil {
		return StatusPending
	}
	return o.Submission.Status
}

// Overdue: batas waktu lewat (sebelum hari ini) dan belum diajukan/diterima.
func (o *Obligation) Overdue(today date.Date) bool {
	if o.Rule.DueDate == nil || !o.Rule.DueDate.Before(today) {
		return false
	}
	st := o.Status()
	return st == StatusPending || st == StatusRevision
}

// Derive menurunkan kewajiban dari tugas mengajar: per jenis perangkat, scope subject menghasilkan
// satu kewajiban per guru × mapel × tingkat (gabungan kelas), scope class satu per guru × mapel × kelas.
// Team teaching: setiap guru mendapat kewajibannya sendiri. Urutan: guru, mapel, tingkat, kelas, jenis.
func Derive(rules []TypeRule, assignments []Assignment) []Obligation {
	as := slices.Clone(assignments)
	sort.SliceStable(as, func(i, j int) bool {
		a, b := as[i], as[j]
		if a.TeacherName != b.TeacherName {
			return a.TeacherName < b.TeacherName
		}
		if a.TeacherID != b.TeacherID {
			return a.TeacherID.String() < b.TeacherID.String()
		}
		if a.SubjectName != b.SubjectName {
			return a.SubjectName < b.SubjectName
		}
		if a.GradeLevel != b.GradeLevel {
			return a.GradeLevel < b.GradeLevel
		}
		return a.ClassName < b.ClassName
	})
	out := []Obligation{}
	index := map[Key]int{}
	for _, a := range as {
		for _, r := range rules {
			k := Key{DocTypeID: r.Type.ID, TeacherID: a.TeacherID, SubjectID: a.SubjectID}
			if r.Type.Scope == ScopeClass {
				k.ClassID = a.ClassID
			} else {
				k.GradeLevel = a.GradeLevel
			}
			if i, ok := index[k]; ok {
				if r.Type.Scope != ScopeClass && !slices.Contains(out[i].Classes, a.ClassName) {
					out[i].Classes = append(out[i].Classes, a.ClassName)
				}
				continue
			}
			o := Obligation{Key: k, Rule: r, Teacher: a, SubjectCode: a.SubjectCode, SubjectName: a.SubjectName,
				GradeLevel: a.GradeLevel}
			if r.Type.Scope == ScopeClass {
				o.ClassName = a.ClassName
			} else {
				o.Classes = []string{a.ClassName}
			}
			index[k] = len(out)
			out = append(out, o)
		}
	}
	return out
}

// Attach memasangkan pengumpulan ke kewajibannya. Pengumpulan tanpa kewajiban (tugas mengajar
// dihapus setelah unggah) dikembalikan terpisah.
func Attach(obs []Obligation, subs []SubmissionRow) []SubmissionRow {
	index := make(map[Key]int, len(obs))
	for i := range obs {
		index[obs[i].Key] = i
	}
	orphans := []SubmissionRow{}
	for i := range subs {
		if j, ok := index[KeyOf(&subs[i].Submission)]; ok {
			obs[j].Submission = &subs[i]
			continue
		}
		orphans = append(orphans, subs[i])
	}
	return orphans
}

// ---- kelengkapan ----

// Counts adalah rekap kelengkapan sekelompok kewajiban wajib.
type Counts struct {
	Required          int     `json:"required" example:"20"`
	Pending           int     `json:"pending" example:"6"`
	Submitted         int     `json:"submitted" example:"4"`
	Revision          int     `json:"revision" example:"2"`
	Approved          int     `json:"approved" example:"8"`
	Overdue           int     `json:"overdue" example:"3"`
	CompletionPercent float64 `json:"completion_percent" example:"40"` // diterima / wajib
	ProgressPercent   float64 `json:"progress_percent" example:"60"`   // (diajukan + diterima) / wajib
}

// Add menambahkan satu kewajiban; kewajiban tidak wajib diabaikan.
func (c *Counts) Add(o *Obligation, today date.Date) {
	if !o.Rule.Type.IsRequired {
		return
	}
	c.Required++
	switch o.Status() {
	case StatusPending:
		c.Pending++
	case StatusSubmitted:
		c.Submitted++
	case StatusRevision:
		c.Revision++
	case StatusApproved:
		c.Approved++
	}
	if o.Overdue(today) {
		c.Overdue++
	}
	c.finish()
}

func (c *Counts) finish() {
	if c.Required == 0 {
		c.CompletionPercent, c.ProgressPercent = 0, 0
		return
	}
	c.CompletionPercent = percent(c.Approved, c.Required)
	c.ProgressPercent = percent(c.Approved+c.Submitted, c.Required)
}

// percent dibulatkan satu desimal.
func percent(n, d int) float64 {
	if d == 0 {
		return 0
	}
	return math.Round(float64(n)*1000/float64(d)) / 10
}

// Group adalah rekap per kunci (guru, mapel, atau jenis perangkat).
type Group struct {
	ID     uuid.UUID
	Name   string
	Extra  string // username guru, kode mapel, atau kode jenis
	Counts Counts
	order  int16
}

// Completeness menghitung rekap sekolah, per guru, per mapel, dan per jenis perangkat. Hanya
// kewajiban wajib yang dihitung; grup tanpa kewajiban wajib tidak muncul.
func Completeness(obs []Obligation, today date.Date) (school Counts, teachers, subjects, types []Group) {
	tIdx, sIdx, dIdx := map[uuid.UUID]int{}, map[uuid.UUID]int{}, map[uuid.UUID]int{}
	add := func(list *[]Group, idx map[uuid.UUID]int, id uuid.UUID, name, extra string, o *Obligation) {
		i, ok := idx[id]
		if !ok {
			i = len(*list)
			idx[id] = i
			*list = append(*list, Group{ID: id, Name: name, Extra: extra})
		}
		(*list)[i].Counts.Add(o, today)
	}
	for i := range obs {
		o := &obs[i]
		if !o.Rule.Type.IsRequired {
			continue
		}
		school.Add(o, today)
		add(&teachers, tIdx, o.TeacherID, o.Teacher.TeacherName, o.Teacher.TeacherUsername, o)
		add(&subjects, sIdx, o.SubjectID, o.SubjectName, o.SubjectCode, o)
		add(&types, dIdx, o.DocTypeID, o.Rule.Type.Name, o.Rule.Type.Code, o)
		types[dIdx[o.DocTypeID]].order = o.Rule.Type.SortOrder
	}
	byName := func(g []Group) {
		sort.SliceStable(g, func(i, j int) bool { return g[i].Name < g[j].Name })
	}
	byName(teachers)
	byName(subjects)
	sort.SliceStable(types, func(i, j int) bool {
		if types[i].order != types[j].order {
			return types[i].order < types[j].order
		}
		return types[i].Name < types[j].Name
	})
	return school, teachers, subjects, types
}
