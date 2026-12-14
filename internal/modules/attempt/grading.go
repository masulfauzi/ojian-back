package attempt

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/audit"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/pagination"
)

// GradeAttempt menilai semua jawaban satu pengerjaan yang sudah dikumpulkan lalu menjumlahkan skor
// (aturan 10 dan 11). Aman dijalankan ulang.
func (s *Service) GradeAttempt(ctx context.Context, attemptID uuid.UUID) error {
	return s.tx.Do(ctx, func(ctx context.Context) error {
		a, err := s.repo.Find(ctx, attemptID)
		if err != nil {
			return err
		}
		if a.Status != StatusSubmitted {
			return nil
		}
		return s.gradeAnswers(ctx, attemptID, nil)
	})
}

// gradeAnswers menilai jawaban (semua, atau hanya satu soal paket) dan memperbarui total. Dipanggil
// di dalam transaksi.
func (s *Service) gradeAnswers(ctx context.Context, attemptID uuid.UUID, only *uuid.UUID) error {
	rows, err := s.repo.Answers(ctx, attemptID)
	if err != nil {
		return err
	}
	updates := make([]GradeUpdate, 0, len(rows))
	for _, r := range rows {
		if only != nil && r.ExamQuestionID != *only {
			continue
		}
		u, err := s.gradeOne(ctx, &r)
		if err != nil {
			return err
		}
		updates = append(updates, u)
	}
	if err := s.repo.SaveGrades(ctx, attemptID, updates); err != nil {
		return err
	}
	return s.repo.RefreshTotals(ctx, attemptID)
}

func (s *Service) gradeOne(ctx context.Context, r *AnswerRow) (GradeUpdate, error) {
	u := GradeUpdate{ExamQuestionID: r.ExamQuestionID, GradedVersionID: r.QuestionVersionID}
	v, err := s.bank.Keyed(ctx, r.QuestionVersionID)
	if err != nil {
		return u, err
	}
	res, err := s.grader.Grade(r.TypeCode, v.Content, v.AnswerKey, v.Scoring, json.RawMessage(r.Answer.Answer))
	if err != nil {
		// Jawaban yang tidak dapat dinilai otomatis diserahkan ke guru.
		slog.Warn("penilaian otomatis gagal", slog.String("attempt_id", r.AttemptID.String()),
			slog.String("exam_question_id", r.ExamQuestionID.String()), slog.String("error", err.Error()))
		zero := 0.0
		u.Status, u.AutoScore = AnswerNeedsReview, &zero
		return u, nil
	}
	if len(res.Detail) > 0 {
		u.Detail = database.JSON(res.Detail)
	}
	switch {
	case res.Manual:
		u.Status = AnswerPending
	case res.NeedsReview:
		zero := 0.0
		u.Status, u.AutoScore = AnswerNeedsReview, &zero
	default:
		score := math.Min(round2(res.Ratio*r.MaxScore), r.MaxScore)
		u.Status, u.AutoScore = AnswerAutoGraded, &score
	}
	return u, nil
}

// SweepTimeouts mengumpulkan otomatis pengerjaan yang waktunya habis lalu mengantrikan penilaian.
func (s *Service) SweepTimeouts(ctx context.Context) (int, error) {
	ids, err := s.repo.SweepTimeouts(ctx, answerTolerance, 500)
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		s.enqueue(id)
	}
	return len(ids), nil
}

// RequeuePending mengantrikan ulang pengerjaan yang belum dinilai (mis. server mati saat antre).
func (s *Service) RequeuePending(ctx context.Context) error {
	ids, err := s.repo.PendingGrading(ctx, 0, 500)
	if err != nil {
		return err
	}
	for _, id := range ids {
		s.enqueue(id)
	}
	return nil
}

