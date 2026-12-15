package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/academic"
	"github.com/masulfauzi/ojian-back/internal/modules/attempt"
	"github.com/masulfauzi/ojian-back/internal/modules/attendance"
	"github.com/masulfauzi/ojian-back/internal/modules/auth"
	"github.com/masulfauzi/ojian-back/internal/modules/billing"
	"github.com/masulfauzi/ojian-back/internal/modules/classroom"
	"github.com/masulfauzi/ojian-back/internal/modules/exam"
	"github.com/masulfauzi/ojian-back/internal/modules/examevent"
	"github.com/masulfauzi/ojian-back/internal/modules/journal"
	"github.com/masulfauzi/ojian-back/internal/modules/learningdoc"
	"github.com/masulfauzi/ojian-back/internal/modules/leave"
	"github.com/masulfauzi/ojian-back/internal/modules/media"
	"github.com/masulfauzi/ojian-back/internal/modules/question"
	"github.com/masulfauzi/ojian-back/internal/modules/question/grader"
	"github.com/masulfauzi/ojian-back/internal/modules/role"
	"github.com/masulfauzi/ojian-back/internal/modules/schedule"
	"github.com/masulfauzi/ojian-back/internal/modules/school"
	"github.com/masulfauzi/ojian-back/internal/modules/student"
	"github.com/masulfauzi/ojian-back/internal/modules/teachingassignment"
	"github.com/masulfauzi/ojian-back/internal/modules/user"
	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
	"github.com/masulfauzi/ojian-back/internal/shared/identity"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/product"
)

// Adapter di file ini memenuhi interface kecil yang didefinisikan tiap modul, sehingga modul
// tidak perlu saling import. Setiap adapter hanya menerjemahkan tipe dan sentinel error.

// schoolChecker memenuhi user.SchoolChecker dan role.SchoolChecker.
type schoolChecker struct {
	repo school.Repository
}

func (a schoolChecker) SchoolExists(ctx context.Context, id uuid.UUID) (bool, error) {
	_, err := a.repo.FindByID(ctx, id)
	if errors.Is(err, school.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// userRoleLookup memenuhi user.RoleLookup.
type userRoleLookup struct {
	repo role.Repository
}

func (a userRoleLookup) FindRoles(ctx context.Context, ids []uuid.UUID) ([]user.RoleRef, error) {
	roles, err := a.repo.FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	refs := make([]user.RoleRef, 0, len(roles))
	for _, r := range roles {
		refs = append(refs, user.RoleRef{ID: r.ID, SchoolID: r.SchoolID, Code: r.Code, Name: r.Name, IsActive: r.IsActive})
	}
	return refs, nil
}

func (a userRoleLookup) FindSystemRole(ctx context.Context, code string) (*user.RoleRef, error) {
	r, err := a.repo.FindSystemByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return &user.RoleRef{ID: r.ID, SchoolID: r.SchoolID, Code: r.Code, Name: r.Name, IsActive: r.IsActive}, nil
}

// activeRoleChecker memenuhi middleware.ActiveRoleChecker: role aktif di token harus masih
// dimiliki user aktif (cache keanggotaan di modul user) dan role-nya masih aktif (cache di modul role).
type activeRoleChecker struct {
	users  *user.Service
	access *role.AccessService
}

func (a activeRoleChecker) ActiveRoleCode(ctx context.Context, userID, roleID uuid.UUID) (string, error) {
	notActive := apperror.RoleNotActive("Role aktif sudah tidak berlaku, silakan refresh token")
	has, err := a.users.HasRole(ctx, userID, roleID)
	if err != nil {
		return "", apperror.Internal(err)
	}
	if !has {
		return "", notActive
	}
	info, err := a.access.RoleInfo(ctx, roleID)
	if role.IsNotFound(err) {
		return "", notActive
	}
	if err != nil {
		return "", apperror.Internal(err)
	}
	if !info.IsActive {
		return "", notActive
	}
	return effectiveCode(info), nil
}

// effectiveCode adalah kode role untuk aturan data. Role kustom yang kodenya sama dengan role sistem
// (mis. dibuat sebelum kode itu menjadi kode sistem) diberi awalan agar tidak mewarisi aturannya; hak
// menunya tetap berlaku.
func effectiveCode(info role.RoleInfo) string {
	if info.SchoolID != nil && slices.Contains(identity.SystemRoleCodes, info.Code) {
		return "custom:" + info.Code
	}
	return info.Code
}

// authUserFinder memenuhi auth.UserFinder.
type authUserFinder struct {
	users user.Repository
	roles role.Repository
}

func (a authUserFinder) FindByEmail(ctx context.Context, email string) (*auth.Account, error) {
	return toAccount(a.users.FindByEmail(ctx, email))
}

func (a authUserFinder) FindByUsername(ctx context.Context, username string) (*auth.Account, error) {
	return toAccount(a.users.FindByUsername(ctx, username))
}

func (a authUserFinder) FindByID(ctx context.Context, id uuid.UUID) (*auth.Account, error) {
	return toAccount(a.users.FindByID(ctx, id))
}

func (a authUserFinder) Roles(ctx context.Context, userID uuid.UUID) ([]auth.AccountRole, error) {
	rows, err := a.users.RolesOf(ctx, []uuid.UUID{userID})
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.RoleID)
	}
	roles, err := a.roles.FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]role.Role, len(roles))
	for _, r := range roles {
		byID[r.ID] = r
	}
	out := make([]auth.AccountRole, 0, len(rows))
	for _, row := range rows {
		r, ok := byID[row.RoleID]
		if !ok {
			continue
		}
		out = append(out, auth.AccountRole{ID: r.ID, Code: r.Code, Name: r.Name, IsDefault: row.IsDefault, IsActive: r.IsActive})
	}
	return out, nil
}

