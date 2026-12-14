package exam

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// Candidate adalah soal bank yang akan dimasukkan ke paket (modul question lewat adapter).
type Candidate struct {
	ID               uuid.UUID
	Status           string
	CurrentVersionID uuid.UUID
	DefaultPoints    float64
	Visible          bool
	Supported        bool
}

// QuestionSource menyediakan data soal bank untuk paket.
type QuestionSource interface {
	ExamCandidates(ctx context.Context, actor identity.Identity, schoolID uuid.UUID, ids []uuid.UUID) ([]Candidate, error)
}

// SubjectChecker memeriksa mata pelajaran (modul subject).
type SubjectChecker interface {
	IsUsable(ctx context.Context, schoolID, subjectID uuid.UUID) (bool, error)
}

// Transactor menjalankan beberapa operasi dalam satu transaksi.
type Transactor interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

// Service berisi logika bisnis paket ujian. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo      Repository
	questions QuestionSource
	subjects  SubjectChecker
	tx        Transactor
}

func NewService(repo Repository, questions QuestionSource, subjects SubjectChecker, tx Transactor) *Service {
	return &Service{repo: repo, questions: questions, subjects: subjects, tx: tx}
}

// manageAll: admin sekolah/platform mengelola semua paket di sekolahnya (aturan kepemilikan).
func manageAll(actor identity.Identity) bool {
	return actor.RoleCode == identity.RoleSchoolAdmin || actor.RoleCode == identity.RoleSuperAdmin
}

func canEdit(actor identity.Identity, e *Exam) bool {
	return manageAll(actor) || e.CreatedBy == actor.UserID
}

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]ExamResponse, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(q.Page, q.Limit)
	f := ListFilter{SchoolID: schoolID, SubjectID: q.SubjectID, Status: q.Status, Search: strings.TrimSpace(q.Search),
		Offset: p.Offset(), Limit: p.Limit}
	if q.Mine {
		f.CreatedBy = &actor.UserID
	}
	rows, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]ExamResponse, 0, len(rows))
	for i := range rows {
		out = append(out, toResponse(&rows[i], canEdit(actor, &rows[i].Exam), nil))
	}
	return out, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ExamResponse, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, actor, row)
}

func (s *Service) Create(ctx context.Context, actor identity.Identity, req ExamRequest) (*ExamResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	if actor.IsPlatform() {
		return nil, apperror.Forbidden("Paket ujian hanya dapat dibuat oleh pengguna sekolah")
	}
	e := &Exam{SchoolID: schoolID, Status: StatusDraft, CreatedBy: actor.UserID}
	if err := s.apply(ctx, e, req); err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, e); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &schoolID, e.ID)
}

// Update mengubah data paket (hanya draft).
func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req ExamRequest) (*ExamResponse, error) {
	row, err := s.findDraft(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if err := s.apply(ctx, &row.Exam, req); err != nil {
		return nil, err
	}
	// Bagian yang dihapus tidak boleh masih dipakai soal.
	if err := s.checkSectionsUsed(ctx, &row.Exam); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, &row.Exam); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Delete menghapus paket draft (soft delete). Paket yang sudah dipublikasikan diarsipkan saja.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	row, err := s.findDraft(ctx, actor, schoolParam, id)
	if err != nil {
		return err
	}
	return mapRepoError(s.repo.SoftDelete(ctx, row.SchoolID, id))
}

