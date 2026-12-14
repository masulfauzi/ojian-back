package question

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/modules/question/grader"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/cache"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

const (
	// maxQuestionBytes membatasi total ukuran content + answer_key + scoring per soal.
	maxQuestionBytes = 256 * 1024
	maxJSONDepth     = 20
	maxSearchText    = 10000
	defaultScoring   = `{"mode":"all_or_nothing"}`
)

// SubjectChecker memeriksa mata pelajaran (modul subject).
type SubjectChecker interface {
	IsUsable(ctx context.Context, schoolID, subjectID uuid.UUID) (bool, error)
}

// MediaChecker memeriksa media yang direferensikan soal (modul media).
type MediaChecker interface {
	ExistingIDs(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Service berisi logika bisnis bank soal. Tidak mengenal Fiber maupun GORM.
type Service struct {
	repo     Repository
	subjects SubjectChecker
	media    MediaChecker
	// Versi terkunci tidak pernah berubah, jadi aman di-cache untuk pengerjaan dan penilaian.
	locked  *cache.Cache[uuid.UUID, *QuestionVersion]
	stimuli *cache.Cache[uuid.UUID, *StudentVersion]
}

func NewService(repo Repository, subjects SubjectChecker, media MediaChecker) *Service {
	return &Service{repo: repo, subjects: subjects, media: media,
		locked:  cache.New[uuid.UUID, *QuestionVersion](30 * time.Minute),
		stimuli: cache.New[uuid.UUID, *StudentVersion](30 * time.Minute)}
}

// preparedVersion adalah isi versi yang sudah disanitasi dan divalidasi.
type preparedVersion struct {
	content, key, scoring json.RawMessage
	explanation           *string
	points                float64
	stimulusID            *uuid.UUID
	media                 []uuid.UUID
	searchText            string
}

// ---- akses (aturan 1) ----

// manageAll: admin sekolah/platform mengelola semua soal di sekolahnya. Ini aturan kepemilikan
// (bukan hak akses menu), sehingga memakai kode role aktif.
func manageAll(actor identity.Identity) bool {
	return actor.RoleCode == identity.RoleSchoolAdmin || actor.RoleCode == identity.RoleSuperAdmin
}

func canView(actor identity.Identity, q *Question) bool {
	return manageAll(actor) || q.CreatedBy == actor.UserID || q.Visibility == VisibilitySchool
}

func canEdit(actor identity.Identity, q *Question) bool {
	return manageAll(actor) || q.CreatedBy == actor.UserID
}

// find mengambil soal yang boleh dilihat aktor (soal orang lain yang private dijawab 404).
func (s *Service) find(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*Question, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	q, err := s.repo.FindQuestion(ctx, schoolID, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if !canView(actor, q) {
		return nil, apperror.NotFound("Soal tidak ditemukan")
	}
	return q, nil
}

func (s *Service) findEditable(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*Question, error) {
	q, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if !canEdit(actor, q) {
		return nil, apperror.Forbidden("Soal milik guru lain hanya dapat dilihat; salin dulu untuk mengubahnya")
	}
	return q, nil
}

// requireSchoolUser: pembuat soal/stimulus dicatat dengan FK (user, sekolah), sehingga akun
// platform tidak dapat membuat data bank soal.
func requireSchoolUser(actor identity.Identity) error {
	if actor.IsPlatform() {
		return apperror.Forbidden("Bank soal hanya dapat diisi oleh pengguna sekolah")
	}
	return nil
}

// ---- jenis soal ----

func (s *Service) Types(ctx context.Context) ([]QuestionTypeResponse, error) {
	types, err := s.repo.ListTypes(ctx)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make([]QuestionTypeResponse, 0, len(types))
	for _, t := range types {
		if _, ok := grader.Get(t.Code); ok {
			out = append(out, QuestionTypeResponse{Code: t.Code, Name: t.Name, Grading: t.Grading})
		}
	}
	return out, nil
}

// ---- soal ----

func (s *Service) List(ctx context.Context, actor identity.Identity, q ListQuery) ([]QuestionListItem, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	p := pagination.New(q.Page, q.Limit)
	f := ListFilter{SchoolID: schoolID, SubjectID: q.SubjectID, TypeCode: q.TypeCode, Status: q.Status,
		Tags: q.Tags, Search: strings.TrimSpace(q.Search), Offset: p.Offset(), Limit: p.Limit}
	if !manageAll(actor) {
		f.ViewerID = &actor.UserID
	}
	if q.Mine {
		f.CreatedBy = &actor.UserID
	}
	rows, total, err := s.repo.List(ctx, f)
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	items := make([]QuestionListItem, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		tags := []string(r.Tags)
		if tags == nil {
			tags = []string{}
		}
		preview := r.SearchText
		if rs := []rune(preview); len(rs) > 200 {
			preview = string(rs[:200])
		}
		items = append(items, QuestionListItem{
			ID: r.ID, TypeCode: r.TypeCode, SubjectID: r.SubjectID, SubjectName: r.SubjectName, Status: r.Status,
			Visibility: r.Visibility, GradeLevel: r.GradeLevel, Difficulty: r.Difficulty, Topic: r.Topic, Tags: tags,
			Preview: preview, VersionNo: r.VersionNo, DefaultPoints: r.DefaultPoints, CreatedBy: r.CreatedBy,
			CreatorName: r.CreatorName, CanEdit: canEdit(actor, &r.Question), CreatedAt: r.CreatedAt,
		})
	}
	return items, pagination.NewMeta(p, total), nil
}

func (s *Service) Get(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*QuestionResponse, error) {
	q, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	return s.response(ctx, actor, q)
}

// Create membuat soal beserta versi 1 dalam satu transaksi. Soal baru berstatus draft.
func (s *Service) Create(ctx context.Context, actor identity.Identity, req CreateQuestionRequest) (*QuestionResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	if err := requireSchoolUser(actor); err != nil {
		return nil, err
	}
	pv, err := s.prepare(ctx, schoolID, req.TypeCode, req.QuestionInput, true)
	if err != nil {
		return nil, err
	}
	q := &Question{SchoolID: schoolID, TypeCode: req.TypeCode, CreatedBy: actor.UserID, Status: StatusDraft}
	applyMeta(q, req.QuestionInput, pv)
	if q.Visibility == "" {
		q.Visibility = VisibilityPrivate
	}
	v := newVersion(q, 1, actor.UserID, pv)
	if err := s.repo.CreateQuestion(ctx, q, v, pv.media); err != nil {
		return nil, mapRepoError(err)
	}
	return s.response(ctx, actor, q)
}

// Update menerapkan aturan versi (aturan 4): versi aktif yang belum terkunci diubah di tempat;
// bila sudah terkunci (dipakai ujian), dibuat versi baru. Jenis soal tidak dapat diubah.
func (s *Service) Update(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req UpdateQuestionRequest) (*QuestionResponse, error) {
	q, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	pv, err := s.prepare(ctx, q.SchoolID, q.TypeCode, req.QuestionInput, false)
	if err != nil {
		return nil, err
	}
	current, err := s.repo.FindVersion(ctx, *q.CurrentVersionID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	applyMeta(q, req.QuestionInput, pv)

	if !current.IsLocked {
		current.StimulusID, current.Content, current.AnswerKey = pv.stimulusID, []byte(pv.content), []byte(pv.key)
		current.Scoring, current.DefaultPoints, current.Explanation = []byte(pv.scoring), pv.points, pv.explanation
		err = s.repo.UpdateInPlace(ctx, q, current, pv.media)
	} else {
		no, nerr := s.repo.NextVersionNo(ctx, q.ID)
		if nerr != nil {
			return nil, apperror.Internal(nerr)
		}
		err = s.repo.AddVersion(ctx, q, newVersion(q, no, actor.UserID, pv), pv.media)
	}
	if err != nil {
		return nil, mapRepoError(err)
	}
	return s.response(ctx, actor, q)
}

// SetStatus mengubah status (draft, active, archived). Hanya soal active yang boleh dipakai ujian.
func (s *Service) SetStatus(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, req StatusRequest) (*QuestionResponse, error) {
	q, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if err := s.repo.SetStatus(ctx, q.SchoolID, q.ID, req.Status); err != nil {
		return nil, mapRepoError(err)
	}
	q.Status = req.Status
	return s.response(ctx, actor, q)
}

// Delete melakukan soft delete. Versi yang sudah dipakai ujian tetap tersimpan.
func (s *Service) Delete(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) error {
	q, err := s.findEditable(ctx, actor, schoolParam, id)
	if err != nil {
		return err
	}
	return mapRepoError(s.repo.SoftDelete(ctx, q.SchoolID, q.ID))
}

// Copy menyalin soal yang boleh dilihat ke bank milik penyalin: versi 1 dari versi aktif,
// copied_from_id terisi, visibility private, status draft (aturan 15).
func (s *Service) Copy(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) (*QuestionResponse, error) {
	src, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	if err := requireSchoolUser(actor); err != nil {
		return nil, err
	}
	sv, err := s.repo.FindVersion(ctx, *src.CurrentVersionID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	media, err := s.repo.VersionMedia(ctx, sv.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	q := &Question{
		SchoolID: src.SchoolID, TypeCode: src.TypeCode, SubjectID: src.SubjectID, CreatedBy: actor.UserID,
		Status: StatusDraft, Visibility: VisibilityPrivate, GradeLevel: src.GradeLevel, Difficulty: src.Difficulty,
		CognitiveLevel: src.CognitiveLevel, Topic: src.Topic, Tags: src.Tags, SearchText: src.SearchText,
		CopiedFromID: &src.ID,
	}
	v := &QuestionVersion{
		SchoolID: q.SchoolID, QuestionType: q.TypeCode, VersionNo: 1, StimulusID: sv.StimulusID, Content: sv.Content,
		AnswerKey: sv.AnswerKey, Scoring: sv.Scoring, DefaultPoints: sv.DefaultPoints, Explanation: sv.Explanation,
		CreatedBy: actor.UserID,
	}
	if err := s.repo.CreateQuestion(ctx, q, v, media); err != nil {
		return nil, mapRepoError(err)
	}
	return s.response(ctx, actor, q)
}

func (s *Service) Versions(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID) ([]VersionSummary, error) {
	q, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	vs, err := s.repo.ListVersions(ctx, q.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make([]VersionSummary, 0, len(vs))
	for _, v := range vs {
		out = append(out, VersionSummary{ID: v.ID, VersionNo: v.VersionNo, DefaultPoints: v.DefaultPoints,
			IsLocked: v.IsLocked, IsCurrent: q.CurrentVersionID != nil && *q.CurrentVersionID == v.ID,
			CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt})
	}
	return out, nil
}

func (s *Service) Version(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, no int) (*VersionResponse, error) {
	q, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	v, err := s.repo.FindVersionByNo(ctx, q.ID, no)
	if err != nil {
		return nil, mapRepoError(err)
	}
	media, err := s.repo.VersionMedia(ctx, v.ID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return toVersionResponse(v, media), nil
}

// Preview menampilkan versi aktif seperti yang dilihat siswa (jalur baca tanpa kunci).
func (s *Service) Preview(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, id uuid.UUID, seed int32) (*StudentQuestion, error) {
	q, err := s.find(ctx, actor, schoolParam, id)
	if err != nil {
		return nil, err
	}
	return s.StudentView(ctx, *q.CurrentVersionID, seed)
}

// StudentView menyajikan satu versi soal untuk siswa: diacak dengan seed, tanpa kunci, penilaian,
// maupun pembahasan. Dipakai juga oleh modul ujian.
func (s *Service) StudentView(ctx context.Context, versionID uuid.UUID, seed int32) (*StudentQuestion, error) {
	sv, err := s.repo.StudentVersion(ctx, versionID)
	if err != nil {
		return nil, mapRepoError(err)
	}
	g, ok := grader.Get(sv.QuestionType)
	if !ok {
		return nil, apperror.BadRequest("Jenis soal " + sv.QuestionType + " belum didukung")
	}
	content, err := g.PrepareForStudent(sv.Content.Raw(), seed)
	if err != nil {
		return nil, mapGraderError(err)
	}
	out := &StudentQuestion{QuestionVersionID: sv.ID, Type: sv.QuestionType, Content: content}
	if sv.StimulusID != nil && sv.StimulusTitle != nil && sv.StimulusBody != nil {
		out.Stimulus = &StimulusView{ID: *sv.StimulusID, Title: *sv.StimulusTitle, Body: *sv.StimulusBody}
	}
	return out, nil
}

// Validate menjalankan sanitasi dan validasi lalu mengembalikan pratinjau siswa tanpa menyimpan.
func (s *Service) Validate(ctx context.Context, actor identity.Identity, req ValidateQuestionRequest) (*ValidateResponse, error) {
	schoolID, err := actor.SchoolScope(req.SchoolID)
	if err != nil {
		return nil, err
	}
	pv, err := s.prepare(ctx, schoolID, req.TypeCode, req.QuestionInput, true)
	if err != nil {
		return nil, err
	}
	g, _ := grader.Get(req.TypeCode)
	preview, err := g.PrepareForStudent(pv.content, req.PreviewSeed)
	if err != nil {
		return nil, mapGraderError(err)
	}
	return &ValidateResponse{Valid: true, Content: pv.content, AnswerKey: pv.key, MediaIDs: pv.media,
		Preview: StudentQuestion{Type: req.TypeCode, Content: preview}}, nil
}

// ---- dipakai modul lain lewat adapter ----

// MediaInUse dipakai modul media (aturan 13).
func (s *Service) MediaInUse(ctx context.Context, mediaID uuid.UUID) (bool, error) {
	return s.repo.MediaInUse(ctx, mediaID)
}

// LockVersions mengunci versi soal (dipanggil modul ujian dalam transaksi publikasi; aturan 5).
func (s *Service) LockVersions(ctx context.Context, ids []uuid.UUID) error {
	return mapRepoError(s.repo.LockVersions(ctx, ids))
}

// ---- dipakai modul exam/attempt lewat adapter ----

// ExamCandidate adalah ringkasan soal untuk dimasukkan ke paket ujian.
type ExamCandidate struct {
	ID               uuid.UUID
	TypeCode         string
	Status           string
	CurrentVersionID uuid.UUID
	DefaultPoints    float64
	// Visible: boleh dipakai aktor (miliknya, dibagikan ke sekolah, atau aktor admin).
	Visible bool
	// Supported: jenis soal punya grader.
	Supported bool
}

// ExamCandidates mengembalikan soal yang diminta (yang tidak ada/terhapus tidak disertakan).
func (s *Service) ExamCandidates(ctx context.Context, actor identity.Identity, schoolID uuid.UUID, ids []uuid.UUID) ([]ExamCandidate, error) {
	rows, err := s.repo.FindMany(ctx, schoolID, ids)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	out := make([]ExamCandidate, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		if r.CurrentVersionID == nil {
			continue
		}
		_, supported := grader.Get(r.TypeCode)
		out = append(out, ExamCandidate{
			ID: r.ID, TypeCode: r.TypeCode, Status: r.Status, CurrentVersionID: *r.CurrentVersionID,
			DefaultPoints: r.DefaultPoints, Visible: canView(actor, &r.Question), Supported: supported,
		})
	}
	return out, nil
}

// GradingVersion adalah versi soal lengkap dengan kunci (jalur penilaian; hanya di server).
type GradingVersion struct {
	ID          uuid.UUID
	QuestionID  uuid.UUID
	SchoolID    uuid.UUID
	Type        string
	Content     json.RawMessage
	AnswerKey   json.RawMessage
	Scoring     json.RawMessage
	Explanation *string
	StimulusID  *uuid.UUID
}

// VersionForGrading membaca versi beserta kunci. JANGAN kirim hasilnya ke siswa kecuali lewat
// aturan pembahasan (review_visibility).
func (s *Service) VersionForGrading(ctx context.Context, versionID uuid.UUID) (*GradingVersion, error) {
	v, err := s.lockedVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	return &GradingVersion{ID: v.ID, QuestionID: v.QuestionID, SchoolID: v.SchoolID, Type: v.QuestionType,
		Content: v.Content.Raw(), AnswerKey: v.AnswerKey.Raw(), Scoring: v.Scoring.Raw(),
		Explanation: v.Explanation, StimulusID: v.StimulusID}, nil
}

// PresentForAttempt menyajikan soal kepada siswa yang sedang mengerjakan ujian: tanpa kunci,
// diacak deterministik dari seed, pengacakan opsi mengikuti jadwal (shuffleOptions) dan soal,
// serta ordering dijamin tidak tampil sesuai kunci.
func (s *Service) PresentForAttempt(ctx context.Context, versionID uuid.UUID, seed int32, shuffleOptions bool) (*StudentQuestion, error) {
	v, err := s.lockedVersion(ctx, versionID)
	if err != nil {
		return nil, err
	}
	content, err := grader.Present(v.QuestionType, v.Content.Raw(), v.AnswerKey.Raw(), seed, shuffleOptions)
	if err != nil {
		return nil, mapGraderError(err)
	}
	out := &StudentQuestion{QuestionVersionID: v.ID, Type: v.QuestionType, Content: content}
	if v.StimulusID != nil {
		sv, ok := s.stimuli.Get(v.ID)
		if !ok {
			if sv, err = s.repo.StudentVersion(ctx, v.ID); err != nil {
				return nil, mapRepoError(err)
			}
			s.stimuli.Set(v.ID, sv)
		}
		if sv.StimulusTitle != nil && sv.StimulusBody != nil {
			out.Stimulus = &StimulusView{ID: *v.StimulusID, Title: *sv.StimulusTitle, Body: *sv.StimulusBody}
		}
	}
	return out, nil
}

// lockedVersion membaca versi lengkap; versi terkunci disimpan di cache.
func (s *Service) lockedVersion(ctx context.Context, id uuid.UUID) (*QuestionVersion, error) {
	if v, ok := s.locked.Get(id); ok {
		return v, nil
	}
	v, err := s.repo.FindVersion(ctx, id)
	if err != nil {
		return nil, mapRepoError(err)
	}
	if v.IsLocked {
		s.locked.Set(id, v)
	}
	return v, nil
}

// ---- helper ----

// prepare memvalidasi jenis soal, mapel, stimulus, dan media; menyanitasi HTML; lalu menjalankan
// validasi grader (aturan 2 dan 3).
func (s *Service) prepare(ctx context.Context, schoolID uuid.UUID, typeCode string, in QuestionInput, isNew bool) (*preparedVersion, error) {
	g, ok := grader.Get(typeCode)
	t, err := s.repo.FindType(ctx, typeCode)
	if errors.Is(err, ErrNotFound) || !ok || (err == nil && isNew && !t.IsActive) {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "type_code", Message: "jenis soal tidak dikenal atau belum aktif"}})
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}

	usable, err := s.subjects.IsUsable(ctx, schoolID, in.SubjectID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	if !usable {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "subject_id", Message: "mata pelajaran tidak ditemukan atau nonaktif"}})
	}

	scoring := in.Scoring
	if len(strings.TrimSpace(string(scoring))) == 0 || string(scoring) == "null" {
		scoring = json.RawMessage(defaultScoring)
	}
	total := len(in.Content) + len(in.AnswerKey) + len(scoring)
	if total > maxQuestionBytes {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "content", Message: "ukuran soal melebihi 256 KB"}})
	}
	for field, raw := range map[string]json.RawMessage{"content": in.Content, "answer_key": in.AnswerKey, "scoring": scoring} {
		if err := grader.CheckLimits(raw, maxQuestionBytes, maxJSONDepth); err != nil {
			return nil, apperror.Validation([]apperror.FieldError{{Field: field, Message: err.Error()}})
		}
		if !isJSONObject(raw) {
			return nil, apperror.Validation([]apperror.FieldError{{Field: field, Message: "harus berupa objek JSON"}})
		}
	}

	content, err := sanitizeContent(in.Content)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "content", Message: "format tidak valid"}})
	}
	key, err := sanitizeKey(in.AnswerKey)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "answer_key", Message: "format tidak valid"}})
	}
	points := 1.0
	if in.DefaultPoints != nil {
		points = *in.DefaultPoints
	}
	if err := g.ValidateQuestion(content, key, scoring, points); err != nil {
		return nil, mapGraderError(err)
	}

	pv := &preparedVersion{content: content, key: key, scoring: scoring, points: points, stimulusID: in.StimulusID}
	if exp := strings.TrimSpace(in.Explanation); exp != "" {
		clean := SanitizeHTML(exp)
		pv.explanation = &clean
	}
	if in.StimulusID != nil {
		if _, err := s.repo.FindStimulus(ctx, schoolID, *in.StimulusID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return nil, apperror.Validation([]apperror.FieldError{{Field: "stimulus_id", Message: "teks bacaan tidak ditemukan"}})
			}
			return nil, apperror.Internal(err)
		}
	}

	pv.media = mediaIDs(derefString(pv.explanation), content, key)
	if len(pv.media) > 0 {
		found, err := s.media.ExistingIDs(ctx, schoolID, pv.media)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		for _, id := range pv.media {
			if !slices.Contains(found, id) {
				return nil, apperror.Validation([]apperror.FieldError{{Field: "content", Message: "media " + id.String() + " tidak ditemukan"}})
			}
		}
	}
	pv.searchText = plainText(content, maxSearchText)
	return pv, nil
}

