package learningdoc

import (
	"archive/zip"
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
)

func TestNextTransitions(t *testing.T) {
	cases := []struct {
		from, action, to string
		code             apperror.Code
	}{
		{StatusPending, ActionUpload, StatusPending, ""},
		{StatusRevision, ActionUpload, StatusRevision, ""},
		{StatusSubmitted, ActionUpload, "", CodeLocked},
		{StatusApproved, ActionUpload, "", CodeLocked},
		{StatusApproved, ActionRemove, "", CodeLocked},
		{StatusPending, ActionSubmit, StatusSubmitted, ""},
		{StatusRevision, ActionSubmit, StatusSubmitted, ""},
		{StatusSubmitted, ActionSubmit, "", CodeLocked},
		{StatusSubmitted, ActionApprove, StatusApproved, ""},
		{StatusSubmitted, ActionRevision, StatusRevision, ""},
		{StatusPending, ActionApprove, "", CodeInvalidStatus},
		{StatusRevision, ActionRevision, "", CodeInvalidStatus},
		{StatusApproved, ActionApprove, "", CodeInvalidStatus},
		{StatusApproved, ActionReopen, StatusRevision, ""},
		{StatusSubmitted, ActionReopen, "", CodeInvalidStatus},
	}
	for _, c := range cases {
		got, err := Next(c.from, c.action)
		if c.code == "" {
			require.NoError(t, err, "%s %s", c.from, c.action)
			assert.Equal(t, c.to, got, "%s %s", c.from, c.action)
		} else {
			assert.True(t, apperror.HasCode(err, c.code), "%s %s: %v", c.from, c.action, err)
		}
	}
	_, err := Next(StatusPending, "hapus")
	assert.Error(t, err)
}

func ooxml(t *testing.T) []byte {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.Create("[Content_Types].xml")
	require.NoError(t, err)
	_, _ = f.Write([]byte("<Types/>"))
	require.NoError(t, w.Close())
	return buf.Bytes()
}

func TestValidateFile(t *testing.T) {
	pdf := []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")
	png := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	mime, err := ValidateFile("prota.PDF", pdf, 1024)
	require.NoError(t, err)
	assert.Equal(t, "application/pdf", mime)
	mime, err = ValidateFile("modul.docx", ooxml(t), 1024)
	require.NoError(t, err)
	assert.Contains(t, mime, "wordprocessingml")
	_, err = ValidateFile("promes.xlsx", ooxml(t), 1024)
	require.NoError(t, err)
	_, err = ValidateFile("foto.png", png, 1024)
	require.NoError(t, err)

	_, err = ValidateFile("skrip.exe", pdf, 1024)
	assert.True(t, apperror.HasCode(err, CodeUnsupportedType))
	_, err = ValidateFile("palsu.pdf", png, 1024)
	assert.True(t, apperror.HasCode(err, CodeUnsupportedType), "isi tidak sesuai ekstensi")
	_, err = ValidateFile("palsu.docx", pdf, 1024)
	assert.True(t, apperror.HasCode(err, CodeUnsupportedType))
	_, err = ValidateFile("besar.pdf", append(pdf, make([]byte, 2048)...), 1024)
	assert.True(t, apperror.HasCode(err, CodeFileTooLarge))
	_, err = ValidateFile("kosong.pdf", nil, 1024)
	assert.Error(t, err)
}

type fixture struct {
	t1, t2       uuid.UUID
	mtk, bin     uuid.UUID
	x1, x2, xi1  uuid.UUID
	prota, modul DocType
	assignments  []Assignment
}

func newFixture() fixture {
	f := fixture{t1: uuid.New(), t2: uuid.New(), mtk: uuid.New(), bin: uuid.New(), x1: uuid.New(), x2: uuid.New(), xi1: uuid.New()}
	f.prota = DocType{ID: uuid.New(), Code: "PROTA", Name: "Program Tahunan", Scope: ScopeSubject, IsRequired: true, IsActive: true, SortOrder: 10}
	f.modul = DocType{ID: uuid.New(), Code: "MODUL", Name: "Modul Ajar", Scope: ScopeClass, IsRequired: true, IsActive: true, SortOrder: 20}
	a := func(teacher uuid.UUID, tn string, class uuid.UUID, cn string, grade int16, subject uuid.UUID, sn string) Assignment {
		return Assignment{TeacherID: teacher, TeacherName: tn, ClassID: class, ClassName: cn, GradeLevel: grade,
			SubjectID: subject, SubjectName: sn}
	}
	f.assignments = []Assignment{
		a(f.t1, "Bu Sari", f.x1, "X-1", 10, f.mtk, "Matematika"),
		a(f.t1, "Bu Sari", f.x2, "X-2", 10, f.mtk, "Matematika"),
		a(f.t1, "Bu Sari", f.xi1, "XI-1", 11, f.mtk, "Matematika"),
		a(f.t2, "Pak Budi", f.x1, "X-1", 10, f.mtk, "Matematika"), // team teaching
		a(f.t2, "Pak Budi", f.x1, "X-1", 10, f.bin, "Bahasa Indonesia"),
	}
	return f
}

