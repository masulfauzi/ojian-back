package teachingassignment

import (
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"

	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

// Kode error domain modul ini.
const (
	CodeAllocationExceeded apperror.Code = "ALLOCATION_EXCEEDED"
	CodeMainExists         apperror.Code = "MAIN_TEACHER_EXISTS"
	CodeAssignmentExists   apperror.Code = "ASSIGNMENT_EXISTS"
	CodeNotTeacher         apperror.Code = "NOT_A_TEACHER"
	CodeClassNotInYear     apperror.Code = "CLASS_NOT_IN_SEMESTER"
	CodeSubjectInactive    apperror.Code = "SUBJECT_NOT_USABLE"
	CodeDutyExists         apperror.Code = "DUTY_EXISTS"
	CodeInUse              apperror.Code = "IN_USE"
)

// Status beban mengajar terhadap ambang sekolah.
const (
	LoadBelow = "below"
	LoadOK    = "ok"
	LoadAbove = "above"
)

// Status mapel-kelas pada laporan validasi.
const (
	PairComplete     = "complete"      // JP terbagi = alokasi
	PairUnassigned   = "unassigned"    // ada alokasi, belum ada guru
	PairUnder        = "under"         // JP terbagi < alokasi
	PairOver         = "over"          // JP terbagi > alokasi (mis. alokasi diturunkan setelah pembagian)
	PairNoAllocation = "no_allocation" // ada guru, mapel tidak ada di struktur kurikulum tingkat itu
)

// Alasan butir salin semester dilewati.
const (
	SkipUnmappedClass = "class_unmapped"
	SkipExists        = "exists"
	SkipMainExists    = "main_exists"
	SkipNotTeacher    = "teacher_inactive"
	SkipSubject       = "subject_inactive"
	SkipAllocation    = "allocation_exceeded"
	SkipInvalid       = "invalid"
)

// ValidRole: main atau team.
func ValidRole(r string) bool { return r == RoleMain || r == RoleTeam }

// Overflow menjelaskan pelampauan alokasi kurikulum pada satu mapel-kelas.
type Overflow struct {
	Allocated int // alokasi kurikulum (JP/minggu)
	Assigned  int // JP yang sudah dibagi ke guru lain (tanpa baris yang sedang diubah)
	Requested int // JP baris ini
}

// CheckAllocation: total JP mapel di satu kelas (seluruh guru) tidak boleh melebihi alokasi
// kurikulum. Tanpa alokasi (nil) tidak ada batas; laporan validasi menandainya no_allocation.
func CheckAllocation(allocated *int16, assignedOthers int, requested int16) *Overflow {
	if allocated == nil {
		return nil
	}
	if assignedOthers+int(requested) <= int(*allocated) {
		return nil
	}
	return &Overflow{Allocated: int(*allocated), Assigned: assignedOthers, Requested: int(requested)}
}

// Remaining adalah sisa JP yang masih boleh dibagi (tidak negatif).
func (o Overflow) Remaining() int {
	if r := o.Allocated - o.Assigned; r > 0 {
		return r
	}
	return 0
}

func (o Overflow) Error(className, subjectName string) error {
	return apperror.Coded(CodeAllocationExceeded, http.StatusUnprocessableEntity, fmt.Sprintf(
		"JP %s di kelas %s melebihi alokasi kurikulum: alokasi %d JP, sudah dibagi %d JP, diminta %d JP (sisa %d JP)",
		subjectName, className, o.Allocated, o.Assigned, o.Requested, o.Remaining()))
}

// LoadStatus menandai total beban (JP mengajar + ekuivalensi tugas tambahan) terhadap ambang.
func LoadStatus(total float64, min, max int16) string {
	switch {
	case total < float64(min):
		return LoadBelow
	case total > float64(max):
		return LoadAbove
	}
	return LoadOK
}

// RoundHours membulatkan ekuivalensi JP ke satu desimal (numeric(4,1)).
func RoundHours(h float64) float64 { return math.Round(h*10) / 10 }

// ---- salin semester ----

// CopySource adalah tugas mengajar di semester asal.
type CopySource struct {
	TeacherID   uuid.UUID
	TeacherName string
	ClassID     uuid.UUID
	ClassName   string
	SubjectID   uuid.UUID
	SubjectName string
	Hours       int16
	Role        string
	Notes       *string
}

// CopyPlan adalah tugas asal beserta kelas tujuannya.
type CopyPlan struct {
	CopySource
	TargetClass ClassInfo
}

// MapClasses memetakan kelas asal ke kelas di tahun pelajaran tujuan. Satu tahun pelajaran: kelas
// yang sama (harus ada di target). Lintas tahun: berdasarkan nama kelas (tanpa membedakan huruf
// besar/kecil dan spasi tepi). Kelas tak terpetakan dikembalikan berurutan tanpa duplikat.
func MapClasses(src []CopySource, sameYear bool, target []ClassInfo) ([]CopyPlan, []CopySource, []string) {
	byID := make(map[uuid.UUID]ClassInfo, len(target))
	byName := make(map[string]ClassInfo, len(target))
	for _, c := range target {
		byID[c.ID] = c
		byName[classKey(c.Name)] = c
	}
	var plans []CopyPlan
	var skipped []CopySource
	seen := map[string]bool{}
	var unmapped []string
	for _, s := range src {
		var c ClassInfo
		var ok bool
		if sameYear {
			c, ok = byID[s.ClassID]
		} else {
			c, ok = byName[classKey(s.ClassName)]
		}
		if !ok {
			skipped = append(skipped, s)
			if !seen[classKey(s.ClassName)] {
				seen[classKey(s.ClassName)] = true
				unmapped = append(unmapped, s.ClassName)
			}
			continue
		}
		plans = append(plans, CopyPlan{CopySource: s, TargetClass: c})
	}
	sort.Strings(unmapped)
	return plans, skipped, unmapped
}

func classKey(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }

// ---- laporan validasi ----

// PairState adalah ringkasan satu mapel-kelas untuk laporan validasi.
type PairState struct {
	Class     ClassInfo
	SubjectID uuid.UUID
	Allocated *int16
	Assigned  int
	Teachers  int
	Status    string
}

// EvaluatePairs menyusun status setiap mapel-kelas: semua kombinasi kelas × mapel yang punya
// alokasi pada tingkat kelas itu, ditambah mapel-kelas yang punya guru tanpa alokasi. assigned dan
// teachers per mapel-kelas dari penugasan semester.
func EvaluatePairs(classes []ClassInfo, allocs []Allocation, assigned map[Pair]int, teachers map[Pair]int) []PairState {
	byGrade := map[int16][]Allocation{}
	for _, a := range allocs {
		byGrade[a.GradeLevel] = append(byGrade[a.GradeLevel], a)
	}
	classByID := make(map[uuid.UUID]ClassInfo, len(classes))
	var out []PairState
	covered := map[Pair]bool{}
	for _, c := range classes {
		classByID[c.ID] = c
		for _, a := range byGrade[c.GradeLevel] {
			p := Pair{ClassID: c.ID, SubjectID: a.SubjectID}
			covered[p] = true
			h := a.HoursPerWeek
			st := PairState{Class: c, SubjectID: a.SubjectID, Allocated: &h, Assigned: assigned[p], Teachers: teachers[p]}
			switch {
			case st.Assigned == 0:
				st.Status = PairUnassigned
			case st.Assigned < int(h):
				st.Status = PairUnder
			case st.Assigned > int(h):
				st.Status = PairOver
			default:
				st.Status = PairComplete
			}
			out = append(out, st)
		}
	}
	for p, n := range assigned {
		if covered[p] {
			continue
		}
		c, ok := classByID[p.ClassID]
		if !ok {
			continue
		}
		out = append(out, PairState{Class: c, SubjectID: p.SubjectID, Assigned: n, Teachers: teachers[p], Status: PairNoAllocation})
	}
	return out
}