func applyMeta(q *Question, in QuestionInput, pv *preparedVersion) {
	q.SubjectID, q.GradeLevel, q.Difficulty = in.SubjectID, in.GradeLevel, in.Difficulty
	q.CognitiveLevel, q.Topic = optional(in.CognitiveLevel), optional(in.Topic)
	tags := make([]string, 0, len(in.Tags))
	for _, t := range in.Tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t != "" && !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	q.Tags = tags
	if in.Visibility != "" {
		q.Visibility = in.Visibility
	}
	q.SearchText = pv.searchText
}

func newVersion(q *Question, no int, by uuid.UUID, pv *preparedVersion) *QuestionVersion {
	return &QuestionVersion{
		QuestionID: q.ID, SchoolID: q.SchoolID, QuestionType: q.TypeCode, VersionNo: no, StimulusID: pv.stimulusID,
		Content: []byte(pv.content), AnswerKey: []byte(pv.key), Scoring: []byte(pv.scoring),
		DefaultPoints: pv.points, Explanation: pv.explanation, CreatedBy: by,
	}
}

func (s *Service) response(ctx context.Context, actor identity.Identity, q *Question) (*QuestionResponse, error) {
	var vr *VersionResponse
	if q.CurrentVersionID != nil {
		v, err := s.repo.FindVersion(ctx, *q.CurrentVersionID)
		if err != nil {
			return nil, mapRepoError(err)
		}
		media, err := s.repo.VersionMedia(ctx, v.ID)
		if err != nil {
			return nil, apperror.Internal(err)
		}
		vr = toVersionResponse(v, media)
	}
	res := toQuestionResponse(q, canEdit(actor, q), vr)
	return &res, nil
}

func isJSONObject(raw json.RawMessage) bool {
	t := strings.TrimSpace(string(raw))
	return strings.HasPrefix(t, "{") && json.Valid(raw)
}

func optional(s string) *string {
	v := strings.TrimSpace(s)
	if v == "" {
		return nil
	}
	return &v
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// mapGraderError mengubah error validasi grader menjadi error validasi aplikasi.
func mapGraderError(err error) error {
	var ge *grader.Error
	if errors.As(err, &ge) {
		return apperror.Validation([]apperror.FieldError{{Field: ge.Field, Message: ge.Message}})
	}
	return apperror.Internal(err)
}

func mapRepoError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotFound):
		return apperror.NotFound("Soal atau data terkait tidak ditemukan")
	case errors.Is(err, ErrLocked):
		return apperror.Conflict("Versi soal terkunci karena sudah dipakai ujian")
	case errors.Is(err, ErrInvalid):
		return apperror.BadRequest("Data soal tidak konsisten dengan data sekolah (mapel, stimulus, atau pembuat)")
	default:
		return apperror.Internal(err)
	}
}
