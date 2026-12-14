package question

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

var (
	ErrNotFound = errors.New("soal tidak ditemukan")
	ErrLocked   = errors.New("versi soal terkunci")
	ErrInvalid  = errors.New("data soal tidak konsisten")
)

type ListFilter struct {
	SchoolID  uuid.UUID
	SubjectID *uuid.UUID
	TypeCode  string
	Status    string
	Tags      []string
	Search    string
	// ViewerID diisi untuk guru: hanya soal miliknya atau visibility = school. Nil = semua (admin).
	ViewerID *uuid.UUID
	// CreatedBy membatasi ke soal milik user tertentu (filter "mine").
	CreatedBy *uuid.UUID
	Offset    int
	Limit     int
}

type StimulusFilter struct {
	SchoolID uuid.UUID
	Search   string
	Offset   int
	Limit    int
}

// Repository adalah satu-satunya lapisan yang memakai GORM untuk tabel questions,
// question_versions, question_version_media, stimuli, dan question_types. Ada dua jalur baca versi
// yang terpisah: StudentVersion (tanpa kunci) dan FindVersion (dengan kunci, untuk editor/penilai).
type Repository interface {
	ListTypes(ctx context.Context) ([]QuestionType, error)
	FindType(ctx context.Context, code string) (*QuestionType, error)

	// CreateQuestion menyimpan soal + versi 1 + media dalam satu transaksi.
	CreateQuestion(ctx context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error
	FindQuestion(ctx context.Context, schoolID, id uuid.UUID) (*Question, error)
	// FindMany mengembalikan soal (yang belum dihapus) beserta versi aktifnya.
	FindMany(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]ListRow, error)
	List(ctx context.Context, f ListFilter) ([]ListRow, int64, error)
	// UpdateInPlace memperbarui metadata soal dan isi versi aktif (versi belum terkunci).
	UpdateInPlace(ctx context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error
	// AddVersion membuat versi baru dan menjadikannya versi aktif (versi lama terkunci).
	AddVersion(ctx context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error
	NextVersionNo(ctx context.Context, questionID uuid.UUID) (int, error)
	SetStatus(ctx context.Context, schoolID, id uuid.UUID, status string) error
	SoftDelete(ctx context.Context, schoolID, id uuid.UUID) error

	FindVersion(ctx context.Context, id uuid.UUID) (*QuestionVersion, error)
	FindVersionByNo(ctx context.Context, questionID uuid.UUID, no int) (*QuestionVersion, error)
	ListVersions(ctx context.Context, questionID uuid.UUID) ([]QuestionVersion, error)
	VersionMedia(ctx context.Context, versionID uuid.UUID) ([]uuid.UUID, error)
	// StudentVersion adalah jalur penyajian: hanya content + stimulus, tanpa kunci.
	StudentVersion(ctx context.Context, versionID uuid.UUID) (*StudentVersion, error)
	// LockVersions mengunci versi (dipanggil modul ujian saat ujian dipublikasikan).
	LockVersions(ctx context.Context, ids []uuid.UUID) error
	MediaInUse(ctx context.Context, mediaID uuid.UUID) (bool, error)

	CreateStimulus(ctx context.Context, s *Stimulus) error
	FindStimulus(ctx context.Context, schoolID, id uuid.UUID) (*Stimulus, error)
	ListStimuli(ctx context.Context, f StimulusFilter) ([]Stimulus, int64, error)
	UpdateStimulus(ctx context.Context, s *Stimulus) error
	DeleteStimulus(ctx context.Context, schoolID, id uuid.UUID) error
	// StimulusLocked: dipakai versi terkunci (tidak boleh diubah).
	StimulusLocked(ctx context.Context, id uuid.UUID) (bool, error)
	// StimulusInUse: dipakai versi aktif soal yang belum dihapus (tidak boleh dihapus).
	StimulusInUse(ctx context.Context, id uuid.UUID) (bool, error)
}

type gormRepository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) Repository {
	return &gormRepository{db: db}
}

func (r *gormRepository) conn(ctx context.Context) *gorm.DB {
	return database.Conn(ctx, r.db)
}

// ---- jenis soal ----

func (r *gormRepository) ListTypes(ctx context.Context) ([]QuestionType, error) {
	var types []QuestionType
	err := r.conn(ctx).Where("is_active").Order("sort_order").Find(&types).Error
	return types, err
}

func (r *gormRepository) FindType(ctx context.Context, code string) (*QuestionType, error) {
	var t QuestionType
	err := r.conn(ctx).First(&t, "code = ?", code).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &t, err
}

// ---- soal & versi ----

func (r *gormRepository) CreateQuestion(ctx context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error {
	return translate(r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		if q.ID == uuid.Nil {
			q.ID = uuid.New()
		}
		q.CurrentVersionID = nil
		if err := tx.Create(q).Error; err != nil {
			return err
		}
		v.QuestionID = q.ID
		if err := insertVersion(tx, v, media); err != nil {
			return err
		}
		q.CurrentVersionID = &v.ID
		return tx.Model(q).UpdateColumn("current_version_id", v.ID).Error
	}))
}

