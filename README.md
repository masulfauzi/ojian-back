# exam-api

Backend aplikasi ujian online multi-sekolah. Go + Fiber v2, PostgreSQL (GORM), migrasi dengan golang-migrate, JWT, dokumentasi Swagger (swaggo). Arsitekturnya modular per fitur; saat ini ada modul `auth` dan `user`.

## Prasyarat

| Tool | Versi | Instalasi |
|---|---|---|
| Go | 1.23+ | https://go.dev/dl |
| Docker + Docker Compose | terbaru | https://docs.docker.com/get-docker |
| CLI `migrate` | v4 (dengan driver postgres) | `go install -tags 'postgres' github.com/golang-migrate/migrate/v4/cmd/migrate@latest` |
| CLI `swag` | v1.16.x | `go install github.com/swaggo/swag/cmd/swag@v1.16.4` |

Makefile mencari `migrate` dan `swag` di `PATH`, lalu di `$(go env GOPATH)/bin`. Lokasi lain bisa diberikan lewat `make swag SWAG=/path/ke/swag`.

## Setup dari nol

```bash
cp .env.example .env      # lalu ganti JWT_SECRET (min. 32 karakter) dan SEED_ADMIN_PASSWORD
make db-up                # jalankan PostgreSQL (docker compose)
make migrate-up           # buat tabel
make seed                 # buat admin pertama dari SEED_ADMIN_*
make run                  # server di http://localhost:8080
```

Kalau port 5432 atau 8080 sudah dipakai, ubah `DB_PORT` atau `APP_PORT` di `.env`. `docker-compose.yml` dan Makefile membaca nilai yang sama.

Contoh login:

```bash
curl -s -X POST http://localhost:8080/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","password":"<SEED_ADMIN_PASSWORD>"}'
```

## Perintah Makefile

| Perintah | Fungsi |
|---|---|
| `make run` | `go run ./cmd/api` |
| `make build` | build binary ke `./bin/api` |
| `make test` | `go test ./... -race -cover` |
| `make lint` | `go vet ./...` |
| `make swag` | generate ulang `docs/` dari anotasi swaggo |
| `make db-up` / `make db-down` | nyalakan/matikan PostgreSQL |
| `make migrate-up` | jalankan semua migrasi |
| `make migrate-down` | batalkan 1 migrasi terakhir |
| `make migrate-create name=xxx` | buat pasangan file migrasi baru |
| `make seed` | buat admin pertama (bisa dijalankan berulang, dilewati bila sudah ada) |

## Endpoint

Base path: `/api/v1`. Endpoint terproteksi memakai header `Authorization: Bearer <access_token>`.

| Method | Path | Akses | Keterangan |
|---|---|---|---|
| GET | `/health` | publik | status aplikasi + ping database (di luar `/api/v1`) |
| POST | `/api/v1/auth/login` | publik | login, dibatasi 10 percobaan/menit/IP |
| POST | `/api/v1/auth/refresh` | publik | tukar refresh token dengan pasangan token baru |
| GET | `/api/v1/auth/me` | login | data user yang sedang login |
| POST | `/api/v1/auth/change-password` | login | ganti password (wajib password lama) |
| GET | `/api/v1/users` | admin | list; query `page`, `limit` (maks 100), `search`, `role` |
| GET | `/api/v1/users/:id` | admin | detail user |
| POST | `/api/v1/users` | admin | buat user |
| PUT | `/api/v1/users/:id` | admin | ubah `name`, `email`, `role`, `is_active` |
| DELETE | `/api/v1/users/:id` | admin | soft delete (tidak bisa menghapus akun sendiri) |

**Swagger UI:** http://localhost:8080/swagger/index.html. Hanya aktif bila `APP_ENV` bukan `production`.

### Format response

```json
{ "success": true, "message": "OK", "data": {}, "meta": { "page": 1, "limit": 10, "total": 100, "total_pages": 10 } }
{ "success": false, "message": "Validasi gagal", "errors": [ { "field": "email", "message": "format email tidak valid" } ] }
```

`meta` hanya ada di endpoint list, dan `errors` hanya ada pada error validasi. Error 500 selalu memakai pesan generik; detailnya ada di log.

## Struktur proyek

```
cmd/api          entry point server (+ anotasi umum Swagger)
cmd/seed         membuat admin pertama
internal/app     fiber app, middleware global, error handler, wiring modul (modules.go)
internal/config  Config + Load() dari .env
internal/database koneksi GORM + pool
internal/shared  apperror, response, validator, pagination, middleware (generik, tanpa logika fitur)
internal/modules satu folder per fitur (auth, user)
migrations       file .sql golang-migrate
docs             hasil `make swag` (jangan diedit manual)
```

## Cara menambah modul baru