// Queue adalah antrian jawaban yang perlu dinilai atau diperiksa guru.
func (s *Service) Queue(ctx context.Context, actor identity.Identity, q QueueQuery) ([]QueueItem, pagination.Meta, error) {
	schoolID, err := actor.SchoolScope(q.SchoolID)
	if err != nil {
		return nil, pagination.Meta{}, err
	}
	if q.ScheduleID == nil && q.ExamQuestionID == nil {
		return nil, pagination.Meta{}, apperror.Validation([]apperror.FieldError{{Field: "schedule_id",
			Message: "isi schedule_id atau exam_question_id"}})
	}
	p := pagination.New(q.Page, q.Limit)
	rows, total, err := s.repo.Queue(ctx, QueueFilter{SchoolID: schoolID, ScheduleID: q.ScheduleID,
		ExamQuestionID: q.ExamQuestionID, Offset: p.Offset(), Limit: p.Limit})
	if err != nil {
		return nil, pagination.Meta{}, apperror.Internal(err)
	}
	out := make([]QueueItem, 0, len(rows))
	for _, r := range rows {
		v, err := s.bank.Keyed(ctx, r.QuestionVersionID)
		if err != nil {
			return nil, pagination.Meta{}, err
		}
		out = append(out, QueueItem{AttemptID: r.AttemptID, ExamQuestionID: r.ExamQuestionID, ScheduleID: r.ScheduleID,
			ScheduleTitle: r.ScheduleTitle, StudentName: r.StudentName, NIS: r.NIS, Number: r.Position, Type: r.TypeCode,
			QuestionVersionID: r.QuestionVersionID, Content: v.Content, AnswerKey: v.AnswerKey, Answer: rawOrNil(r.Answer),
			GradingStatus: r.GradingStatus, AutoScore: r.AutoScore, MaxScore: r.MaxScore})
	}
	return out, pagination.NewMeta(p, total), nil
}

type rubricKey struct {
	Rubric []struct {
		ID        string  `json:"id"`
		MaxPoints float64 `json:"max_points"`
	} `json:"rubric"`
}

// Score menyimpan skor guru. Dengan criteria, nilai tiap kriteria rubrik divalidasi lalu
// dijumlahkan (diskalakan ke bobot soal di paket bila berbeda).
func (s *Service) Score(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, attemptID, examQuestionID uuid.UUID, req ScoreRequest) (*ScoreResponse, error) {
	a, err := s.schoolAttempt(ctx, actor, schoolParam, attemptID)
	if err != nil {
		return nil, err
	}
	if a.Status != StatusSubmitted {
		return nil, apperror.Conflict("Hanya pengerjaan yang sudah dikumpulkan yang dapat dinilai")
	}
	row, err := s.repo.FindAnswer(ctx, attemptID, examQuestionID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Jawaban tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}

	var score float64
	var detail database.JSON
	switch {
	case len(req.Criteria) > 0:
		v, err := s.bank.Keyed(ctx, row.QuestionVersionID)
		if err != nil {
			return nil, err
		}
		score, detail, err = rubricScore(v.AnswerKey, req.Criteria, row.MaxScore)
		if err != nil {
			return nil, err
		}
	case req.Score != nil:
		score = round2(*req.Score)
	default:
		return nil, apperror.Validation([]apperror.FieldError{{Field: "score", Message: "isi score atau criteria"}})
	}
	if score < 0 || score > row.MaxScore {
		return nil, apperror.Validation([]apperror.FieldError{{Field: "score", Message: "harus 0 sampai bobot soal"}})
	}
	feedback := optional(req.Feedback)

	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.SetManualScore(ctx, attemptID, examQuestionID, score, detail, feedback, actor.UserID); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(a.SchoolID), Action: "answer.score",
			EntityType: "attempt", EntityID: audit.ID(attemptID), Changes: map[string]any{
				"exam_question_id": examQuestionID, "student_id": a.StudentID, "max_score": row.MaxScore,
				"before": map[string]any{"auto_score": row.AutoScore, "manual_score": row.ManualScore},
				"after":  map[string]any{"manual_score": score}, "rubric": len(req.Criteria) > 0}}); err != nil {
			return err
		}
		return s.repo.RefreshTotals(ctx, attemptID)
	})
	if err != nil {
		return nil, apperror.Internal(err)
	}
	after, err := s.repo.Find(ctx, attemptID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	return &ScoreResponse{AttemptID: attemptID, ExamQuestionID: examQuestionID, ManualScore: score, MaxScore: row.MaxScore,
		GradingStatus: AnswerGraded, AttemptGradingStatus: after.GradingStatus, AttemptTotalScore: after.TotalScore}, nil
}

