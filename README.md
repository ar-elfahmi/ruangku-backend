# RuangKu Backend

RuangKu adalah REST API untuk peminjaman ruangan kampus. Mahasiswa atau dosen mengajukan peminjaman ruang pada rentang waktu tertentu, lalu pengelola menyetujui atau menolaknya. Sistem menjamin dua peminjaman aktif tidak pernah bentrok pada ruang dan waktu yang sama.

Notifikasi dibuat secara asinkron: API menulis tugas ke Redis, lalu worker terpisah menyimpannya ke MongoDB. Token akses diperbarui lewat refresh token yang dirotasi dan dapat dicabut saat logout.

Proyek ini dibuat untuk tugas kelompok mata kuliah Backend Lanjut dengan Go, Fiber, PostgreSQL, Redis, dan MongoDB.

## Peran

| Peran | Hak akses |
|---|---|
| `peminjam` | Mendaftar sendiri. Melihat ruang dan jadwal ketersediaan, mengajukan peminjaman, membatalkan peminjaman miliknya, melihat riwayat dan notifikasi miliknya. |
| `pengelola` | Menyetujui atau menolak peminjaman, melihat semua peminjaman, melihat log status setiap peminjaman. |
| `admin` | Mengelola data ruang (tambah, ubah, nonaktifkan) dan mengubah peran pengguna. Akun admin pertama dibuat dari `TEST_ADMIN_*` di `.env`. |

## Fitur

- Registrasi dan login dengan JWT. Akun baru selalu berperan `peminjam`.
- Access token berumur pendek dan refresh token dirotasi. Logout mencabut seluruh keluarga refresh token.
- Manajemen ruang oleh admin. Penghapusan bersifat soft delete (`is_active = false`).
- Cek ketersediaan ruang per tanggal.
- Pengajuan peminjaman dengan status `pending`, lalu `approved`, `rejected`, atau `cancelled`.
- Pencegahan bentrok jadwal di level database, sehingga aman terhadap request bersamaan.
- Log setiap perubahan status, ditulis dalam transaksi yang sama dengan perubahannya.
- Riwayat peminjaman milik sendiri dan daftar seluruh peminjaman dengan filter.
- Notifikasi asinkron per perubahan status, disimpan di MongoDB dan idempoten terhadap tugas yang diulang.
- Format response seragam untuk sukses dan error.
- Dokumentasi OpenAPI (Swagger UI) yang dihasilkan dari anotasi kode.

## Teknologi

| Komponen | Pilihan |
|---|---|
| Bahasa | Go 1.26 |
| Web framework | Fiber v2 |
| Database utama | PostgreSQL 16 (driver pgx v5) |
| Antrean tugas | Redis 7.4 + Asynq |
| Penyimpanan notifikasi | MongoDB 7.0 (driver mongo-driver v2) |
| Autentikasi | JWT HS256, password di-hash dengan bcrypt |
| Dokumentasi API | swag v1.16.6 + gofiber/swagger v1.1.1 |
| Zona waktu | `Asia/Jakarta` (+07:00) |
| Infrastruktur lokal | Docker Compose |

## Struktur Proyek

Arsitekturnya Clean Architecture tanpa controller/handler. Method service menerima `*fiber.Ctx` dan langsung menjadi endpoint.

```
main.go            wiring dependency dan menjalankan server
cmd/worker/        entry point worker notifikasi
route/             daftar route dan middleware per route
middleware/        RequireAuth, RequireRole
helper/            response, error, validator, JWT, password
config/            konfigurasi typed dari environment, konfigurasi Fiber
database/          koneksi PostgreSQL dan MongoDB
migrations/        skema database (001_init.sql, 002_refresh_tokens.sql)
queue/             producer, worker, dan kontrak tugas Asynq
app/model/         struct request, response, dan entitas
app/repository/    akses database (SQL dan MongoDB)
app/service/       aturan bisnis dan endpoint
apidocs/           hasil generate Swagger (jangan diedit manual)
scripts/           migrate.ps1
http/              berkas uji REST Client
```