func insertVersion(tx *gorm.DB, v *QuestionVersion, media []uuid.UUID) error {
	if v.ID == uuid.Nil {
		v.ID = uuid.New()
	}
	if err := tx.Create(v).Error; err != nil {
		return err
	}
	return replaceMedia(tx, v.ID, media)
}

func replaceMedia(tx *gorm.DB, versionID uuid.UUID, media []uuid.UUID) error {
	if err := tx.Where("question_version_id = ?", versionID).Delete(&QuestionVersionMedia{}).Error; err != nil {
		return err
	}
	if len(media) == 0 {
		return nil
	}
	rows := make([]QuestionVersionMedia, 0, len(media))
	now := time.Now()
	for _, id := range media {
		rows = append(rows, QuestionVersionMedia{QuestionVersionID: versionID, MediaID: id, CreatedAt: now})
	}
	return tx.Create(&rows).Error
}

func (r *gormRepository) FindQuestion(ctx context.Context, schoolID, id uuid.UUID) (*Question, error) {
	var q Question
	err := r.conn(ctx).First(&q, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &q, err
}

func (r *gormRepository) FindMany(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) ([]ListRow, error) {
	rows := []ListRow{}
	if len(ids) == 0 {
		return rows, nil
	}
	err := r.conn(ctx).Table("questions q").
		Joins("JOIN question_versions v ON v.id = q.current_version_id").
		Where("q.school_id = ? AND q.deleted_at IS NULL AND q.id IN ?", schoolID, ids).
		Select("q.*, v.version_no, v.default_points").Scan(&rows).Error
	return rows, err
}

func (r *gormRepository) List(ctx context.Context, f ListFilter) ([]ListRow, int64, error) {
	q := r.conn(ctx).Table("questions q").
		Joins("JOIN question_versions v ON v.id = q.current_version_id").
		Joins("JOIN subjects sb ON sb.id = q.subject_id").
		Joins("JOIN users u ON u.id = q.created_by").
		Where("q.school_id = ? AND q.deleted_at IS NULL", f.SchoolID)
	if f.ViewerID != nil {
		q = q.Where("(q.created_by = ? OR q.visibility = ?)", *f.ViewerID, VisibilitySchool)
	}
	if f.CreatedBy != nil {
		q = q.Where("q.created_by = ?", *f.CreatedBy)
	}
	if f.SubjectID != nil {
		q = q.Where("q.subject_id = ?", *f.SubjectID)
	}
	if f.TypeCode != "" {
		q = q.Where("q.type_code = ?", f.TypeCode)
	}
	if f.Status != "" {
		q = q.Where("q.status = ?", f.Status)
	}
	if len(f.Tags) > 0 {
		q = q.Where("q.tags @> ?::text[]", database.StringArray(f.Tags))
	}
	if f.Search != "" {
		q = q.Where("to_tsvector('simple', q.search_text) @@ plainto_tsquery('simple', ?)", f.Search)
	}
	var total int64
	if err := q.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := []ListRow{}
	if total == 0 {
		return rows, 0, nil
	}
	err := q.Select("q.*, v.version_no, v.default_points, sb.name AS subject_name, u.name AS creator_name").
		Order("q.created_at DESC").Order("q.id").Offset(f.Offset).Limit(f.Limit).Scan(&rows).Error
	return rows, total, err
}

var questionColumns = []string{"subject_id", "grade_level", "difficulty", "cognitive_level", "topic", "tags",
	"visibility", "search_text", "current_version_id", "updated_at"}

func (r *gormRepository) UpdateInPlace(ctx context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error {
	return translate(r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		v.UpdatedAt = time.Now()
		if err := tx.Model(v).Select("stimulus_id", "content", "answer_key", "scoring", "default_points",
			"explanation", "updated_at").Updates(v).Error; err != nil {
			return err
		}
		if err := replaceMedia(tx, v.ID, media); err != nil {
			return err
		}
		q.UpdatedAt = time.Now()
		return tx.Model(q).Select(questionColumns).Updates(q).Error
	}))
}

func (r *gormRepository) AddVersion(ctx context.Context, q *Question, v *QuestionVersion, media []uuid.UUID) error {
	return translate(r.conn(ctx).Transaction(func(tx *gorm.DB) error {
		v.QuestionID = q.ID
		if err := insertVersion(tx, v, media); err != nil {
			return err
		}
		q.CurrentVersionID = &v.ID
		q.UpdatedAt = time.Now()
		return tx.Model(q).Select(questionColumns).Updates(q).Error
	}))
}

func (r *gormRepository) NextVersionNo(ctx context.Context, questionID uuid.UUID) (int, error) {
	var max int
	err := r.conn(ctx).Model(&QuestionVersion{}).Where("question_id = ?", questionID).
		Select("COALESCE(MAX(version_no), 0)").Scan(&max).Error
	return max + 1, err
}