func (a authUserFinder) UpdatePassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	err := a.users.UpdatePassword(ctx, id, passwordHash)
	if errors.Is(err, user.ErrNotFound) {
		return auth.ErrUserNotFound
	}
	return err
}

func (a authUserFinder) TouchLastLogin(ctx context.Context, id uuid.UUID, at time.Time) error {
	return a.users.TouchLastLogin(ctx, id, at)
}

func toAccount(u *user.User, err error) (*auth.Account, error) {
	if errors.Is(err, user.ErrNotFound) {
		return nil, auth.ErrUserNotFound
	}
	if err != nil {
		return nil, err
	}
	return &auth.Account{
		ID:                 u.ID,
		SchoolID:           u.SchoolID,
		Name:               u.Name,
		Username:           u.Username,
		Email:              u.Email,
		PasswordHash:       u.PasswordHash,
		IsActive:           u.IsActive,
		MustChangePassword: u.MustChangePassword,
		LastLoginAt:        u.LastLoginAt,
		CreatedAt:          u.CreatedAt,
	}, nil
}

// authSchoolFinder memenuhi auth.SchoolFinder.
type authSchoolFinder struct {
	repo school.Repository
}

func (a authSchoolFinder) FindByID(ctx context.Context, id uuid.UUID) (*auth.School, error) {
	return toAuthSchool(a.repo.FindByID(ctx, id))
}

func toAuthSchool(s *school.School, err error) (*auth.School, error) {
	if errors.Is(err, school.ErrNotFound) {
		return nil, auth.ErrSchoolNotFound
	}
	if err != nil {
		return nil, err
	}
	return &auth.School{ID: s.ID, Code: s.Code, Name: s.Name, IsActive: s.IsActive}, nil
}

// authAccessProvider memenuhi auth.AccessProvider.
type authAccessProvider struct {
	access *role.AccessService
}

func (a authAccessProvider) MenuTree(ctx context.Context, roleID uuid.UUID) ([]auth.SidebarMenu, error) {
	menus, err := a.access.MenuTree(ctx, roleID)
	if err != nil {
		return nil, err
	}
	return toSidebar(menus), nil
}

func (a authAccessProvider) Permissions(ctx context.Context, roleID uuid.UUID) (map[string]auth.Permission, error) {
	perms, err := a.access.Permissions(ctx, roleID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]auth.Permission, len(perms))
	for code, p := range perms {
		out[code] = auth.Permission{CanView: p.CanView, CanCreate: p.CanCreate, CanUpdate: p.CanUpdate, CanDelete: p.CanDelete}
	}
	return out, nil
}

func toSidebar(menus []role.SidebarMenu) []auth.SidebarMenu {
	out := make([]auth.SidebarMenu, 0, len(menus))
	for _, m := range menus {
		node := auth.SidebarMenu{
			ID: m.ID, ParentID: m.ParentID, Code: m.Code, Name: m.Name,
			Type: m.Type, Path: m.Path, Icon: m.Icon, SortOrder: m.SortOrder, Product: m.Product,
		}
		if len(m.Children) > 0 {
			node.Children = toSidebar(m.Children)
		}
		out = append(out, node)
	}
	return out
}