## Desain Database

Skema PostgreSQL ada di `migrations/`. Migrasi hanya dijalankan oleh `scripts/migrate.ps1`; container tidak lagi menjalankan berkas migrasi secara otomatis saat volume dibuat.

```mermaid
erDiagram
    users ||--o{ bookings : "mengajukan"
    users ||--o{ refresh_families : "memiliki"
    users ||--o{ refresh_tokens : "memiliki"
    refresh_families ||--o{ refresh_tokens : "berisi"
    rooms ||--o{ bookings : "dipinjam"
    bookings ||--o{ booking_logs : "dicatat"
    users ||--o{ booking_logs : "melakukan"

    users {
        int id PK
        varchar name
        varchar email "unik, tidak membedakan huruf besar/kecil"
        varchar password_hash
        varchar role "admin | pengelola | peminjam"
        timestamptz created_at
    }
    refresh_families {
        varchar id PK
        int user_id FK
        timestamptz created_at
        timestamptz revoked_at
        varchar revoked_reason "logout | reuse"
    }
    refresh_tokens {
        varchar jti PK
        varchar family_id FK
        int user_id FK
        timestamptz issued_at
        timestamptz expires_at
        timestamptz used_at
        varchar replaced_by
    }
    rooms {
        int id PK
        varchar code "unik, huruf besar"
        varchar name
        varchar building
        int capacity "1 sampai 1000"
        boolean is_active
        timestamptz created_at
    }
    bookings {
        int id PK
        int user_id FK
        int room_id FK
        varchar purpose
        timestamptz start_time
        timestamptz end_time
        varchar status "pending | approved | rejected | cancelled"
        timestamptz created_at
    }
    booking_logs {
        int id PK
        int booking_id FK
        int actor_id FK
        varchar from_status "null saat peminjaman dibuat"
        varchar to_status
        varchar note
        timestamptz created_at
    }
```

Aturan penting di level database:

- `bookings` memakai constraint `EXCLUDE USING gist` pada `room_id` dan rentang waktu `[start_time, end_time)`. Hanya peminjaman `pending` dan `approved` yang memblokir ruang. Peminjaman 10.00-12.00 dan 12.00-14.00 tidak bentrok.
- `start_time` harus lebih kecil dari `end_time`.
- Foreign key `bookings` memakai `ON DELETE RESTRICT`. Log ikut terhapus bila peminjamannya dihapus (`ON DELETE CASCADE`).
- Database hanya menyimpan `jti` dan metadata refresh token, bukan nilai tokennya. Token yang sudah dipakai tidak dapat dipakai ulang; pemakaian ulang mencabut seluruh keluarga token.

Notifikasi disimpan di koleksi MongoDB `notifications` dengan index unik `(booking_id, status)` sebagai pengaman duplikat dan index `(user_id, created_at desc)` untuk daftar per pengguna.

### Status peminjaman

| Perubahan | Dilakukan oleh |
|---|---|
| `pending` ke `approved` | pengelola |
| `pending` ke `rejected` | pengelola |
| `pending` ke `cancelled` | peminjam pemilik |
| `approved` ke `cancelled` | peminjam pemilik |

Perubahan lain ditolak dengan 409. Setiap perubahan yang berhasil menghasilkan satu tugas notifikasi.

## Daftar Endpoint

Semua endpoint berada di bawah `/api/v1`. Endpoint selain `/health`, `/auth/register`, `/auth/login`, dan `/auth/refresh` membutuhkan header `Authorization: Bearer <access_token>`.