Contoh untuk modul `school`:

1. **Buat folder `internal/modules/school`** berisi:
   - `model.go`: entity GORM (pakai `gorm.DeletedAt` bila perlu soft delete) + `TableName()`.
   - `dto.go`: struct request (dengan tag `validate` dan `example`) dan response, plus fungsi konversi entity → DTO.
   - `repository.go`: interface `Repository` + implementasi GORM. Hanya file ini yang boleh memakai `*gorm.DB`, dan selalu lewat `db.WithContext(ctx)`. Kembalikan sentinel error seperti `ErrNotFound`.
   - `service.go`: logika bisnis. Menerima `context.Context`, mengembalikan DTO atau `*apperror.Error`, dan tidak boleh mengenal Fiber.
   - `handler.go`: parse request, `validate.BindBody`, panggil service, kirim lewat `response.*`.
   - `routes.go`: `func (m *Module) RegisterRoutes(router fiber.Router)`.
   - `module.go`: `type Module struct{ handler *Handler; ... }` + `func New(...) *Module`.
2. **Buat migrasi:** `make migrate-create name=create_schools_table`, lalu isi file `.up.sql` dan `.down.sql`. Down harus benar-benar membalik up.
3. **Rakit dan daftarkan modul** di `internal/app/modules.go`: buat repository → service → `school.New(...)`, lalu tambahkan ke slice `modules`. Kalau modul butuh data dari modul lain, definisikan interface kecil di modul tersebut dan tulis adapter di `modules.go` (lihat `authUserFinder`). Modul tidak boleh saling import.
4. **Tambahkan anotasi swaggo** di setiap handler (`@Summary`, `@Tags`, `@Param`, `@Success`, `@Failure`, `@Router`, dan `@Security BearerAuth` bila terproteksi), lalu jalankan `make swag`.
5. **Tulis test service** (`service_test.go`) memakai fake/mock repository, tanpa database.

## Keputusan desain

Beberapa hal tidak diatur di issue. Berikut pilihan yang diambil:

- **Lokasi proyek:** isi proyek berada langsung di root repo ini, bukan di subfolder `exam-api/`. Import path: `github.com/USERNAME/exam-api`.
- **Versi dependensi dipin agar kompatibel dengan Go 1.23.** Versi terbaru `x/crypto`, `validator`, dan `driver/postgres` butuh Go ≥ 1.25. Ketika naik versi Go, dependensi bisa di-upgrade dengan `go get -u`.
- **Menghapus akun sendiri** → `400 Bad Request`.
- **User nonaktif saat login:** kalau password salah, pesannya tetap generik. Kalau password benar tetapi akun nonaktif, API mengembalikan `401 "Akun tidak aktif"`. Saat email tidak ditemukan, bcrypt tetap dijalankan dengan hash dummy agar waktu responsnya setara.
- **Token stateless:** middleware `Authenticated` hanya memverifikasi JWT tanpa query database. Akibatnya access token milik user yang baru dinonaktifkan/dihapus masih berlaku sampai kedaluwarsa (default 15 menit). `/auth/me`, `/auth/refresh`, dan `/auth/change-password` selalu mengecek ulang bahwa user masih ada dan aktif. Refresh token lama tidak dicabut setelah refresh; blacklist atau rotasi berbasis DB bisa ditambahkan nanti.
- **Rate limit login** memakai storage in-memory Fiber, jadi batasnya berlaku per instance.
- **Paginasi:** `limit` > 100 dipotong menjadi 100, sedangkan `page`/`limit` yang tidak valid memakai default (1/10). `role` yang tidak dikenal pada filter list → 400.
- **PUT `/users/:id`** mewajibkan semua field (`name`, `email`, `role`, `is_active`).
- **Password:** minimal 8 karakter dan maksimal 72 **byte** (batas bcrypt). Password baru pada change-password harus berbeda dari password lama.
- **Email:** selain dinormalisasi di aplikasi, database juga punya `CHECK (email = lower(email))`.
- **UUID** dibuat di aplikasi (`uuid.New()`). Default `gen_random_uuid()` di DB tetap ada untuk insert manual.
- **GORM** memakai `TranslateError: true` sehingga pelanggaran unique index dipetakan ke 409, termasuk saat terjadi race condition.
- **`/health`** tidak masuk Swagger karena berada di luar basePath `/api/v1`. Response-nya 503 bila database tidak bisa di-ping.
- **Logger GORM level `info` di development** mencetak semua SQL, termasuk hash password saat insert. Di production level-nya `warn`.
- **`DB_URL` di Makefile** tidak meng-URL-encode password. Kalau password DB mengandung karakter khusus, set `DB_URL` secara manual: `make migrate-up DB_URL=...`.