// schoolRegistrar memenuhi auth.SchoolRegistrar: membuat sekolah (modul school), admin sekolahnya
// (modul user), dan trial produk (modul billing) dalam satu transaksi, sehingga tidak ada sekolah
// tanpa admin atau tanpa trial.
type schoolRegistrar struct {
	tx      database.Transactor
	schools *school.Service
	users   *user.Service
	billing *billing.Service
}

func (a schoolRegistrar) NPSNRegistered(ctx context.Context, npsn string) (bool, error) {
	return a.schools.NPSNRegistered(ctx, npsn)
}

func (a schoolRegistrar) RegisterSchool(ctx context.Context, req auth.RegisterSchoolRequest) (uuid.UUID, error) {
	var adminID uuid.UUID
	err := a.tx.Do(ctx, func(ctx context.Context) error {
		sc, err := a.schools.Register(ctx, school.SchoolRequest{
			// Kode sekolah memakai NPSN (unik); bisa diubah super admin kemudian.
			Code:           req.NPSN,
			NPSN:           req.NPSN,
			Name:           req.SchoolName,
			EducationLevel: req.EducationLevel,
			Ownership:      req.Ownership,
			Address:        req.Address,
			City:           req.City,
			Province:       req.Province,
			PostalCode:     req.PostalCode,
			Phone:          req.SchoolPhone,
			Email:          req.SchoolEmail,
			Timezone:       req.Timezone,
		})
		if err != nil {
			return err
		}
		admin, err := a.users.RegisterSchoolAdmin(ctx, sc.ID, user.RegisterAdminInput{
			Name:     req.AdminName,
			Username: req.AdminUsername,
			Email:    req.AdminEmail,
			Phone:    req.AdminPhone,
			Password: req.Password,
		})
		if err != nil {
			return err
		}
		adminID = admin.ID
		return a.billing.StartTrial(ctx, sc.ID)
	})
	return adminID, err
}

// ---- akademik: academic, student, classroom ----

// studentAccounts memenuhi student.AccountManager memakai user.Service.
type studentAccounts struct {
	users *user.Service
}

func toStudentAccount(in student.AccountInput) user.StudentAccountInput {
	return user.StudentAccountInput{Name: in.Name, NISN: in.NISN, Email: in.Email, Password: in.Password}
}

func (a studentAccounts) CreateStudentAccount(ctx context.Context, schoolID uuid.UUID, in student.AccountInput) (uuid.UUID, error) {
	return a.users.CreateStudentAccount(ctx, schoolID, toStudentAccount(in))
}

func (a studentAccounts) UpdateStudentAccount(ctx context.Context, userID uuid.UUID, in student.AccountInput) error {
	return a.users.UpdateStudentAccount(ctx, userID, toStudentAccount(in))
}

func (a studentAccounts) SetAccountActive(ctx context.Context, userID uuid.UUID, active bool) error {
	return a.users.SetAccountActive(ctx, userID, active)
}

func (a studentAccounts) DeleteAccount(ctx context.Context, userID uuid.UUID) error {
	return a.users.DeleteAccount(ctx, userID)
}

// studentClassPlacer memenuhi student.ClassPlacer. Field classes diisi setelah classroom.Service
// dibuat (classroom juga membutuhkan student lewat studentDirectory).
type studentClassPlacer struct {
	calendar academicCalendar
	classes  *classroom.Service
}

func (a *studentClassPlacer) ActiveSemesterID(ctx context.Context, schoolID uuid.UUID) (*uuid.UUID, error) {
	active, err := a.calendar.ActiveSemester(ctx, schoolID)
	if err != nil || active == nil {
		return nil, err
	}
	return &active.ID, nil
}

func (a *studentClassPlacer) PlaceInActiveSemester(ctx context.Context, schoolID, studentID, classID uuid.UUID) error {
	return a.classes.PlaceInActiveSemester(ctx, schoolID, studentID, classID)
}

func (a *studentClassPlacer) ClassIDByName(ctx context.Context, schoolID uuid.UUID, name string) (uuid.UUID, error) {
	return a.classes.ClassIDByName(ctx, schoolID, name)
}