| Method | Path | Akses | Pemilik |
|---|---|---|---|
| GET | `/health` | publik | A |
| POST | `/auth/register` | publik | D |
| POST | `/auth/login` | publik | D |
| POST | `/auth/refresh` | publik (memakai refresh token) | D |
| POST | `/auth/logout` | semua peran | D |
| GET | `/auth/me` | semua peran | D |
| PATCH | `/users/:id/role` | admin | D |
| GET | `/rooms` | semua peran | C |
| GET | `/rooms/:id` | semua peran | C |
| POST | `/rooms` | admin | C |
| PUT | `/rooms/:id` | admin | C |
| DELETE | `/rooms/:id` | admin | C |
| GET | `/rooms/:id/availability?date=YYYY-MM-DD` | semua peran | C |
| POST | `/bookings` | peminjam | B |
| PATCH | `/bookings/:id/cancel` | peminjam pemilik | B |
| PATCH | `/bookings/:id/approve` | pengelola | B |
| PATCH | `/bookings/:id/reject` | pengelola | B |
| GET | `/bookings/:id/logs` | pemilik atau pengelola | B |
| GET | `/bookings/mine?status=` | peminjam | D |
| GET | `/bookings?status=&room_id=` | pengelola | D |
| GET | `/notifications?is_read=` | semua peran | C |
| GET | `/notifications/unread-count` | semua peran | C |
| PATCH | `/notifications/:id/read` | semua peran | C |
| PATCH | `/notifications/read-all` | semua peran | C |

Swagger UI tersedia di `/api/v1/swagger/index.html` dan tidak dihitung sebagai endpoint API.

Contoh response sukses dan error:

```json
{ "success": true, "message": "ruang berhasil dibuat", "data": { "id": 1, "code": "LAB-01" } }
```

```json
{ "success": false, "message": "data tidak valid", "errors": { "capacity": "wajib diisi" } }
```

Response login berisi access token dan refresh token:

```json
{
  "success": true,
  "message": "login berhasil",
  "data": {
    "access_token": "...",
    "expires_in": 900,
    "refresh_token": "...",
    "refresh_expires_in": 604800
  }
}
```

Response `204` tidak memiliki body.

## Dokumentasi API (Swagger)

Jalankan API, lalu buka:

```
http://localhost:8080/api/v1/swagger/index.html
```

Untuk endpoint yang membutuhkan autentikasi, klik **Authorize** lalu isi access token dari response login.

Berkas hasil generate ada di `apidocs/` (`docs.go`, `swagger.json`, `swagger.yaml`) dan ikut di-commit. Jangan mengeditnya manual; ubah anotasi pada method service atau `swagger_info.go`, lalu generate ulang:

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g swagger_info.go -o apidocs --outputTypes go,json,yaml
```

Kecocokan route dengan dokumentasi diperiksa oleh test:

```bash
go test -run TestSwaggerCoversEveryRoute ./...
```

## Cara Menjalankan

Prasyarat: Go 1.26, Docker, dan PowerShell (`pwsh` di Linux/macOS) untuk `scripts/migrate.ps1`. API memeriksa koneksi PostgreSQL dan MongoDB saat start; Redis dipakai untuk antrean, jadi ketiga container harus aktif sebelum API dan worker dijalankan.

Pastikan source sudah terbaru sebelum mulai: `git switch main` lalu `git pull`.

Urutan dari awal:

1. Siapkan berkas environment.

   ```bash
   cp .env.example .env
   ```

   Di PowerShell: `Copy-Item .env.example .env`. Buka `.env` dan ganti semua placeholder `<...>`. Untuk stack Docker Compose lokal, nilai berikut sudah cocok:

   | Key | Nilai |
   |---|---|
   | `APP_PORT` | `8080` |
   | `APP_TIMEZONE` | `Asia/Jakarta` |
   | `DB_URL` | `postgres://ruangku:ruangku@localhost:5432/ruangku?sslmode=disable` |
   | `JWT_SECRET` | minimal 32 karakter acak |
   | `JWT_REFRESH_SECRET` | minimal 32 karakter acak, **berbeda** dari `JWT_SECRET` |
   | `REDIS_ADDR` | `127.0.0.1:6379` |
   | `REDIS_DB` | `0` |
   | `MONGO_URI` | `mongodb://127.0.0.1:27017` |
   | `MONGO_DB` | `ruangku` |
   | `WORKER_CONCURRENCY` | `5` |

   MongoDB dan Redis di Compose lokal berjalan tanpa autentikasi dan hanya terikat ke `127.0.0.1`, jadi jangan memakai username/password di `MONGO_URI` untuk setup ini. Jangan commit `.env`.