func TestDeriveObligations(t *testing.T) {
	f := newFixture()
	inactive := DocType{ID: uuid.New(), Code: "LAMA", Name: "Lama", Scope: ScopeSubject, IsRequired: true, IsActive: false}
	skipped := DocType{ID: uuid.New(), Code: "KKM", Name: "KKM", Scope: ScopeSubject, IsRequired: true, IsActive: true}
	due := date.MustParse("2026-08-15")
	rules := Rules([]DocType{f.modul, f.prota, inactive, skipped}, []Requirement{
		{DocTypeID: f.prota.ID, DueDate: &due, IsActive: true},
		{DocTypeID: skipped.ID, IsActive: false},
	})
	require.Len(t, rules, 2, "jenis nonaktif dan yang dikecualikan semester ini tidak diminta")
	assert.Equal(t, "PROTA", rules[0].Type.Code, "urut sort_order")
	assert.Equal(t, due, *rules[0].DueDate)
	assert.Nil(t, rules[1].DueDate)

	obs := Derive(rules, f.assignments)
	// Bu Sari: Prota MTK X (X-1, X-2), Prota MTK XI, Modul X-1, X-2, XI-1 = 5
	// Pak Budi: Prota BIN X, Modul BIN X-1, Prota MTK X, Modul MTK X-1 = 4
	require.Len(t, obs, 9)
	var sari []Obligation
	for _, o := range obs {
		if o.TeacherID == f.t1 {
			sari = append(sari, o)
		}
	}
	require.Len(t, sari, 5)
	protaX := sari[0]
	assert.Equal(t, f.prota.ID, protaX.DocTypeID)
	assert.EqualValues(t, 10, protaX.Key.GradeLevel)
	assert.Equal(t, uuid.Nil, protaX.ClassID)
	assert.Equal(t, []string{"X-1", "X-2"}, protaX.Classes, "scope subject menggabungkan kelas setingkat")
	assert.Equal(t, StatusPending, protaX.Status())
	classObs := 0
	for _, o := range sari {
		if o.DocTypeID == f.modul.ID {
			classObs++
			assert.NotEqual(t, uuid.Nil, o.ClassID)
			assert.Zero(t, o.Key.GradeLevel)
			assert.EqualValues(t, map[uuid.UUID]int16{f.x1: 10, f.x2: 10, f.xi1: 11}[o.ClassID], o.GradeLevel)
		}
	}
	assert.Equal(t, 3, classObs, "scope class satu per kelas")

	// Pasangkan pengumpulan; pengumpulan tanpa kewajiban dikembalikan terpisah.
	g := int16(10)
	sub := SubmissionRow{Submission: Submission{ID: uuid.New(), DocTypeID: f.prota.ID, TeacherID: f.t1, SubjectID: f.mtk,
		GradeLevel: &g, Status: StatusApproved}}
	cls := f.x2
	orphan := SubmissionRow{Submission: Submission{ID: uuid.New(), DocTypeID: f.modul.ID, TeacherID: f.t2, SubjectID: f.mtk,
		ClassID: &cls, Status: StatusSubmitted}}
	left := Attach(obs, []SubmissionRow{sub, orphan})
	require.Len(t, left, 1)
	assert.Equal(t, orphan.ID, left[0].ID)
	for _, o := range obs {
		if o.Key == KeyOf(&sub.Submission) {
			assert.Equal(t, StatusApproved, o.Status())
		}
	}
}

