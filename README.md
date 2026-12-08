# RuangKu Backend

RuangKu adalah REST API untuk peminjaman ruangan kampus. Mahasiswa atau dosen mengajukan peminjaman ruang pada rentang waktu tertentu, lalu pengelola menyetujui atau menolaknya. Sistem menjamin dua peminjaman aktif tidak pernah bentrok pada ruang dan waktu yang sama.

Notifikasi dibuat secara asynchronous: API write task ke Redis, lalu worker write ke MongoDB. Access token di-renew lewat refresh token yang di-rotate dan dapat di-revoke saat logout.

Proyek ini dibuat untuk tugas kelompok mata kuliah Backend Lanjut dengan Go, Fiber, PostgreSQL, Redis, dan MongoDB.

## Roles

| Role | Privileges |
|---|---|
| `peminjam` | Register. Melihat ruang dan jadwal ketersediaan, mengajukan peminjaman, membatalkan peminjaman miliknya, melihat history dan notifikasi miliknya. |
| `pengelola` | Approve atau reject peminjaman, melihat semua peminjaman, melihat log status setiap peminjaman. |
| `admin` | Manage data ruang (add, modify, disable) dan mengubah role user. Akun admin pertama dibuat dari `TEST_ADMIN_*` di `.env`. |

## Fitur

- Registrasi dan login dengan JWT.
- Manajemen ruang oleh admin. Penghapusan bersifat soft delete.
- Cek ketersediaan ruang.
- Pencegahan bentrok jadwal di level database, sehingga aman terhadap request bersamaan.
- Log setiap perubahan status.
- Riwayat peminjaman.
- Asynchronous notification per perubahan status.
- Dokumentasi OpenAPI dengan Swagger UI.

## Tech Stack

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