// academicCalendar memenuhi classroom.Calendar memakai academic.Service.
type academicCalendar struct {
	academic *academic.Service
}

func toSemesterInfo(s *academic.SemesterRef) *classroom.SemesterInfo {
	return &classroom.SemesterInfo{ID: s.ID, AcademicYearID: s.AcademicYearID, IsActive: s.IsActive}
}

func (a academicCalendar) Semester(ctx context.Context, schoolID, id uuid.UUID) (*classroom.SemesterInfo, error) {
	s, err := a.academic.Semester(ctx, schoolID, id)
	if err != nil {
		return nil, err
	}
	return toSemesterInfo(s), nil
}

// ActiveSemester mengembalikan nil (tanpa error) bila sekolah belum punya semester aktif.
func (a academicCalendar) ActiveSemester(ctx context.Context, schoolID uuid.UUID) (*classroom.SemesterInfo, error) {
	s, err := a.academic.Active(ctx, schoolID)
	if apperror.HasCode(err, apperror.CodeNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return toSemesterInfo(s), nil
}

func (a academicCalendar) YearExists(ctx context.Context, schoolID, id uuid.UUID) (bool, error) {
	return a.academic.YearExists(ctx, schoolID, id)
}

func (a academicCalendar) Activate(ctx context.Context, schoolID, semesterID uuid.UUID) error {
	return a.academic.Activate(ctx, schoolID, semesterID)
}

// schoolLevel memenuhi classroom.SchoolInfo.
type schoolLevel struct {
	repo school.Repository
}

func (a schoolLevel) EducationLevel(ctx context.Context, schoolID uuid.UUID) (string, error) {
	s, err := a.repo.FindByID(ctx, schoolID)
	if err != nil {
		return "", err
	}
	return s.EducationLevel, nil
}

// teacherChecker memenuhi classroom.TeacherChecker: user aktif di sekolah tersebut yang memiliki
// role sistem teacher.
type teacherChecker struct {
	users user.Repository
	roles role.Repository
}

func (a teacherChecker) IsTeacher(ctx context.Context, schoolID, userID uuid.UUID) (bool, error) {
	u, err := a.users.FindByID(ctx, userID)
	if errors.Is(err, user.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !u.IsActive || u.SchoolID == nil || *u.SchoolID != schoolID {
		return false, nil
	}
	teacher, err := a.roles.FindSystemByCode(ctx, identity.RoleTeacher)
	if err != nil {
		return false, err
	}
	rows, err := a.users.RolesOf(ctx, []uuid.UUID{userID})
	if err != nil {
		return false, err
	}
	for _, r := range rows {
		if r.RoleID == teacher.ID {
			return true, nil
		}
	}
	return false, nil
}

// studentDirectory memenuhi classroom.StudentDirectory memakai student.Service.
type studentDirectory struct {
	students *student.Service
}

func (a studentDirectory) Statuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return a.students.Statuses(ctx, schoolID, ids)
}

func (a studentDirectory) SetStatuses(ctx context.Context, schoolID uuid.UUID, ids []uuid.UUID, status string) error {
	return a.students.SetStatuses(ctx, schoolID, ids, status)
}

// ---- bank soal: media ↔ question ----

// mediaUsage memenuhi media.UsageChecker. Field questions diisi setelah question.Service dibuat
// (question juga membutuhkan media untuk memvalidasi referensi media).
type mediaUsage struct {
	questions *question.Service
}

func (a *mediaUsage) MediaInUse(ctx context.Context, mediaID uuid.UUID) (bool, error) {
	return a.questions.MediaInUse(ctx, mediaID)
}

// examQuestions menghubungkan exam.QuestionSource ke question.Service.
type examQuestions struct {
	questions *question.Service
}

func (a examQuestions) ExamCandidates(ctx context.Context, actor identity.Identity, schoolID uuid.UUID, ids []uuid.UUID) ([]exam.Candidate, error) {
	items, err := a.questions.ExamCandidates(ctx, actor, schoolID, ids)
	if err != nil {
		return nil, err
	}
	out := make([]exam.Candidate, 0, len(items))
	for _, c := range items {
		out = append(out, exam.Candidate{ID: c.ID, Status: c.Status, CurrentVersionID: c.CurrentVersionID,
			DefaultPoints: c.DefaultPoints, Visible: c.Visible, Supported: c.Supported})
	}
	return out, nil
}

// ---- ujian: jadwal ----

// scheduleExams memenuhi schedule.ExamLookup.
type scheduleExams struct {
	exams *exam.Service
}

func (a scheduleExams) ExamStatus(ctx context.Context, schoolID, examID uuid.UUID) (string, error) {
	info, err := a.exams.Info(ctx, schoolID, examID)
	if err != nil {
		return "", err
	}
	return info.Status, nil
}

// scheduleEvents memenuhi schedule.Events.
type scheduleEvents struct {
	events *examevent.Service
}

func (a scheduleEvents) Event(ctx context.Context, schoolID, eventID uuid.UUID) (*schedule.EventInfo, error) {
	e, err := a.events.Info(ctx, schoolID, eventID)
	if err != nil {
		return nil, err
	}
	return &schedule.EventInfo{ID: e.ID, SemesterID: e.SemesterID, AcademicYearID: e.AcademicYearID, Name: e.Name,
		Status: e.Status, StartsOn: e.StartsOn, EndsOn: e.EndsOn, Timezone: e.Timezone, ClassIDs: e.ClassIDs}, nil
}

// ---- ujian: event ----

// examEventCalendar memenuhi examevent.Calendar.
type examEventCalendar struct {
	academic *academic.Service
}

func (a examEventCalendar) Semester(ctx context.Context, schoolID, semesterID uuid.UUID) (*examevent.SemesterInfo, error) {
	s, err := a.academic.Semester(ctx, schoolID, semesterID)
	if err != nil {
		return nil, err
	}
	return &examevent.SemesterInfo{ID: s.ID, AcademicYearID: s.AcademicYearID, StartDate: s.StartDate, EndDate: s.EndDate}, nil
}

// attemptDeadlines memenuhi schedule.DeadlineUpdater; attempts diisi setelah attempt.Service dibuat.
type attemptDeadlines struct {
	attempts *attempt.Service
}

func (a *attemptDeadlines) RecalcDeadlines(ctx context.Context, scheduleID uuid.UUID, studentID *uuid.UUID) error {
	return a.attempts.RecalcDeadlines(ctx, scheduleID, studentID)
}

// ---- ujian: pengerjaan ----

// attemptStudents memenuhi attempt.StudentResolver.
type attemptStudents struct {
	students *student.Service
}

func (a attemptStudents) StudentByUser(ctx context.Context, userID uuid.UUID) (*attempt.StudentRef, error) {
	s, err := a.students.ByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	return &attempt.StudentRef{ID: s.ID, SchoolID: s.SchoolID}, nil
}

// attemptSchedules memenuhi attempt.Schedules.
type attemptSchedules struct {
	schedules *schedule.Service
}

func (a attemptSchedules) Info(ctx context.Context, schoolID, scheduleID uuid.UUID) (*attempt.ScheduleInfo, error) {
	s, err := a.schedules.Info(ctx, schoolID, scheduleID)
	if err != nil {
		return nil, err
	}
	return &attempt.ScheduleInfo{ID: s.ID, SchoolID: s.SchoolID, ExamID: s.ExamID, Title: s.Title, Status: s.Status,
		StartsAt: s.StartsAt, EndsAt: s.EndsAt, ShuffleQuestions: s.ShuffleQuestions, ShuffleOptions: s.ShuffleOptions,
		TokenEnabled: s.TokenEnabled, TokenLength: s.TokenLength, TokenRotateMinutes: s.TokenRotateMinutes,
		TokenSecret: s.TokenSecret, MaxAttempts: s.MaxAttempts, PassingScore: s.PassingScore,
		ResultVisibility: s.ResultVisibility, ReviewVisibility: s.ReviewVisibility,
		ResultsPublishedAt: s.ResultsPublishedAt, Timezone: s.Timezone, EventStatus: s.EventStatus}, nil
}

func (a attemptSchedules) AdjustParticipant(ctx context.Context, schoolID, scheduleID, studentID uuid.UUID, addMinutes, addAttempts int16) error {
	return a.schedules.AdjustParticipant(ctx, schoolID, scheduleID, studentID, addMinutes, addAttempts)
}

// attemptExams memenuhi attempt.Exams.
type attemptExams struct {
	exams *exam.Service
}

func (a attemptExams) Sections(ctx context.Context, schoolID, examID uuid.UUID) ([]attempt.SectionView, error) {
	info, err := a.exams.Info(ctx, schoolID, examID)
	if err != nil {
		return nil, err
	}
	out := make([]attempt.SectionView, 0, len(info.Sections))
	for _, s := range info.Sections {
		out = append(out, attempt.SectionView{No: s.No, Title: s.Title, Instruction: s.Instruction})
	}
	return out, nil
}

func (a attemptExams) ReplaceVersion(ctx context.Context, schoolID, examQuestionID, versionID uuid.UUID) error {
	return a.exams.ReplaceVersion(ctx, schoolID, examQuestionID, versionID)
}

// attemptBank memenuhi attempt.QuestionBank memakai question.Service (jalur saji tanpa kunci dan
// jalur penilaian dengan kunci).
type attemptBank struct {
	questions *question.Service
}

func (a attemptBank) Present(ctx context.Context, versionID uuid.UUID, seed int32, shuffleOptions bool) (*attempt.PresentedQuestion, error) {
	q, err := a.questions.PresentForAttempt(ctx, versionID, seed, shuffleOptions)
	if err != nil {
		return nil, err
	}
	out := &attempt.PresentedQuestion{Type: q.Type, Content: q.Content}
	if q.Stimulus != nil {
		out.Stimulus = &attempt.StimulusView{ID: q.Stimulus.ID, Title: q.Stimulus.Title, Body: q.Stimulus.Body}
	}
	return out, nil
}

func (a attemptBank) Keyed(ctx context.Context, versionID uuid.UUID) (*attempt.KeyedVersion, error) {
	v, err := a.questions.VersionForGrading(ctx, versionID)
	if err != nil {
		return nil, err
	}
	return &attempt.KeyedVersion{ID: v.ID, QuestionID: v.QuestionID, Type: v.Type, Content: v.Content,
		AnswerKey: v.AnswerKey, Scoring: v.Scoring, Explanation: v.Explanation}, nil
}

func (a attemptBank) Lock(ctx context.Context, versionIDs []uuid.UUID) error {
	return a.questions.LockVersions(ctx, versionIDs)
}

// attemptGrader memenuhi attempt.Grader memakai registry grader per jenis soal.
type attemptGrader struct{}

func (attemptGrader) ValidateAnswer(typeCode string, content, answer json.RawMessage) error {
	g, ok := grader.Get(typeCode)
	if !ok {
		return apperror.BadRequest("Jenis soal " + typeCode + " belum didukung")
	}
	if err := g.ValidateAnswer(content, answer); err != nil {
		var ge *grader.Error
		if errors.As(err, &ge) {
			return apperror.Validation([]apperror.FieldError{{Field: ge.Field, Message: ge.Message}})
		}
		return apperror.Validation([]apperror.FieldError{{Field: "answer", Message: "format jawaban tidak valid"}})
	}
	return nil
}

func (attemptGrader) Grade(typeCode string, content, key, scoring, answer json.RawMessage) (*attempt.GradeResult, error) {
	g, ok := grader.Get(typeCode)
	if !ok {
		return nil, errors.New("grader tidak ada untuk jenis " + typeCode)
	}
	res, err := g.Grade(grader.GradeInput{Content: content, Key: key, Scoring: scoring, Answer: answer})
	if err != nil {
		return nil, err
	}
	return &attempt.GradeResult{Ratio: res.Ratio, Detail: res.Detail, NeedsReview: res.NeedsReview, Manual: res.Manual}, nil
}

// ---- presensi ----

// permissionAdapter memenuhi attendance.PermissionChecker dan leave.PermissionChecker.
type permissionAdapter struct {
	guard *middleware.Guard
}

func (a permissionAdapter) HasPermission(ctx context.Context, roleID uuid.UUID, menuCode, action string) (bool, error) {
	return a.guard.HasPermission(ctx, roleID, menuCode, middleware.Action(action))
}

// attendanceMedia memenuhi attendance.SelfieStore memakai media.Service.
type attendanceMedia struct {
	media *media.Service
}

func (a attendanceMedia) StoreSelfie(ctx context.Context, in attendance.SelfieInput) (uuid.UUID, error) {
	return a.media.StoreSelfie(ctx, media.SelfieInput{SchoolID: in.SchoolID, StudentID: in.StudentID,
		UploadedBy: in.UploadedBy, Date: in.Date, Data: in.Data, Size: in.Size, ExpiresAt: in.ExpiresAt})
}

func (a attendanceMedia) SignedURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error) {
	return a.media.SignedURL(ctx, schoolID, mediaID)
}

