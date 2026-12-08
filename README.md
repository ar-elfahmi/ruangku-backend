# RuangKu Backend

RuangKu adalah REST API untuk peminjaman ruangan kampus. Mahasiswa atau dosen mengajukan peminjaman ruang pada rentang waktu tertentu, lalu pengelola menyetujui atau menolaknya. Sistem menjamin dua peminjaman aktif tidak pernah bentrok pada ruang dan waktu yang sama.

Notifikasi dibuat secara asinkron: API menulis tugas ke Redis, lalu worker terpisah menyimpannya ke MongoDB. Sesi pengguna dijaga dengan access token berumur pendek serta refresh token sekali pakai yang dirotasi dan dapat dicabut saat logout.

Proyek ini dikembangkan oleh **Kelompok 3 (Kelas TI-C2)**, D4 Teknik Informatika, Fakultas Vokasi, Universitas Airlangga (2026) untuk mata kuliah Pemrograman Backend Lanjut.

## Peran

| Peran | Hak akses |
|---|---|
| `peminjam` | Mendaftar sendiri. Melihat ruang dan jadwal ketersediaan, mengajukan peminjaman, membatalkan peminjaman miliknya, serta melihat riwayat dan notifikasi miliknya. |
| `pengelola` | Menyetujui atau menolak peminjaman, melihat semua peminjaman dengan filter, dan melihat log status peminjaman. |
| `admin` | Mengelola data ruang (tambah, ubah, nonaktifkan) dan mengubah peran pengguna. Akun admin pertama dibuat dari `TEST_ADMIN_*` di `.env`. |

Akun yang baru mendaftar selalu berperan `peminjam`, dan peran tersebut hanya dapat diubah oleh `admin` melalui `PATCH /api/v1/users/:id/role`.

## Fitur

- Registrasi, login, refresh token dengan deteksi pemakaian ulang (*reuse detection*), logout, dan manajemen role pengguna.
- Manajemen ruang oleh admin dengan penghapusan *soft delete* (`is_active = false`) agar riwayat tetap terbaca.
- Pengecekan ketersediaan ruang per tanggal (`GET /rooms/:id/availability`).
- Siklus peminjaman (`pending` -> `approved`, `rejected`, atau `cancelled`) beserta log setiap perubahan status dan pelakunya dalam satu transaksi database.
- Pencegahan bentrok jadwal di level database (`EXCLUDE USING gist`), sehingga aman terhadap request bersamaan.
- Riwayat peminjaman milik sendiri dan daftar seluruh peminjaman untuk pengelola dengan filter `status` dan `room_id`.
- Notifikasi asinkron per perubahan status melalui antrean Redis/Asynq, disimpan di MongoDB dan idempoten terhadap tugas berulang.
- Format response seragam (`success`, `message`, `data`/`errors`) berbahasa Indonesia serta endpoint `/health`.
- Dokumentasi OpenAPI (Swagger UI) yang dihasilkan dari anotasi kode dan diverifikasi oleh unit test.

> **Di luar ruang lingkup:** antrean peminjam berdasarkan urutan datang (*waitlist*), cache ketersediaan, *rate limiter*, pola *outbox* untuk pemulihan notifikasi yang hilang saat enqueue, *denylist* access token, pagination daftar, dan antarmuka pengguna (UI).

## Teknologi