2. Jalankan container dan tunggu sampai sehat.

   ```bash
   docker compose pull
   docker compose up -d
   docker compose ps
   ```

   Kolom status `postgres`, `redis`, dan `mongo` harus `healthy` sebelum lanjut.

3. Terapkan migrasi.

   ```powershell
   .\scripts\migrate.ps1
   ```

   Di Linux/macOS: `pwsh ./scripts/migrate.ps1`. Parameter yang tersedia: `-Database` (bawaan `ruangku`), `-MigrationsDir` (bawaan `migrations`), dan `-CreateDatabase` (membuat database bila belum ada). Tidak ada parameter yang men-drop data. Pada database lama yang dibuat oleh mount `initdb`, skrip memverifikasi struktur `001` lalu mencatatnya sebagai baseline sebelum menerapkan `002`.

4. Unduh dependensi bila perlu, lalu jalankan API dan worker di dua terminal terpisah.

   ```bash
   go mod download
   go run .
   ```

   ```bash
   go run ./cmd/worker
   ```

   Worker wajib berjalan agar notifikasi tersimpan. Tanpa worker, peminjaman tetap berhasil tetapi daftar notifikasi tidak bertambah.

5. Cek API.

   ```bash
   curl http://localhost:8080/api/v1/health
   ```

### Kesehatan, log, dan berhenti

- Status container: `docker compose ps`.
- Status satu container: `docker inspect --format "{{.State.Health.Status}}" ruangku-postgres` (atau `ruangku-redis`, `ruangku-mongo`).
- Cek per layanan: `docker compose exec postgres pg_isready -U ruangku -d ruangku`, `docker compose exec redis redis-cli ping` (jawaban `PONG`), dan `docker compose exec mongo mongosh --quiet --eval "db.adminCommand('ping')"`.
- Log container: `docker compose logs -f --tail 100 postgres` (atau `redis`, `mongo`).
- Log API dan worker tampil di terminal masing-masing.
- Berhenti tanpa menghapus data: `Ctrl+C` di terminal API dan worker. Worker menyelesaikan tugas yang sedang berjalan lalu berhenti. Setelah itu jalankan `docker compose stop` (container tetap ada) atau `docker compose down` (container dan network dihapus, **volume tetap**).
- Jangan memakai `docker compose down -v` atau `docker volume rm` sebagai prosedur setup/update karena keduanya menghapus volume.

### Variabel environment

`APP_ENV` menentukan sumber konfigurasi. Nilai `dev` (bawaan) memakai variabel di tabel pertama; nilai `test` memakai variabel `TEST_*` di tabel kedua. API dan worker menolak start bila variabel yang mereka butuhkan kosong atau bila target test tidak aman.

| Key | Contoh | Keterangan |
|---|---|---|
| `APP_ENV` | `dev` | Mode konfigurasi: `dev` atau `test`. |
| `APP_PORT` | `8080` | Port API di mode `dev`. |
| `APP_TIMEZONE` | `Asia/Jakarta` | Zona waktu aplikasi. |
| `DB_URL` | `postgres://ruangku:ruangku@localhost:5432/ruangku?sslmode=disable` | Koneksi PostgreSQL. |
| `JWT_SECRET` | minimal 32 karakter | Kunci access token. Aplikasi menolak start bila terlalu pendek. |
| `JWT_TTL_MINUTES` | `15` | Masa berlaku access token. |
| `JWT_REFRESH_SECRET` | minimal 32 karakter, berbeda dari `JWT_SECRET` | Kunci refresh token. |
| `JWT_REFRESH_TTL_HOURS` | `168` | Masa berlaku refresh token (7 hari, bergulir setiap rotasi). |
| `REDIS_ADDR` | `127.0.0.1:6379` | Alamat Redis untuk antrean. |
| `REDIS_DB` | `0` | Database logis Redis. |
| `MONGO_URI` | `mongodb://127.0.0.1:27017` | Koneksi MongoDB. |
| `MONGO_DB` | `ruangku` | Nama database MongoDB. |
| `WORKER_CONCURRENCY` | `5` | Jumlah tugas yang diproses worker bersamaan. Harus lebih dari 0. |
| `TEST_ADMIN_NAME` | `Admin` | Nama akun admin awal. Dibaca di mode `dev` dan `test`. |
| `TEST_ADMIN_EMAIL` | `admin@ruangku.local` | Email akun admin awal. |
| `TEST_ADMIN_PASSWORD` | password pilihan | Password akun admin awal. |