// leaveProofs memenuhi leave.ProofStore memakai media.Service.
type leaveProofs struct {
	media *media.Service
}

func (a leaveProofs) LeaveProofs(ctx context.Context, schoolID, uploader uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	items, err := a.media.LeaveProofs(ctx, schoolID, uploader, ids)
	if err != nil {
		return nil, err
	}
	out := make([]uuid.UUID, len(items))
	for i, p := range items {
		out[i] = p.ID
	}
	return out, nil
}

func (a leaveProofs) SignedURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error) {
	return a.media.SignedURL(ctx, schoolID, mediaID)
}

// leaveEffects memenuhi leave.AttendanceEffects memakai attendance.Service. Penulisan ke tabel
// presensi hanya lewat modul attendance; transaksi berasal dari leave.Service (Transactor).
type leaveEffects struct {
	attendance *attendance.Service
}

func (a leaveEffects) Rules(ctx context.Context, schoolID uuid.UUID) (*leave.Rules, date.Date, error) {
	r, today, err := a.attendance.LeaveRules(ctx, schoolID)
	if err != nil {
		return nil, date.Date{}, err
	}
	return &leave.Rules{ProofRequired: r.ProofRequired, MaxDays: r.MaxDays, BackdateDays: r.BackdateDays,
		Timezone: r.Timezone}, today, nil
}