func TestOverdueAndCompleteness(t *testing.T) {
	f := newFixture()
	due := date.MustParse("2026-08-15")
	optional := DocType{ID: uuid.New(), Code: "JURNAL", Name: "Jurnal Refleksi", Scope: ScopeSubject, IsRequired: false, IsActive: true, SortOrder: 30}
	rules := Rules([]DocType{f.prota, f.modul, optional}, []Requirement{{DocTypeID: f.prota.ID, DueDate: &due, IsActive: true}})
	obs := Derive(rules, f.assignments)
	require.Len(t, obs, 9+4, "jenis tidak wajib tetap menjadi kewajiban (tidak dihitung di rekap)")

	set := func(key Key, status string) {
		for i := range obs {
			if obs[i].Key == key {
				obs[i].Submission = &SubmissionRow{Submission: Submission{Status: status}}
				return
			}
		}
		t.Fatalf("kunci tidak ditemukan")
	}
	set(Key{DocTypeID: f.prota.ID, TeacherID: f.t1, SubjectID: f.mtk, GradeLevel: 10}, StatusApproved)
	set(Key{DocTypeID: f.prota.ID, TeacherID: f.t1, SubjectID: f.mtk, GradeLevel: 11}, StatusRevision)
	set(Key{DocTypeID: f.modul.ID, TeacherID: f.t1, SubjectID: f.mtk, ClassID: f.x1}, StatusSubmitted)
	set(Key{DocTypeID: f.modul.ID, TeacherID: f.t2, SubjectID: f.bin, ClassID: f.x1}, StatusApproved)

	before, after := date.MustParse("2026-08-15"), date.MustParse("2026-08-16")
	for _, o := range obs {
		assert.False(t, o.Overdue(before), "belum lewat pada hari batas")
	}

	school, teachers, subjects, types := Completeness(obs, after)
	// Wajib: 9. Diterima 2, diajukan 1, revisi 1, belum 5.
	assert.Equal(t, 9, school.Required)
	assert.Equal(t, 2, school.Approved)
	assert.Equal(t, 1, school.Submitted)
	assert.Equal(t, 1, school.Revision)
	assert.Equal(t, 5, school.Pending)
	// Lewat batas: Prota belum/revisi = Sari XI (revisi), Budi MTK X, Budi BIN X = 3.
	assert.Equal(t, 3, school.Overdue)
	assert.Equal(t, 22.2, school.CompletionPercent)
	assert.Equal(t, 33.3, school.ProgressPercent)

	require.Len(t, teachers, 2)
	assert.Equal(t, "Bu Sari", teachers[0].Name)
	assert.Equal(t, 5, teachers[0].Counts.Required)
	assert.Equal(t, 20.0, teachers[0].Counts.CompletionPercent)
	assert.Equal(t, 40.0, teachers[0].Counts.ProgressPercent)
	assert.Equal(t, 25.0, teachers[1].Counts.CompletionPercent)

	require.Len(t, subjects, 2)
	assert.Equal(t, "Bahasa Indonesia", subjects[0].Name)
	assert.Equal(t, 2, subjects[0].Counts.Required)
	assert.Equal(t, 50.0, subjects[0].Counts.CompletionPercent)

	require.Len(t, types, 2, "jenis tidak wajib tidak muncul")
	assert.Equal(t, "PROTA", types[0].Extra)
	assert.Equal(t, 4, types[0].Counts.Required)
	assert.Equal(t, 3, types[0].Counts.Overdue)
	assert.Equal(t, 5, types[1].Counts.Required)

	var empty Counts
	empty.finish()
	assert.Zero(t, empty.CompletionPercent, "tanpa kewajiban tidak membagi nol")
}

// presetRepo mensimulasikan INSERT ... ON CONFLICT DO NOTHING per (sekolah, kode).
type presetRepo struct {
	Repository
	types []DocType
}

func (r *presetRepo) InsertTypesIgnore(_ context.Context, types []DocType) ([]string, error) {
	saved := []string{}
	for _, t := range types {
		dup := false
		for _, x := range r.types {
			if x.SchoolID == t.SchoolID && strings.EqualFold(x.Code, t.Code) {
				dup = true
			}
		}
		if !dup {
			r.types = append(r.types, t)
			saved = append(saved, t.Code)
		}
	}
	return saved, nil
}

func (r *presetRepo) ListTypes(_ context.Context, schoolID uuid.UUID) ([]DocType, error) {
	out := []DocType{}
	for _, t := range r.types {
		if t.SchoolID == schoolID {
			out = append(out, t)
		}
	}
	return out, nil
}

func TestLoadPresetIdempotent(t *testing.T) {
	school := uuid.New()
	repo := &presetRepo{}
	svc := &Service{repo: repo}
	actor := identity.Identity{UserID: uuid.New(), SchoolID: &school}

	res, err := svc.LoadPreset(context.Background(), actor, PresetRequest{Preset: "merdeka"})
	require.NoError(t, err)
	assert.Equal(t, []string{"MODUL_AJAR", "ATP", "PROTA", "PROMES", "KKTP"}, res.Created)
	assert.Empty(t, res.Skipped)
	assert.Len(t, res.Items, 5)
	assert.EqualValues(t, 10, res.Items[0].SortOrder)

	res, err = svc.LoadPreset(context.Background(), actor, PresetRequest{Preset: "merdeka"})
	require.NoError(t, err)
	assert.Empty(t, res.Created, "muat ulang tidak menggandakan")
	assert.Len(t, res.Skipped, 5)
	assert.Len(t, res.Items, 5)

	res, err = svc.LoadPreset(context.Background(), actor, PresetRequest{Preset: "k13"})
	require.NoError(t, err)
	assert.Equal(t, []string{"RPP", "SILABUS", "KKM"}, res.Created, "PROTA dan PROMES sudah ada")
	assert.Equal(t, []string{"PROTA", "PROMES"}, res.Skipped)
	assert.Len(t, res.Items, 8)

	_, err = svc.LoadPreset(context.Background(), actor, PresetRequest{Preset: "kurikulum-lain"})
	assert.Error(t, err)
}