## Project Structure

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
http/              File REST Client test
```

## Desain Database

Schema PostgreSQL ada di `migrations/`. Migration hanya di-execute oleh `scripts/migrate.ps1`; container tidak lagi menjalankan file migration secara otomatis saat volume dibuat.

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

Notifikasi disimpan di MongoDB collection `notifications` dengan index unik `(booking_id, status)` sebagai pengaman duplikat dan index `(user_id, created_at desc)` untuk daftar per pengguna.

## Daftar Endpoint

Semua endpoint di-prefix dengan `/api/v1`. Endpoint selain `/health`, `/auth/register`, `/auth/login`, dan `/auth/refresh` membutuhkan header `Authorization: Bearer <access_token>`.

| Method | Path | Akses |
|---|---|---|---|
| GET | `/health` | publik |
| POST | `/auth/register` | publik |
| POST | `/auth/login` | publik |
| POST | `/auth/refresh` | publik (memakai refresh token) |
| POST | `/auth/logout` | semua peran |
| GET | `/auth/me` | semua peran |
| PATCH | `/users/:id/role` | admin |
| GET | `/rooms` | semua peran |
| GET | `/rooms/:id` | semua peran |
| POST | `/rooms` | admin |
| PUT | `/rooms/:id` | admin |
| DELETE | `/rooms/:id` | admin |
| GET | `/rooms/:id/availability?date=YYYY-MM-DD` | semua peran |
| POST | `/bookings` | peminjam |
| PATCH | `/bookings/:id/cancel` | peminjam pemilik |
| PATCH | `/bookings/:id/approve` | pengelola |
| PATCH | `/bookings/:id/reject` | pengelola |
| GET | `/bookings/:id/logs` | pemilik atau pengelola |
| GET | `/bookings/mine?status=` | peminjam |
| GET | `/bookings?status=&room_id=` | pengelola |
| GET | `/notifications?is_read=` | semua peran |
| GET | `/notifications/unread-count` | semua peran |
| PATCH | `/notifications/:id/read` | semua peran |
| PATCH | `/notifications/read-all` | semua peran |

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

Untuk endpoint yang membutuhkan authentication, klik **Authorize** lalu isi access token dari response login.

File hasil generate ada di `apidocs/` (`docs.go`, `swagger.json`, `swagger.yaml`) dan ikut di-commit. Jangan mengeditnya manual; ubah anotasi pada method service atau `swagger_info.go`, lalu generate ulang:

```bash
go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g swagger_info.go -o apidocs --outputTypes go,json,yaml
```

Kecocokan route dengan dokumentasi diperiksa oleh test:

```bash
go test -run TestSwaggerCoversEveryRoute ./...
```

## Cara Menjalankan

Prerequisites: Go 1.26, Docker, dan PowerShell (`pwsh` di Linux/macOS) untuk `scripts/migrate.ps1`. API memeriksa koneksi PostgreSQL dan MongoDB saat start; Redis dipakai untuk queu, jadi ketiga container harus aktif sebelum API dan worker di-run.

1. Siapkan file environment.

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

   Di Linux/macOS: `pwsh ./scripts/migrate.ps1`. Skrip ini tidak pernah men-drop data. Pada database lama yang dibuat oleh mount `initdb`, skrip memverifikasi struktur `001` lalu mencatatnya sebagai baseline sebelum menerapkan `002`.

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

### Health Check, Log, dan Stop Command

- Status container: `docker compose ps`.
- Status satu container: `docker inspect --format "{{.State.Health.Status}}" ruangku-postgres` (atau `ruangku-redis`, `ruangku-mongo`).
- Log container: `docker compose logs -f --tail 100 postgres` (atau `redis`, `mongo`).
- Log API dan worker tampil di terminal masing-masing.
- Berhenti tanpa menghapus data: `Ctrl+C` di terminal API dan worker, lalu `docker compose stop` (container tetap ada) atau `docker compose down` (container dan network dihapus, **volume tetap**).
- Jangan memakai `docker compose down -v` atau `docker volume rm` sebagai prosedur setup/update karena keduanya menghapus volume.

### Environment Variables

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

File `http/auth.http` memakai `admin@ruangku.local` / `admin12345`. Samakan nilai di `.env` dengan file itu atau ubah variabel di file tersebut. Ganti password bila aplikasi dipakai di luar lingkungan belajar.

## Panduan Testing

### Uji manual dengan REST Client

Buka file di folder `http/` dengan ekstensi [REST Client](https://marketplace.visualstudio.com/items?itemName=humao.rest-client) di VS Code, lalu jalankan request satu per satu. Urutan yang disarankan:

1. `auth.http` — registrasi, login, refresh, logout.
2. `rooms.http` — manajemen ruang dan ketersediaan.
3. `bookings.http` — siklus peminjaman; setiap perubahan status membuat tugas notifikasi.
4. `history.http` — riwayat peminjaman.
5. `notifications.http` — daftar, jumlah belum dibaca, tandai dibaca. Jalankan setelah `bookings.http` dengan worker aktif; bila daftar masih kosong, ulangi request beberapa saat kemudian.

### Unit Test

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

Isi blok `TEST_*` di `.env`. Lalu jalankan API test dan worker test di dua terminal:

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

1. Task yang gagal masuk ke Redis saat enqueue tidak dapat di-recover oleh retry Asynq karena task tersebut tidak pernah dibuat.
2. Crash pada API antara commit PostgreSQL dan enqueue menghilangkan notifikasi untuk perubahan itu.
3. Redis memakai AOF `everysec`, sehingga crash Redis dapat menghilangkan tugas yang diterima sekitar satu detik terakhir.
4. Peminjaman tetap menjadi source of truth; notifikasi yang hilang tidak memengaruhi data peminjaman.
5. Task yang kehabisan retry diarsipkan oleh Asynq; belum ada UI atau prosedur pemulihan otomatis.
6. Urutan notifikasi untuk dua perubahan status yang berdekatan mengikuti `occurred_at` dari API, bukan urutan commit database.
7. Access token tetap berlaku sampai `exp` setelah logout (paling lama 15 menit).
8. Dua request refresh paralel dengan token yang sama dianggap pemakaian ulang dan mencabut seluruh keluarga token.
9. Masa berlaku refresh token bergulir setiap rotasi; belum ada batas umur absolut untuk satu keluarga token.
10. Redis dan MongoDB lokal berjalan tanpa autentikasi dan hanya terikat ke `127.0.0.1`. Hanya untuk pengembangan.

## Anggota Tim

| Member | Role | Responsibility |
|---|---|---|
| ar-elfahmi | Git Master | Setup repo, fondasi dan kontrak, Compose, healthcheck, environment, `scripts/migrate.ps1`, wiring route, worker, dan Swagger, review serta merge |
| habib anwash | Developer | Life-cycle peminjaman, log status, producer/worker notifikasi, integration test, typed configuration |
| adil ambagi | Developer | Management ruang dan ketersediaan, API notifikasi, Swagger annotation, README |
| ahmad irsyad | Developer | Authentication, user, history peminjaman, refresh token dan logout |