func (a leaveEffects) CountSchoolDays(ctx context.Context, schoolID uuid.UUID, from, to date.Date) (int, error) {
	return a.attendance.CountSchoolDays(ctx, schoolID, from, to)
}

func (a leaveEffects) ApplyLeave(ctx context.Context, in leave.Effect) (int, error) {
	return a.attendance.ApplyLeave(ctx, attendance.ApplyLeaveInput{SchoolID: in.SchoolID, LeaveID: in.LeaveID,
		StudentID: in.StudentID, LeaveType: in.LeaveType, StartDate: in.StartDate, EndDate: in.EndDate, ActorID: in.ActorID})
}

func (a leaveEffects) RevokeLeave(ctx context.Context, in leave.Effect) (int, error) {
	return a.attendance.RevokeLeave(ctx, attendance.RevokeLeaveInput{SchoolID: in.SchoolID, LeaveID: in.LeaveID,
		StudentID: in.StudentID, ActorID: in.ActorID, Reason: in.Reason})
}

// ---- penagihan: billing ↔ examevent ----

// examEventPrices memenuhi examevent.PriceProvider: harga paket ujian aktif.
type examEventPrices struct {
	billing *billing.Service
}

func (a examEventPrices) PricePerParticipant(ctx context.Context, schoolID uuid.UUID) (float64, error) {
	return a.billing.ExamPrice(ctx, schoolID)
}