func rubricScore(key json.RawMessage, criteria map[string]float64, maxScore float64) (float64, database.JSON, error) {
	var k rubricKey
	_ = json.Unmarshal(key, &k)
	if len(k.Rubric) == 0 {
		return 0, nil, apperror.Validation([]apperror.FieldError{{Field: "criteria", Message: "soal ini tidak memakai rubrik; isi score"}})
	}
	sum, total := 0.0, 0.0
	for _, item := range k.Rubric {
		total += item.MaxPoints
		v, ok := criteria[item.ID]
		if !ok {
			return 0, nil, apperror.Validation([]apperror.FieldError{{Field: "criteria." + item.ID, Message: "nilai kriteria wajib diisi"}})
		}
		if v < 0 || v > item.MaxPoints {
			return 0, nil, apperror.Validation([]apperror.FieldError{{Field: "criteria." + item.ID, Message: "di luar rentang nilai kriteria"}})
		}
		sum += v
	}
	if len(criteria) != len(k.Rubric) {
		return 0, nil, apperror.Validation([]apperror.FieldError{{Field: "criteria", Message: "terdapat kriteria yang tidak dikenal"}})
	}
	score := sum
	if total > 0 && total != maxScore {
		score = sum * maxScore / total
	}
	raw, err := json.Marshal(map[string]any{"criteria": criteria, "rubric_total": total})
	if err != nil {
		return 0, nil, apperror.Internal(err)
	}
	return round2(score), database.JSON(raw), nil
}

// Regrade: koreksi kunci. Soal paket diarahkan ke versi pengganti (konten identik, dijaga trigger),
// lalu semua jawaban soal itu dinilai ulang dan total pengerjaan diperbarui (aturan 13). Berlaku
// untuk semua jadwal yang memakai paket tersebut.
func (s *Service) Regrade(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, examQuestionID uuid.UUID, req RegradeRequest) (*RegradeResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	eq, err := s.repo.ExamQuestion(ctx, schoolID, examQuestionID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Soal paket tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	versionID := eq.QuestionVersionID
	if req.QuestionVersionID != nil {
		versionID = *req.QuestionVersionID
	}
	res := &RegradeResponse{ExamQuestionID: examQuestionID, QuestionVersionID: versionID}
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if versionID != eq.QuestionVersionID {
			if err := s.exams.ReplaceVersion(ctx, schoolID, examQuestionID, versionID); err != nil {
				return err
			}
			if err := s.bank.Lock(ctx, []uuid.UUID{versionID}); err != nil {
				return err
			}
		}
		ids, err := s.repo.RegradeTargets(ctx, examQuestionID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.gradeAnswers(ctx, id, &examQuestionID); err != nil {
				return err
			}
		}
		res.Regraded, res.Attempts = len(ids), len(ids)
		return s.audit.Record(ctx, audit.Entry{SchoolID: audit.School(schoolID), Action: "exam_question.regrade",
			EntityType: "exam_question", EntityID: audit.ID(examQuestionID), Changes: map[string]any{
				"from_version_id": eq.QuestionVersionID, "to_version_id": versionID, "attempts": len(ids)}})
	})
	if err != nil {
		return nil, wrap(err)
	}
	slog.Info("koreksi kunci dan nilai ulang", slog.String("actor_id", actor.UserID.String()),
		slog.String("exam_question_id", examQuestionID.String()), slog.String("from_version", eq.QuestionVersionID.String()),
		slog.String("to_version", versionID.String()), slog.Int("answers", res.Regraded))
	return res, nil
}

// Analysis: sebaran pilihan (pilihan ganda), indeks kesukaran, dan jumlah yang tidak menjawab.
func (s *Service) Analysis(ctx context.Context, actor identity.Identity, schoolParam *uuid.UUID, examQuestionID uuid.UUID) (*AnalysisResponse, error) {
	schoolID, err := actor.SchoolScope(schoolParam)
	if err != nil {
		return nil, err
	}
	eq, err := s.repo.ExamQuestion(ctx, schoolID, examQuestionID)
	if errors.Is(err, ErrNotFound) {
		return nil, apperror.NotFound("Soal paket tidak ditemukan")
	}
	if err != nil {
		return nil, apperror.Internal(err)
	}
	stats, err := s.repo.ItemStats(ctx, examQuestionID)
	if err != nil {
		return nil, apperror.Internal(err)
	}
	res := &AnalysisResponse{ExamQuestionID: examQuestionID, Type: eq.TypeCode, Total: stats.Total,
		Unanswered: stats.Unanswered, DifficultyIndex: stats.DifficultyIndex, Distribution: []OptionStat{}}
	if strings.HasSuffix(eq.TypeCode, "_choice") {
		rows, err := s.repo.OptionDistribution(ctx, examQuestionID, eq.TypeCode == "multiple_choice")
		if err != nil {
			return nil, apperror.Internal(err)
		}
		for _, r := range rows {
			res.Distribution = append(res.Distribution, OptionStat{OptionID: r.OptionID, Total: r.Total})
		}
	}
	return res, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