Variabel test dipakai oleh `go test` dan, dengan `APP_ENV=test`, oleh API dan worker:

| Key | Contoh | Keterangan |
|---|---|---|
| `TEST_API_URL` | `http://127.0.0.1:8081` | Alamat API test. Port diambil dari sini saat `APP_ENV=test`. |
| `TEST_DB_URL` | `postgres://ruangku:ruangku@localhost:5432/ruangku_test?sslmode=disable` | PostgreSQL test. Nama database wajib berakhiran `_test`. |
| `TEST_REDIS_ADDR` | `127.0.0.1:6379` | Redis test. |
| `TEST_REDIS_DB` | `15` | Wajib `15`. |
| `TEST_MONGO_URI` | `mongodb://127.0.0.1:27017` | MongoDB test. |
| `TEST_MONGO_DB` | `ruangku_test` | Wajib berakhiran `_test`. |
| `TEST_ADMIN_NAME` | `Admin Test` | Nama admin untuk test. |
| `TEST_ADMIN_EMAIL` | `admin@ruangku.local` | Email admin untuk test. |
| `TEST_ADMIN_PASSWORD` | password pilihan | Password admin untuk test. |

`APP_TIMEZONE`, `JWT_SECRET`, `JWT_TTL_MINUTES`, `JWT_REFRESH_SECRET`, `JWT_REFRESH_TTL_HOURS`, dan `WORKER_CONCURRENCY` tetap dibaca dari tabel pertama di kedua mode.

Opsional untuk Compose: `POSTGRES_PORT`, `REDIS_PORT`, `MONGO_PORT` (bawaan `5432`, `6379`, `27017`).

### Akun admin awal

Saat API start, akun admin dibuat dari `TEST_ADMIN_NAME`, `TEST_ADMIN_EMAIL`, dan `TEST_ADMIN_PASSWORD` bila email tersebut belum ada. Jika email atau password kosong, tidak ada akun admin yang dibuat. `.env.example` hanya berisi placeholder, jadi isi dengan nilai nyata sebelum menjalankan API:

```
TEST_ADMIN_NAME=Admin
TEST_ADMIN_EMAIL=admin@ruangku.local
TEST_ADMIN_PASSWORD=ubah-password-ini
```

Berkas `http/auth.http` memakai `admin@ruangku.local` / `admin12345`. Samakan nilai di `.env` dengan berkas itu atau ubah variabel di berkas tersebut. Ganti password bila aplikasi dipakai di luar lingkungan belajar.

## Cara Menguji

### Uji manual dengan REST Client

