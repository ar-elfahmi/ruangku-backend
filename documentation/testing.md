# Laporan Pengujian Phase 2 — C

Laporan ini berisi bukti pengujian untuk tugas C6 (notifikasi, Swagger, dan README). Dasar pengerjaan adalah commit C5 `45b5914` pada branch `update/readme`.

## Lingkungan

| Item | Nilai |
|---|---|
| Tanggal | 2026-12-01 |
| Go | `go1.26.5 windows/amd64` |
| PostgreSQL | `postgres:16.16-alpine`, database `ruangku_test` |
| Redis | `redis:7.4.12-alpine`, logical DB `15` |
| MongoDB | `mongo:7.0.48`, database `ruangku_test` |
| API test | `http://127.0.0.1:8081` dengan `APP_ENV=test` |
| Migrasi | `.\scripts\migrate.ps1 -Database ruangku_test` → `ruangku_test is up to date` |

Catatan lingkungan: port host `5432` di mesin pengujian dipakai oleh PostgreSQL native, sehingga container PostgreSQL dijalankan pada `127.0.0.1:55432` hanya untuk sesi ini. Nilai tersebut tidak mengubah konfigurasi repositori; di mesin lain gunakan port yang tersedia dan sesuaikan `TEST_DB_URL`.

Persiapan sebelum test:

```powershell
docker compose up -d
docker exec ruangku-postgres psql -U ruangku -d postgres -c "CREATE DATABASE ruangku_test"
.\scripts\migrate.ps1 -Database ruangku_test
```

API test dijalankan dari binary hasil `go build`, dengan environment `APP_ENV=test`, `TEST_API_URL=http://127.0.0.1:8081`, `TEST_DB_URL=.../ruangku_test`, `TEST_REDIS_DB=15`, `TEST_MONGO_DB=ruangku_test`, dan `TEST_ADMIN_*` dari `.env`. Log start menunjukkan:

```
konfigurasi: mode=test port=8081
```

## C-I: repository notifikasi

Test C-I hanya membutuhkan MongoDB test (tidak membutuhkan API atau worker).

Perintah:

```powershell
go test -tags integration ./app/repository -run 'TestInsertNotification|TestFindByUser|TestUpdateRead|TestUpdateAllRead' -count=1 -v
```

| ID | Test | Hasil |
|---|---|---|
| C-I1 | `TestInsertNotificationDuplicateAndIndexIdempotent` | PASS (0.04s) |
| C-I2 | `TestInsertNotificationConnectionFailureNotDuplicate` | PASS (0.01s) |
| C-I3 | `TestFindByUser` | PASS (0.16s) |
| C-I4 | `TestUpdateRead` | PASS (0.01s) |
| C-I5 | `TestUpdateAllReadAndCountUnread` | PASS (0.03s) |

Hasil paket: `ok ruangku-backend/app/repository 1.890s`.

## C-A: API notifikasi

API test harus berjalan di `TEST_API_URL` saat perintah ini dijalankan. Worker tidak diperlukan karena dokumen disisipkan langsung ke MongoDB test.

Perintah:

```powershell
go test -tags integration ./app/service -run 'TestCA' -count=1 -v
```

| ID | Test | Hasil |
|---|---|---|
| C-A1 | `TestCA1_ListOnlyOwnNotifications` | PASS (0.44s) |
| C-A2 | `TestCA2_UnreadFilter` | PASS (0.25s) |
| C-A3 | `TestCA3_UnreadCount` | PASS (0.37s) |
| C-A4 | `TestCA4_MarkRead` | PASS (0.40s) |
| C-A5 | `TestCA5_MarkAllRead` | PASS (0.41s) |
| C-A6 | `TestCA6_AccessControl` | PASS (0.59s) |

Hasil paket: `ok ruangku-backend/app/service 5.091s`.

## C-S1: cakupan Swagger

Perintah:

```powershell
go test . -run TestSwaggerCoversEveryRoute -count=1 -v
```

Hasil:

```
=== RUN   TestSwaggerCoversEveryRoute
--- PASS: TestSwaggerCoversEveryRoute (0.02s)
PASS
ok  	ruangku-backend	5.380s
```

Isi `apidocs/swagger.json`: **24 operasi** pada **20 path**, sesuai seluruh route API yang terdaftar. Swagger UI tersedia di `http://localhost:8080/api/v1/swagger/index.html` saat API berjalan.

## C-S2: hasil generate tidak berubah

Perintah:

```powershell
go run github.com/swaggo/swag/cmd/swag@v1.16.6 init -g swagger_info.go -o apidocs --outputTypes go,json,yaml
git status --porcelain apidocs
```

Hasil: perintah generate berhasil dan `git status --porcelain apidocs` kosong. Tidak ada diff pada `apidocs/docs.go`, `apidocs/swagger.json`, maupun `apidocs/swagger.yaml`.

## C-D1: kesesuaian README dengan bagian 8

| Perintah/ketentuan bagian 8 | Lokasi di README |
|---|---|
| `git switch main`, `git pull` | Cara Menjalankan, sebelum langkah 1 |
| `docker compose pull`, `docker compose up -d` | Cara Menjalankan langkah 2 |
| `docker compose ps`, `docker inspect`, cek per layanan | Kesehatan, log, dan berhenti |
| `docker compose logs -f --tail 100` | Kesehatan, log, dan berhenti |
| `Ctrl+C`, `docker compose stop`, `docker compose down`, larangan `down -v` | Kesehatan, log, dan berhenti |
| `.\scripts\migrate.ps1` dan parameternya | Cara Menjalankan langkah 3 |
| `go mod download`, `go run .`, `go run ./cmd/worker` | Cara Menjalankan langkah 4 |
| `TEST_*`, `APP_ENV=test`, API test port 8081 | Variabel environment dan Integration test |
| Membuat `ruangku_test` dan migrasi database test | Integration test |
| `go test -tags integration ./... -count=1` | Integration test |

## Pemeriksaan umum

| Pemeriksaan | Hasil |
|---|---|
| `gofmt -l .` | kosong |
| `go build ./...` | berhasil |
| `go vet ./...` | berhasil |
| `go mod tidy -diff` | tidak ada diff |
| `go test ./...` | semua paket `ok` |

## Catatan untuk A8

- Perubahan C5 dan C6 berada pada branch `update/readme`.
- Sebelum mengikuti README, siapkan `.env` nyata: ganti placeholder `<...>`, isi `TEST_ADMIN_*`, dan gunakan `MONGO_URI` tanpa kredensial untuk Compose lokal.
- Jika port `5432` sudah dipakai PostgreSQL lain, jalankan container PostgreSQL pada port lain (misalnya `POSTGRES_PORT=55432`) dan sesuaikan `DB_URL`/`TEST_DB_URL`.
- Worker harus berjalan untuk notifikasi dari alur peminjaman. Test C-A tidak membutuhkan worker karena dokumen disisipkan langsung ke MongoDB test.
