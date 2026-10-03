package app

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/USERNAME/exam-api/internal/database"
	"github.com/USERNAME/exam-api/internal/modules/academic"
	"github.com/USERNAME/exam-api/internal/modules/auth"
	"github.com/USERNAME/exam-api/internal/modules/classroom"
	"github.com/USERNAME/exam-api/internal/modules/exam"
	"github.com/USERNAME/exam-api/internal/modules/question"
	"github.com/USERNAME/exam-api/internal/modules/role"
	"github.com/USERNAME/exam-api/internal/modules/school"
	"github.com/USERNAME/exam-api/internal/modules/student"
	"github.com/USERNAME/exam-api/internal/modules/user"
	"github.com/USERNAME/exam-api/internal/shared/apperror"
	"github.com/USERNAME/exam-api/internal/shared/identity"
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
	return info.Code, nil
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
			Type: m.Type, Path: m.Path, Icon: m.Icon, SortOrder: m.SortOrder,
		}
		if len(m.Children) > 0 {
			node.Children = toSidebar(m.Children)
		}
		out = append(out, node)
	}
	return out
}

// schoolRegistrar memenuhi auth.SchoolRegistrar: membuat sekolah (modul school) dan admin
// sekolahnya (modul user) dalam satu transaksi, sehingga tidak ada sekolah tanpa admin.
type schoolRegistrar struct {
	tx      database.Transactor
	schools *school.Service
	users   *user.Service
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
		return nil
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