Buka berkas di folder `http/` dengan ekstensi [REST Client](https://marketplace.visualstudio.com/items?itemName=humao.rest-client) di VS Code, lalu jalankan request satu per satu. Urutan yang disarankan:

1. `auth.http` — registrasi, login, refresh, logout.
2. `rooms.http` — manajemen ruang dan ketersediaan.
3. `bookings.http` — siklus peminjaman; setiap perubahan status membuat tugas notifikasi.
4. `history.http` — riwayat peminjaman.
5. `notifications.http` — daftar, jumlah belum dibaca, tandai dibaca. Jalankan setelah `bookings.http` dengan worker aktif; bila daftar masih kosong, ulangi request beberapa saat kemudian.

### Unit test

```bash
go test ./...
```

Test ini tidak membutuhkan Docker atau database. Termasuk di dalamnya test cakupan Swagger (`TestSwaggerCoversEveryRoute`).

### Integration test

Integration test memakai database, Redis, dan MongoDB terpisah, serta API test di port `8081`. Sekali per anggota:

```bash
docker compose exec postgres psql -U ruangku -d postgres -c "CREATE DATABASE ruangku_test"
```

```powershell
.\scripts\migrate.ps1 -Database ruangku_test
```

Isi blok `TEST_*` di `.env`. Variabel yang diset di terminal menang atas isi `.env`, jadi nilai test juga bisa diberikan lewat `$env:` tanpa mengubah berkas. Lalu jalankan API test dan worker test di dua terminal:

```powershell
$env:APP_ENV="test"
go run .
```

```powershell
$env:APP_ENV="test"
go run ./cmd/worker
```

Di terminal ketiga:

```bash
go test -tags integration ./... -count=1
```

Di bash, set mode dengan `APP_ENV=test go run .` (atau `APP_ENV=test go run ./cmd/worker`).

`testutil` melewati integration test bila variabel `TEST_*` belum diisi, dan menolak berjalan bila nama database PostgreSQL/MongoDB tidak berakhiran `_test` atau `TEST_REDIS_DB` bukan `15`. Sebelum test utama, satu pengecekan canary memastikan API test benar-benar memakai database test. Jika `localhost` tidak dapat dihubungi di lingkungan Anda, gunakan `127.0.0.1` pada `TEST_API_URL`.

Data test memakai awalan unik sehingga tidak perlu dihapus. Pembersihan database test bersifat manual dan opsional, misalnya `DROP DATABASE ruangku_test` atau `redis-cli -n 15 FLUSHDB`, dan tidak pernah menyentuh database `ruangku`.

## Batasan

1. Tugas yang gagal masuk ke Redis saat enqueue tidak dapat dipulihkan oleh retry Asynq karena tugas tersebut tidak pernah dibuat.
2. Crash pada API antara commit PostgreSQL dan enqueue menghilangkan notifikasi untuk perubahan itu.
3. Redis memakai AOF `everysec`, sehingga crash Redis dapat menghilangkan tugas yang diterima sekitar satu detik terakhir.
4. Peminjaman tetap menjadi sumber kebenaran; notifikasi yang hilang tidak memengaruhi data peminjaman.
5. Tugas yang kehabisan retry diarsipkan oleh Asynq; belum ada UI atau prosedur pemulihan otomatis.
6. Urutan notifikasi untuk dua perubahan status yang berdekatan mengikuti `occurred_at` dari API, bukan urutan commit database.
7. Access token tetap berlaku sampai `exp` setelah logout (paling lama 15 menit).
8. Dua request refresh paralel dengan token yang sama dianggap pemakaian ulang dan mencabut seluruh keluarga token.
9. Masa berlaku refresh token bergulir setiap rotasi; belum ada batas umur absolut untuk satu keluarga token.
10. Redis dan MongoDB lokal berjalan tanpa autentikasi dan hanya terikat ke `127.0.0.1`. Hanya untuk pengembangan.

## Anggota Tim

| Anggota | Peran | Tanggung jawab |
|---|---|---|
| A (ar-elfahmi) | Git Master | Setup repo, fondasi dan kontrak, Compose, healthcheck, environment, `scripts/migrate.ps1`, wiring route, worker, dan Swagger, review serta merge |
| B | Developer | Siklus hidup peminjaman, log status, producer/worker notifikasi, integration test, konfigurasi typed |
| C | Developer | Manajemen ruang dan ketersediaan, API notifikasi, anotasi Swagger, README |
| D | Developer | Autentikasi, pengguna, riwayat peminjaman, refresh token dan logout |
