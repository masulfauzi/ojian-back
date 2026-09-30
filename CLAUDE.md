# CLAUDE.md

Backend ujian online (Go 1.23, Fiber v2, GORM + PostgreSQL, golang-migrate, JWT, swaggo). Module path: `github.com/USERNAME/exam-api`.

## Perintah

- `make test`: `go test ./... -race -cover` (tanpa DB; wajib lulus)
- `make lint`: `go vet ./...`
- `make swag`: generate ulang `docs/` setiap kali anotasi atau DTO berubah, lalu commit `docs/`
- `make db-up && make migrate-up && make seed && make run`: jalankan lokal
- Go lokal 1.23: jangan menaikkan dependensi ke versi yang butuh Go lebih baru. Gunakan `GOTOOLCHAIN=local go get pkg@versi` sebelum `go mod tidy`.

## Aturan arsitektur (wajib)

1. **Satu fitur = satu folder** `internal/modules/<nama>` berisi `model.go`, `dto.go`, `repository.go`, `service.go`, `handler.go`, `routes.go`, `module.go`, `service_test.go`.
2. **Alur `handler → service → repository`.**
   - Handler: parse/validasi (`validate.BindBody`), panggil service, kirim `response.*`. Tidak boleh ada GORM.
   - Service: logika bisnis, menerima `context.Context`. Tidak boleh ada `*fiber.Ctx` atau `*gorm.DB`.
   - Repository: satu-satunya pemakai GORM untuk tabelnya, selalu `db.WithContext(ctx)`. Kembalikan sentinel error (`ErrNotFound`), dan service yang memetakannya ke `apperror`.
3. **Entity ≠ DTO.** Entity tidak pernah dikirim ke klien. Field rahasia diberi tag `json:"-"`.
4. **Modul tidak saling import.** Kebutuhan lintas modul diekspresikan sebagai interface kecil di modul pemakai (contoh: `auth.UserFinder`), lalu adapternya ditulis di `internal/app/modules.go` (contoh: `authUserFinder`).
5. **Wiring manual** di `internal/app/modules.go`: repo → service → `<modul>.New(...)` → tambahkan ke slice `modules`.
6. **`internal/shared/`** hanya berisi kode generik (apperror, response, validator, pagination, middleware), tanpa logika fitur.
7. **Error:** selalu kembalikan `*apperror.Error` (`BadRequest`, `NotFound`, `Conflict`, `Validation`, `Internal(err)`, ...), jangan `fiber.NewError` atau string. Error handler global (`internal/app/app.go`) yang memetakan ke status HTTP. Error 500 dikirim dengan pesan generik, dan detailnya hanya masuk log slog.
8. **Auth:** pasang `middleware.Authenticated(tokens)` (sudah dirakit, diterima lewat `New`) lalu `middleware.RequireRole(...)`. Ambil identitas dengan `middleware.CurrentUser(c)` / `MustCurrentUser(c)`, bukan `c.Locals` mentah.

## Format response

- Sukses: `{"success":true,"message":"OK","data":...,"meta":{page,limit,total,total_pages}}`. `meta` hanya ada di list (`response.Paginated`).
- Error: `{"success":false,"message":"...","errors":[{"field","message"}]}`. `errors` hanya ada untuk validasi.
- Anotasi Swagger: `response.SuccessBody{data=DTO}` / `response.ErrorBody`.

## Migrasi

- Hanya lewat golang-migrate (`migrations/`, urutan versi linear). **Dilarang `AutoMigrate`.**
- Buat dengan `make migrate-create name=create_<tabel>_table`. Nama file menyebut modulnya, dan `.down.sql` harus membalik `.up.sql`.
- Soft delete memakai kolom `deleted_at` + `gorm.DeletedAt`. Unique index untuk data aktif dibuat partial (`WHERE deleted_at IS NULL`).

## Konvensi lain

- Pesan untuk klien dalam Bahasa Indonesia.
- DTO response wajib punya tag `example:"..."`.
- Setiap handler diberi anotasi swaggo lengkap (`@Security BearerAuth` untuk endpoint terproteksi).
- Test service memakai fake/mock repository (testify), tanpa database sungguhan.
- Keputusan desain yang tidak diatur spesifikasi dicatat di bagian "Keputusan desain" pada README.md.