// examEventInvoices memenuhi examevent.InvoiceIssuer memakai billing.Service (ikut transaksi event).
type examEventInvoices struct {
	billing *billing.Service
}

func toEventIssued(inv *billing.IssuedInvoice) *examevent.IssuedInvoice {
	return &examevent.IssuedInvoice{ID: inv.ID, Number: inv.Number, UnitPrice: inv.UnitPrice, Amount: inv.Amount, Paid: inv.Paid}
}

func (a examEventInvoices) IssueEventInvoice(ctx context.Context, req examevent.InvoiceRequest) (*examevent.IssuedInvoice, error) {
	inv, err := a.billing.IssueEventInvoice(ctx, billing.EventInvoiceInput{SchoolID: req.SchoolID, EventID: req.EventID,
		EventName: req.EventName, Participants: req.Participants, PricePerParticipant: req.PricePerParticipant})
	if err != nil {
		return nil, err
	}
	return toEventIssued(inv), nil
}

func (a examEventInvoices) IssueAddonInvoice(ctx context.Context, req examevent.AddonInvoiceRequest) (*examevent.IssuedInvoice, error) {
	students := make([]billing.AddonStudent, len(req.Students))
	for i, s := range req.Students {
		students[i] = billing.AddonStudent{ID: s.ID, Name: s.Name, NIS: s.NIS}
	}
	inv, err := a.billing.IssueAddonInvoice(ctx, billing.AddonInvoiceInput{SchoolID: req.SchoolID, EventID: req.EventID,
		EventName: req.EventName, PricePerParticipant: req.PricePerParticipant, Students: students})
	if err != nil {
		return nil, err
	}
	return toEventIssued(inv), nil
}