func (r *gormRepository) SetStatus(ctx context.Context, schoolID, id uuid.UUID, status string) error {
	res := r.conn(ctx).Model(&Question{}).Where("id = ? AND school_id = ?", id, schoolID).
		Updates(map[string]any{"status": status, "updated_at": time.Now()})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// SoftDelete mengisi deleted_at; versi dan riwayat tetap tersimpan untuk ujian yang memakainya.
func (r *gormRepository) SoftDelete(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Question{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) FindVersion(ctx context.Context, id uuid.UUID) (*QuestionVersion, error) {
	var v QuestionVersion
	err := r.conn(ctx).First(&v, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &v, err
}

func (r *gormRepository) FindVersionByNo(ctx context.Context, questionID uuid.UUID, no int) (*QuestionVersion, error) {
	var v QuestionVersion
	err := r.conn(ctx).First(&v, "question_id = ? AND version_no = ?", questionID, no).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &v, err
}

func (r *gormRepository) ListVersions(ctx context.Context, questionID uuid.UUID) ([]QuestionVersion, error) {
	var vs []QuestionVersion
	err := r.conn(ctx).Select("id", "question_id", "version_no", "default_points", "is_locked", "created_by", "created_at").
		Where("question_id = ?", questionID).Order("version_no DESC").Find(&vs).Error
	return vs, err
}

func (r *gormRepository) VersionMedia(ctx context.Context, versionID uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	err := r.conn(ctx).Model(&QuestionVersionMedia{}).Where("question_version_id = ?", versionID).
		Order("media_id").Pluck("media_id", &ids).Error
	return ids, err
}

// StudentVersion sengaja tidak memilih answer_key, scoring, maupun explanation (aturan 8).
func (r *gormRepository) StudentVersion(ctx context.Context, versionID uuid.UUID) (*StudentVersion, error) {
	var sv StudentVersion
	res := r.conn(ctx).Raw(`
		SELECT v.id, v.question_type, v.content, v.stimulus_id,
		       st.title AS stimulus_title, st.body AS stimulus_body
		FROM question_versions v
		LEFT JOIN stimuli st ON st.id = v.stimulus_id
		WHERE v.id = ?`, versionID).Scan(&sv)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, ErrNotFound
	}
	return &sv, nil
}

func (r *gormRepository) LockVersions(ctx context.Context, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	return r.conn(ctx).Model(&QuestionVersion{}).Where("id IN ? AND NOT is_locked", ids).
		Update("is_locked", true).Error
}

func (r *gormRepository) MediaInUse(ctx context.Context, mediaID uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&QuestionVersionMedia{}).Where("media_id = ?", mediaID).Count(&n).Error
	return n > 0, err
}

// ---- stimulus ----

func (r *gormRepository) CreateStimulus(ctx context.Context, s *Stimulus) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	return translate(r.conn(ctx).Create(s).Error)
}

func (r *gormRepository) FindStimulus(ctx context.Context, schoolID, id uuid.UUID) (*Stimulus, error) {
	var s Stimulus
	err := r.conn(ctx).First(&s, "id = ? AND school_id = ?", id, schoolID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &s, err
}

func (r *gormRepository) ListStimuli(ctx context.Context, f StimulusFilter) ([]Stimulus, int64, error) {
	q := r.conn(ctx).Model(&Stimulus{}).Where("school_id = ?", f.SchoolID)
	if f.Search != "" {
		q = q.Where("title ILIKE ?", pagination.ContainsPattern(f.Search))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := []Stimulus{}
	if total == 0 {
		return items, 0, nil
	}
	err := q.Order("created_at DESC").Offset(f.Offset).Limit(f.Limit).Find(&items).Error
	return items, total, err
}

func (r *gormRepository) UpdateStimulus(ctx context.Context, s *Stimulus) error {
	s.UpdatedAt = time.Now()
	res := r.conn(ctx).Model(s).Where("school_id = ?", s.SchoolID).Select("title", "body", "updated_at").Updates(s)
	if res.Error != nil {
		return translate(res.Error)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) DeleteStimulus(ctx context.Context, schoolID, id uuid.UUID) error {
	res := r.conn(ctx).Where("id = ? AND school_id = ?", id, schoolID).Delete(&Stimulus{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *gormRepository) StimulusLocked(ctx context.Context, id uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Model(&QuestionVersion{}).Where("stimulus_id = ? AND is_locked", id).Count(&n).Error
	return n > 0, err
}

func (r *gormRepository) StimulusInUse(ctx context.Context, id uuid.UUID) (bool, error) {
	var n int64
	err := r.conn(ctx).Table("questions q").
		Joins("JOIN question_versions v ON v.id = q.current_version_id").
		Where("q.deleted_at IS NULL AND v.stimulus_id = ?", id).Count(&n).Error
	return n > 0, err
}

// translate memetakan error database ke sentinel error modul.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case database.IsLockedVersion(err):
		return ErrLocked
	case errors.Is(err, gorm.ErrForeignKeyViolated), errors.Is(err, gorm.ErrCheckConstraintViolated):
		return ErrInvalid
	default:
		return err
	}
}
