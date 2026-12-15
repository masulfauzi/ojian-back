//go:build integration

package integration

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"github.com/masulfauzi/ojian-back/internal/database"
	"github.com/masulfauzi/ojian-back/internal/modules/billing"
	"github.com/masulfauzi/ojian-back/internal/modules/examevent"
	"github.com/masulfauzi/ojian-back/internal/modules/schedule"
	"github.com/masulfauzi/ojian-back/internal/shared/clock"
	"github.com/masulfauzi/ojian-back/internal/shared/date"
)

// loginAs memberi password dan role pada akun uji lalu login lewat API.
func loginAs(t *testing.T, db *gorm.DB, api apiClient, user uuid.UUID, role string) string {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("rahasia123"), bcrypt.MinCost)
	require.NoError(t, err)
	exec(t, db, `UPDATE users SET password_hash = ? WHERE id = ?`, string(hash), user)
	exec(t, db, `INSERT INTO user_roles (user_id, role_id, is_default)
		SELECT ?, id, true FROM roles WHERE code = ? AND school_id IS NULL`, user, role)
	var username string
	require.NoError(t, db.Raw(`SELECT username FROM users WHERE id = ?`, user).Row().Scan(&username))
	return login(t, api, username)
}

// TestEventInvoiceFilterHTTP: exam_event_id mengembalikan invoice awal dan tambahan event itu saja,
// dibatasi ke sekolah pemanggil; berlaku juga untuk daftar invoice platform.
func TestEventInvoiceFilterHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	ctx := context.Background()
	lw := newLiveWorld(t, db)
	other := newLiveWorld(t, db)
	platform := platformToken(t, db, api)
	admin := loginAs(t, db, api, lw.admin, "school_admin")
	otherAdmin := loginAs(t, db, api, other.admin, "school_admin")

	b, events := billingAndEvents(db, clock.Real{}, 50)
	day := func(n int) string { return time.Now().AddDate(0, 0, n).Format(date.Layout) }
	submit := func(starts, ends string) uuid.UUID {
		ev, err := events.Create(ctx, adminOf(lw.world), examevent.EventRequest{Name: "Event " + starts, Category: "midterm",
			SemesterID: lw.sem, StartsOn: starts, EndsOn: ends, ClassIDs: []uuid.UUID{lw.class}})
		require.NoError(t, err)
		_, err = events.Submit(ctx, adminOf(lw.world), nil, ev.ID)
		require.NoError(t, err)
		return ev.ID
	}
	first, second := submit(day(5), day(10)), submit(day(20), day(25))
	firstInv := eventInvoices(t, db, first)
	require.Len(t, firstInv, 1)
	_, err := b.MarkPaidManually(ctx, platformActor(t, db), firstInv[0].ID, billing.MarkPaidRequest{})
	require.NoError(t, err)
	// Siswa baru di kelas sasaran → peserta tambahan.
	uid := uuid.New()
	exec(t, db, `INSERT INTO users (id, school_id, name, username, password_hash) VALUES (?, ?, 'Siswa Baru', ?, 'x')`,
		uid, lw.school, "n"+uid.String()[:8])
	exec(t, db, `INSERT INTO students (id, school_id, user_id, nis, nisn) VALUES (?, ?, ?, 'N99', ?)`,
		lw.late, lw.school, uid, fmt.Sprintf("%010d", rand.Int63n(1e10)))
	exec(t, db, `INSERT INTO class_students (student_id, semester_id, class_id, school_id, academic_year_id)
		VALUES (?, ?, ?, ?, ?)`, lw.late, lw.sem, lw.class, lw.school, lw.year)
	_, err = events.RequestParticipants(ctx, adminOf(lw.world), nil, first,
		examevent.AddParticipantsRequest{StudentIDs: []uuid.UUID{lw.late}})
	require.NoError(t, err)

	get := func(path, token string) apiResult {
		res := api.do(fiber.MethodGet, "/api/v1"+path, token, nil)
		require.Equal(t, 200, res.Status, string(res.Raw))
		return res
	}
	kinds := func(r apiResult) []string {
		out := []string{}
		for _, m := range list(r) {
			out = append(out, m["kind"].(string))
		}
		return out
	}

	assert.Equal(t, 3, total(get("/billing/invoices", admin)), "tanpa filter: semua invoice sekolah")
	res := get("/billing/invoices?exam_event_id="+first.String(), admin)
	assert.Equal(t, 2, total(res))
	assert.ElementsMatch(t, []string{"exam_event", "exam_event_addon"}, kinds(res))
	for _, m := range list(res) {
		assert.Equal(t, first.String(), m["ref_id"])
	}
	assert.Equal(t, []string{"exam_event"}, kinds(get("/billing/invoices?exam_event_id="+second.String(), admin)))
	assert.Equal(t, []string{"exam_event_addon"},
		kinds(get("/billing/invoices?status=unpaid&exam_event_id="+first.String(), admin)), "digabung dengan filter lain")

	// Sekolah lain tidak melihat apa pun.
	assert.Equal(t, 0, total(get("/billing/invoices?exam_event_id="+first.String(), otherAdmin)))

	// Platform: lintas sekolah, dan bisa dipersempit per sekolah.
	assert.Equal(t, 2, total(get("/platform/invoices?exam_event_id="+first.String(), platform)))
	assert.Equal(t, 0, total(get("/platform/invoices?exam_event_id="+first.String()+"&school_id="+other.school.String(), platform)))
	assert.Equal(t, 2, total(get("/billing/invoices?exam_event_id="+first.String()+"&school_id="+lw.school.String(), platform)))

	assert.Equal(t, 400, api.do(fiber.MethodGet, "/api/v1/billing/invoices?exam_event_id=bukan-uuid", admin, nil).Status)
}