// SetQuestions mengganti seluruh soal paket draft (aturan 2): soal harus active, terlihat oleh
// aktor, dan jenisnya didukung; versi = versi aktif saat ditambahkan; bobot default dari versi.
func (s *Service) SetQuestions(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req SetQuestionsRequest) (*ExamResponse, error) {
	row, err := s.findDraft(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	sections := sectionNos(&row.Exam)
	ids := make([]uuid.UUID, 0, len(req.Items))
	seen := map[uuid.UUID]bool{}
	for i, it := range req.Items {
		if seen[it.QuestionID] {
			return nil, itemError(i, "question_id", "soal dimasukkan lebih dari sekali")
		}
		seen[it.QuestionID] = true
		ids = append(ids, it.QuestionID)
	}
	cands, err := s.questions.ExamCandidates(ctx, actor, row.SchoolID, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	byID := make(map[uuid.UUID]Candidate, len(cands))
	for _, c := range cands {
		byID[c.ID] = c
	}

	items := make([]ExamQuestion, 0, len(req.Items))
	for i, it := range req.Items {
		c, ok := byID[it.QuestionID]
		switch {
		case !ok || !c.Visible:
			return nil, itemError(i, "question_id", "soal tidak ditemukan")
		case c.Status != "active":
			return nil, itemError(i, "question_id", "hanya soal berstatus active yang dapat dimasukkan ke paket")
		case !c.Supported:
			return nil, itemError(i, "question_id", "jenis soal belum didukung")
		}
		section := it.SectionNo
		if section == 0 {
			section = 1
		}
		if !sections[section] {
			return nil, itemError(i, "section_no", "bagian tidak ada di paket")
		}
		points := c.DefaultPoints
		if it.Points != nil {
			points = *it.Points
		}
		items = append(items, ExamQuestion{
			SchoolID: row.SchoolID, ExamID: id, QuestionID: c.ID, QuestionVersionID: c.CurrentVersionID,
			Position: int16(i + 1), SectionNo: section, Points: points,
		})
	}
	if err := s.repo.ReplaceQuestions(ctx, id, items); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Publish mempublikasikan paket. Trigger database mengunci semua versi soal dan mengisi jumlah
// soal serta total bobot; paket tanpa soal ditolak (409).
func (s *Service) Publish(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ExamResponse, error) {
	row, err := s.findDraft(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetStatus(ctx, row.SchoolID, id, StatusPublished); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Archive menyembunyikan paket yang sudah dipublikasikan dari pilihan jadwal baru.
func (s *Service) Archive(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ExamResponse, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status != StatusPublished {
		return nil, apperror.BadRequest("Hanya paket yang sudah dipublikasikan yang dapat diarsipkan")
	}
	if err := s.repo.SetStatus(ctx, row.SchoolID, id, StatusArchived); err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &row.SchoolID, id)
}

// Duplicate membuat draft baru dari paket mana pun dengan versi aktif terbaru tiap soal
// (soal yang sudah dihapus dilewati).
func (s *Service) Duplicate(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ExamResponse, error) {
	src, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if actor.IsPlatform() {
		return nil, apperror.Forbidden("Paket ujian hanya dapat dibuat oleh pengguna sekolah")
	}
	qs, err := s.repo.Questions(ctx, id)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	ids := make([]uuid.UUID, 0, len(qs))
	for _, q := range qs {
		ids = append(ids, q.QuestionID)
	}
	cands, err := s.questions.ExamCandidates(ctx, actor, src.SchoolID, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	current := map[uuid.UUID]uuid.UUID{}
	for _, c := range cands {
		current[c.ID] = c.CurrentVersionID
	}

	e := &Exam{SchoolID: src.SchoolID, SubjectID: src.SubjectID, Title: truncate(src.Title+" (salinan)", 200),
		Description: src.Description, GradeLevel: src.GradeLevel, Sections: src.Sections, Status: StatusDraft,
		CreatedBy: actor.UserID}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, e); err != nil {
			return err
		}
		items := make([]ExamQuestion, 0, len(qs))
		for _, q := range qs {
			v, ok := current[q.QuestionID]
			if !ok {
				continue
			}
			items = append(items, ExamQuestion{SchoolID: e.SchoolID, ExamID: e.ID, QuestionID: q.QuestionID,
				QuestionVersionID: v, Position: int16(len(items) + 1), SectionNo: q.SectionNo, Points: q.Points})
		}
		return s.repo.ReplaceQuestions(ctx, e.ID, items)
	})
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.Get(ctx, actor, &e.SchoolID, e.ID)
}

// Info dipakai modul jadwal dan pengerjaan lewat adapter.
func (s *Service) Info(ctx context.Context, schoolID, id uuid.UUID) (*ExamInfo, error) {
	row, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return &ExamInfo{ID: row.ID, SchoolID: row.SchoolID, SubjectID: row.SubjectID, Title: row.Title,
		Status: row.Status, TotalPoints: row.TotalPoints, Sections: parseSections(row.Sections)}, nil
}

// ReplaceVersion dipakai modul attempt untuk koreksi kunci: versi pengganti harus milik soal yang
// sama (foreign key) dengan konten dan stimulus identik (trigger).
func (s *Service) ReplaceVersion(ctx context.Context, schoolID, examQuestionID, versionID uuid.UUID) error {
	err := s.repo.SetQuestionVersion(ctx, schoolID, examQuestionID, versionID)
	if errors.Is(err, ErrNotFound) {
		return apperror.NotFound("Soal paket tidak ditemukan")
	}
	if errors.Is(err, ErrInvalid) {
		return apperror.Validation([]apperror.FieldError{{Field: "question_version_id", Message: "versi bukan milik soal yang sama"}})
	}
	return mapRepoError(err)
}

// ---- helper ----

func (s *Service) find(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ExamRow, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	row, err := s.repo.Find(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	return row, nil
}

func (s *Service) findEditable(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ExamRow, error) {
	row, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if !canEdit(actor, &row.Exam) {
		return nil, apperror.Forbidden("Paket ujian milik guru lain hanya dapat dilihat atau diduplikat")
	}
	return row, nil
}

func (s *Service) findDraft(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*ExamRow, error) {
	row, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if row.Status != StatusDraft {
		return nil, apperror.Conflict("Paket ujian sudah dipublikasikan sehingga tidak dapat diubah; duplikat paket untuk membuat perubahan")
	}
	return row, nil
}

func (s *Service) apply(ctx context.Context, e *Exam, req ExamRequest) error {
	usable, err := s.subjects.IsUsable(ctx, e.SchoolID, req.SubjectID)
	if err != nil {
		return apperror.Internal(err)
	}
	if !usable {
		return apperror.Validation([]apperror.FieldError{{Field: "subject_id", Message: "mata pelajaran tidak ditemukan atau nonaktif"}})
	}
	seen := map[int16]bool{}
	for i, sec := range req.Sections {
		if seen[sec.No] {
			return apperror.Validation([]apperror.FieldError{{Field: "sections[" + itoa(i) + "].no", Message: "nomor bagian dipakai lebih dari sekali"}})
		}
		seen[sec.No] = true
	}
	sections := req.Sections
	if sections == nil {
		sections = []Section{}
	}
	raw, err := json.Marshal(sections)
	if err != nil {
		return apperror.Internal(err)
	}
	e.SubjectID, e.Title, e.GradeLevel, e.Sections = req.SubjectID, strings.TrimSpace(req.Title), req.GradeLevel, raw
	if d := strings.TrimSpace(req.Description); d != "" {
		e.Description = &d
	} else {
		e.Description = nil
	}
	return nil
}

func (s *Service) checkSectionsUsed(ctx context.Context, e *Exam) error {
	qs, err := s.repo.Questions(ctx, e.ID)
	if err != nil {
		return apperror.Internal(err)
	}
	valid := sectionNos(e)
	for _, q := range qs {
		if !valid[q.SectionNo] {
			return apperror.Validation([]apperror.FieldError{{Field: "sections", Message: "bagian " + itoa(int(q.SectionNo)) + " masih dipakai soal"}})
		}
	}
	return nil
}

func (s *Service) detail(ctx context.Context, actor identity.Identity, row *ExamRow) (*ExamResponse, error) {
	qs, err := s.repo.Questions(ctx, row.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := toResponse(row, canEdit(actor, &row.Exam), qs)
	return &res, nil
}

// sectionNos mengembalikan nomor bagian yang sah; paket tanpa bagian hanya punya bagian 1.
func sectionNos(e *Exam) map[int16]bool {
	out := map[int16]bool{}
	for _, sec := range parseSections(e.Sections) {
		out[sec.No] = true
	}
	if len(out) == 0 {
		out[1] = true
	}
	return out
}

func parseSections(raw []byte) []Section {
	var secs []Section
	_ = json.Unmarshal(raw, &secs)
	if secs == nil {
		secs = []Section{}
	}
	return secs
}

func toResponse(row *ExamRow, canEdit bool, qs []ExamQuestionRow) ExamResponse {
	res := ExamResponse{
		ID: row.ID, SchoolID: row.SchoolID, SubjectID: row.SubjectID, SubjectName: row.SubjectName, Title: row.Title,
		Description: row.Description, GradeLevel: row.GradeLevel, Sections: parseSections(row.Sections),
		Status: row.Status, QuestionCount: int(row.QuestionCount), TotalPoints: row.TotalPoints,
		PublishedAt: row.PublishedAt, CreatedBy: row.CreatedBy, CreatorName: row.CreatorName, CanEdit: canEdit,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if qs != nil {
		res.Questions = make([]ExamQuestionResponse, 0, len(qs))
		total := 0.0
		for _, q := range qs {
			res.Questions = append(res.Questions, ExamQuestionResponse{
				ID: q.ID, QuestionID: q.QuestionID, QuestionVersionID: q.QuestionVersionID, VersionNo: q.VersionNo,
				TypeCode: q.TypeCode, Preview: truncate(q.SearchText, 200), Position: q.Position,
				SectionNo: q.SectionNo, Points: q.Points,
			})
			total += q.Points
		}
		if row.Status == StatusDraft { // total draft dihitung langsung; setelah publish diisi trigger
			res.QuestionCount, res.TotalPoints = len(qs), total
		}
	}
	return res
}

func itemError(i int, field, msg string) error {
	return apperror.Validation([]apperror.FieldError{{Field: "items[" + itoa(i) + "]." + field, Message: msg}})
}

func itoa(i int) string { return strconv.Itoa(i) }

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func mapRepoError(err error) error {
	var ge *GuardError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ge):
		return apperror.Conflict(ge.Message)
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Paket ujian tidak ditemukan")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data paket tidak konsisten dengan data sekolah")
	default:
		return apperror.Internal(err)
	}
}