func (a examEventInvoices) VoidEventInvoices(ctx context.Context, eventID uuid.UUID, reason string) error {
	return a.billing.VoidEventInvoices(ctx, eventID, reason)
}

// billingEvents memenuhi billing.ExamEvents; events diisi setelah examevent.Service dibuat (examevent
// juga membutuhkan billing untuk harga dan invoice).
type billingEvents struct {
	events *examevent.Service
}

func (a *billingEvents) Activate(ctx context.Context, eventID uuid.UUID) error {
	return a.events.Activate(ctx, eventID)
}

func (a *billingEvents) AddParticipants(ctx context.Context, eventID uuid.UUID, studentIDs []uuid.UUID, invoiceID *uuid.UUID) (int, error) {
	return a.events.AddParticipants(ctx, eventID, studentIDs, invoiceID)
}

func (a *billingEvents) CancelUnpaid(ctx context.Context, eventID uuid.UUID, reason string) error {
	return a.events.CancelUnpaid(ctx, eventID, reason)
}

// learningDocAssignments memenuhi learningdoc.AssignmentSource dari pembagian tugas mengajar.
type learningDocAssignments struct {
	assignments *teachingassignment.Service
}

func (a learningDocAssignments) Assignments(ctx context.Context, schoolID, semesterID uuid.UUID, teacherID *uuid.UUID) ([]learningdoc.Assignment, error) {
	refs, err := a.assignments.SemesterAssignments(ctx, schoolID, semesterID, teacherID)
	if err != nil {
		return nil, err
	}
	out := make([]learningdoc.Assignment, 0, len(refs))
	for _, r := range refs {
		out = append(out, learningdoc.Assignment{TeacherID: r.TeacherID, TeacherName: r.TeacherName,
			TeacherUsername: r.TeacherUsername, ClassID: r.ClassID, ClassName: r.ClassName, GradeLevel: r.GradeLevel,
			SubjectID: r.SubjectID, SubjectCode: r.SubjectCode, SubjectName: r.SubjectName})
	}
	return out, nil
}

// learningDocFiles memenuhi learningdoc.FileStore dengan media (MinIO).
type learningDocFiles struct {
	media *media.Service
}

func (a learningDocFiles) Store(ctx context.Context, schoolID, uploader uuid.UUID, filename, mime string, data []byte) (uuid.UUID, error) {
	return a.media.StoreLearningDoc(ctx, media.LearningDocInput{SchoolID: schoolID, UploadedBy: uploader, Filename: filename,
		MimeType: mime, Data: data})
}

func (a learningDocFiles) Discard(ctx context.Context, schoolID, mediaID uuid.UUID) error {
	return a.media.DiscardLearningDoc(ctx, schoolID, mediaID)
}

func (a learningDocFiles) DownloadURL(ctx context.Context, schoolID, mediaID uuid.UUID) (string, time.Time, error) {
	return a.media.DownloadURL(ctx, schoolID, mediaID)
}

// journalAssignments memenuhi journal.AssignmentSource: tugas mengajar hanya dipakai bila produk
// Administrasi sekolah aktif (rencana §4.4); selain itu jurnal bebas isi.
type journalAssignments struct {
	billing     *billing.Service
	assignments *teachingassignment.Service
}

func (a journalAssignments) TeacherAssignments(ctx context.Context, schoolID, teacherID, semesterID uuid.UUID) ([]journal.AssignedPair, bool, error) {
	active, err := a.billing.IsActive(ctx, schoolID, product.Admin)
	if err != nil || !active {
		return nil, false, err
	}
	refs, err := a.assignments.SemesterAssignments(ctx, schoolID, semesterID, &teacherID)
	if err != nil || len(refs) == 0 {
		return nil, false, err
	}
	out := make([]journal.AssignedPair, 0, len(refs))
	for _, r := range refs {
		out = append(out, journal.AssignedPair{ClassID: r.ClassID, ClassName: r.ClassName, SubjectID: r.SubjectID,
			SubjectName: r.SubjectName, HoursPerWeek: r.HoursPerWeek, Role: r.Role})
	}
	return out, true, nil
}