// TestStartInactiveEventHTTP: mulai ujian pada event yang sudah ditutup → 409 EXAM_EVENT_NOT_ACTIVE.
func TestStartInactiveEventHTTP(t *testing.T) {
	db := openDB(t)
	api := newAPI(t, db)
	ctx := context.Background()
	lw := newLiveWorld(t, db)
	events := eventService(db, clock.Real{})
	now := time.Now()
	// Status event diperiksa sebelum waktu jadwal, jadi jadwal lusa cukup untuk uji ini.
	ev := activeEvent(t, events, lw.world, lw.sem, now.AddDate(0, 0, 1).Format(date.Layout), now.AddDate(0, 0, 3).Format(date.Layout))
	svc := schedule.NewService(schedule.NewRepository(db), publishedExams{}, scheduleEventsAdapter{events: events}, noDeadlines{},
		database.NewTransactor(db))
	admin := adminOf(lw.world)
	sc, err := svc.Create(ctx, admin, schedule.ScheduleRequest{ExamID: lw.exam, ExamEventID: ev.ID, Title: "Sesi",
		StartsAt: now.Add(48 * time.Hour), EndsAt: now.Add(49 * time.Hour), DurationMinutes: 30})
	require.NoError(t, err)
	_, err = svc.SetClasses(ctx, admin, nil, sc.ID, schedule.ClassesRequest{ClassIDs: []uuid.UUID{lw.class}})
	require.NoError(t, err)
	_, err = svc.Publish(ctx, admin, nil, sc.ID)
	require.NoError(t, err)
	require.NoError(t, examevent.NewRepository(db).UpdateFields(ctx, ev.ID,
		map[string]any{"status": examevent.StatusClosed, "closed_at": time.Now()}))

	var studentUser uuid.UUID
	require.NoError(t, db.Raw(`SELECT user_id FROM students WHERE id = ?`, lw.s1).Row().Scan(&studentUser))
	student := loginAs(t, db, api, studentUser, "student")
	res := api.do(fiber.MethodPost, "/api/v1/exam-schedules/"+sc.ID.String()+"/start", student, map[string]any{})
	assert.Equal(t, 409, res.Status, string(res.Raw))
	assert.Equal(t, "EXAM_EVENT_NOT_ACTIVE", res.Body["code"])
	assert.Contains(t, res.Body["message"], "Event ujian tidak aktif")
}