| Komponen | Pilihan | Kegunaan |
|---|---|---|
| Bahasa | Go 1.26 | Kompilasi cepat, konkurensi bawaan, dan satu codebase untuk API serta worker. |
| Web framework | Fiber v2 | Routing ringan dan cepat dengan penanganan error terpusat. |
| Validasi | go-playground/validator v10 | Validasi struct request beserta pesan error per field. |
| Database utama | PostgreSQL 16 (driver `pgx/v5`) | Transaksi ACID dan *exclusion constraint* untuk mencegah jadwal bentrok. |
| Antrean tugas | Redis 7.4 + Asynq | Antrean tugas asinkron dengan retry, backoff, dan persistensi AOF. |
| Penyimpanan notifikasi | MongoDB 7.0 (`mongo-driver/v2`) | Penyimpanan dokumen notifikasi dengan index unik anti-duplikat. |
| Autentikasi | JWT HS256 & bcrypt | Access token stateless dan hashing password. |
| Dokumentasi API | `swag` v1.16.6 + `gofiber/swagger` | Generate dokumen OpenAPI langsung dari anotasi kode. |
| Zona waktu | `Asia/Jakarta` (+07:00) | Seluruh waktu masuk dan keluar API memakai zona waktu kampus. |
| Infrastruktur lokal | Docker Compose | Orkestrasi PostgreSQL, Redis, dan MongoDB dengan *healthcheck* dan volume persisten. |

## Arsitektur Sistem & Alur Utama

Sistem dijalankan sebagai dua proses terpisah — **API** (`main.go`) dan **Worker Notifikasi** (`cmd/worker/main.go`) — sehingga kegagalan atau jeda pembuatan notifikasi tidak menghambat maupun menggagalkan data peminjaman.

```mermaid
flowchart LR
    Client -->|HTTP REST| API
    API -->|Transaksi + Exclusion Constraint| PostgreSQL[(PostgreSQL)]
    API -->|Enqueue setelah commit| Redis[(Redis / Asynq)]
    Redis -->|Consume + Retry Backoff| Worker[Worker Notifikasi]
    Worker -->|Idempotent Insert| MongoDB[(MongoDB)]
    API -->|Baca & Tandai Dibaca| MongoDB
```

Mekanisme kunci pada sistem:

1. **Pencegahan bentrok & konsistensi status:** PostgreSQL menolak jadwal bentrok secara atomik via constraint `EXCLUDE USING gist` pada `(room_id, tstzrange(start_time, end_time, '[)'))`. Perubahan status memakai *conditional update* (memastikan status belum berubah sejak dibaca) dan menulis `booking_logs` dalam satu transaksi.
2. **Notifikasi asinkron & idempoten:** Tugas dikirim setelah transaksi PostgreSQL commit dengan ID `booking-{id}-{status}`. MongoDB memiliki index unik `(booking_id, status)` sehingga pengiriman ulang tidak membuat duplikat. Worker mengulang hingga 5 kali dengan backoff jika MongoDB belum siap, atau langsung `SkipRetry` jika payload rusak/status tidak dikenal.
3. **Autentikasi & rotasi refresh token:** Access token berlaku singkat (15 menit) dan refresh token (7 hari) bersifat sekali pakai dalam satu keluarga token (`refresh_families`). Pemakaian ulang token yang sudah dipakai mencabut seluruh keluarga token; saat refresh, role dan email selalu diambil ulang dari database.

## Struktur Proyek

Arsitekturnya memakai pendekatan *Clean Architecture* tanpa lapisan controller/handler terpisah: method pada `app/service` menerima `*fiber.Ctx` dan langsung didaftarkan sebagai endpoint.

```
main.go                       wiring dependency dan menjalankan server API
cmd/worker/                   entry point worker notifikasi Asynq
route/                        daftar route dan middleware per route (/api/v1)
middleware/                   RequireAuth (JWT) dan RequireRole
helper/                       response envelope, AppError, validator, JWT, password
config/                       konfigurasi typed dari environment dan setup Fiber
database/                     koneksi PostgreSQL dan MongoDB
migrations/                   skema database (001_init.sql, 002_refresh_tokens.sql)
queue/                        producer, worker, dan kontrak tugas Asynq
app/model/                    struct request, response, dan entitas domain
app/repository/               akses data PostgreSQL dan MongoDB + TxManager
app/service/                  aturan bisnis dan endpoint HTTP
apidocs/                      hasil generate Swagger (jangan diedit manual)
swagger_info.go               metadata utama Swagger
swagger_coverage_test.go      test sinkronisasi route dan dokumen Swagger
testutil/                     guard environment dan helper integration test
scripts/                      migrate.ps1
http/                         berkas uji manual REST Client (.http)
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

- `bookings` memakai constraint `EXCLUDE USING gist` pada `room_id` dan rentang waktu `[start_time, end_time)`. Hanya peminjaman `pending` dan `approved` yang memblokir ruang. Peminjaman 10.00–12.00 dan 12.00–14.00 tidak bentrok.
- `start_time` harus lebih kecil dari `end_time`.
- Foreign key `bookings` memakai `ON DELETE RESTRICT`. Log ikut terhapus bila peminjamannya dihapus (`ON DELETE CASCADE`).
- Database hanya menyimpan `jti` dan metadata refresh token, bukan nilai tokennya. Token yang sudah dipakai tidak dapat dipakai ulang; pemakaian ulang mencabut seluruh keluarga token.

Notifikasi disimpan di koleksi MongoDB `notifications` (`id`, `user_id`, `booking_id`, `status`, `title`, `message`, `is_read`, `created_at`, `read_at`) dengan index unik `(booking_id, status)` sebagai pengaman duplikat dan index `(user_id, created_at desc)` untuk daftar per pengguna.

### Status peminjaman

| Perubahan | Dilakukan oleh |
|---|---|
| `pending` ke `approved` | pengelola |
| `pending` ke `rejected` | pengelola |
| `pending` ke `cancelled` | peminjam pemilik |
| `approved` ke `cancelled` | peminjam pemilik |

Perubahan lain ditolak dengan `409`. Setiap perubahan yang berhasil menghasilkan satu tugas notifikasi.

## Daftar Endpoint

Semua endpoint berada di bawah `/api/v1`. Endpoint selain `/health`, `/auth/register`, `/auth/login`, dan `/auth/refresh` membutuhkan header `Authorization: Bearer <access_token>`.

| Method | Path | Akses | Fungsi |
|---|---|---|---|
| GET | `/health` | publik | Cek kesehatan service dan koneksi database |
| POST | `/auth/register` | publik | Registrasi pengguna baru (role `peminjam`) |
| POST | `/auth/login` | publik | Login dan mendapatkan pasangan token |
| POST | `/auth/refresh` | publik (memakai refresh token) | Rotasi refresh token dan access token baru |
| POST | `/auth/logout` | semua peran | Mencabut keluarga refresh token sesi aktif |
| GET | `/auth/me` | semua peran | Profil pengguna yang sedang login |
| PATCH | `/users/:id/role` | admin | Mengubah role pengguna |
| GET | `/rooms` | semua peran | Daftar ruang aktif |
| GET | `/rooms/:id` | semua peran | Detail ruang |
| POST | `/rooms` | admin | Menambah ruang baru |
| PUT | `/rooms/:id` | admin | Mengubah data ruang |
| DELETE | `/rooms/:id` | admin | Menonaktifkan ruang (*soft delete*) |
| GET | `/rooms/:id/availability?date=YYYY-MM-DD` | semua peran | Cek jadwal terpesan ruang pada tanggal tertentu |
| POST | `/bookings` | peminjam | Mengajukan peminjaman ruang |
| PATCH | `/bookings/:id/cancel` | peminjam pemilik | Membatalkan peminjaman milik sendiri |
| PATCH | `/bookings/:id/approve` | pengelola | Menyetujui peminjaman `pending` |
| PATCH | `/bookings/:id/reject` | pengelola | Menolak peminjaman `pending` |
| GET | `/bookings/:id/logs` | pemilik atau pengelola | Melihat riwayat log perubahan status |
| GET | `/bookings/mine?status=` | peminjam | Riwayat peminjaman milik sendiri |
| GET | `/bookings?status=&room_id=` | pengelola | Daftar seluruh peminjaman dengan filter |
| GET | `/notifications?is_read=` | semua peran | Daftar notifikasi milik pengguna |
| GET | `/notifications/unread-count` | semua peran | Jumlah notifikasi belum dibaca |
| PATCH | `/notifications/:id/read` | semua peran | Menandai satu notifikasi sudah dibaca |
| PATCH | `/notifications/read-all` | semua peran | Menandai semua notifikasi sudah dibaca |

Swagger UI tersedia di `/api/v1/swagger/index.html` dan tidak dihitung sebagai endpoint API.

### Format respons & konvensi status HTTP

Seluruh respons (kecuali `204`) memakai envelope seragam `{ "success", "message", "data" | "errors" }`:

```json
{ "success": true, "message": "ruang berhasil dibuat", "data": { "id": 1, "code": "LAB-01" } }
```

```json
{ "success": false, "message": "data tidak valid", "errors": { "capacity": "wajib diisi" } }
```

Response login dan refresh mengembalikan pasangan access token dan refresh token:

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

| Status | Penggunaan |
|---|---|
| `200` / `201` | Permintaan berhasil / resource baru berhasil dibuat (`201` menyertakan header `Location`). |
| `204` | Berhasil tanpa response body (misalnya `/auth/logout` dan `DELETE /rooms/:id`). |
| `400` | Body JSON, parameter path/query, atau aturan input tidak memenuhi syarat. |
| `422` | Kegagalan validasi struct beserta rincian error per field pada `errors`. |
| `401` | Kredensial login salah, token tidak ada, kedaluwarsa, atau refresh token ditolak. |
| `403` | Peran atau kepemilikan resource tidak diizinkan. |
| `404` | Resource tidak ditemukan (termasuk notifikasi milik pengguna lain agar tidak bocor). |
| `409` | Duplikat kode/email, jadwal bentrok, atau transisi status tidak diizinkan. |
| `500` / `503` | Kesalahan internal (detail hanya masuk log) / database tidak dapat dihubungi pada `/health`. |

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

### Kesehatan, log, dan berhenti

- Status container: `docker compose ps`.
- Status satu container: `docker inspect --format "{{.State.Health.Status}}" ruangku-postgres` (atau `ruangku-redis`, `ruangku-mongo`).
- Log container: `docker compose logs -f --tail 100 postgres` (atau `redis`, `mongo`).
- Log API dan worker tampil di terminal masing-masing.
- Berhenti tanpa menghapus data: `Ctrl+C` di terminal API dan worker, lalu `docker compose stop` (container tetap ada) atau `docker compose down` (container dan network dihapus, **volume tetap**).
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

## Pengembangan Selanjutnya

- Menambahkan pola *outbox* atau proses rekonsiliasi agar notifikasi yang gagal enqueue dapat dipulihkan.
- Menambahkan batas umur absolut untuk keluarga refresh token serta *denylist* access token saat logout.
- Menambahkan pagination pada daftar peminjaman dan daftar notifikasi.
- Mengaktifkan autentikasi pada Redis dan MongoDB untuk lingkungan produksi.
- Menyediakan prosedur atau antarmuka untuk meninjau ulang tugas notifikasi yang diarsipkan Asynq.

## Anggota Tim

**Kelompok 3 — Kelas TI-C2** (D4 Teknik Informatika, Universitas Airlangga)

| Anggota | Peran | Tanggung jawab |
|---|---|---|
| Alfian Rasyid El Fahmi (`ar-elfahmi`) | Git Master (Member A) | Pengaturan repositori, fondasi dan kontrak, Docker Compose, healthcheck, environment, `scripts/migrate.ps1`, penyambungan route, worker, dan Swagger, serta review dan merge. |
| Habib Anwash | Developer (Member B) | Siklus hidup peminjaman, log status, producer dan worker notifikasi, integration test, dan konfigurasi typed. |
| Abdurrahman Adil Ambagi | Developer (Member C) | Manajemen ruang dan ketersediaan, API notifikasi, anotasi Swagger, dan README. |
| Ahmad Irsyad | Developer (Member D) | Autentikasi, pengguna, riwayat peminjaman, refresh token, dan logout. |
