# TakTertinggal

[![Server CI](https://github.com/ardiherdiana/taktertinggal/actions/workflows/server-ci.yml/badge.svg)](https://github.com/ardiherdiana/taktertinggal/actions/workflows/server-ci.yml)
[![Client CI](https://github.com/ardiherdiana/taktertinggal/actions/workflows/client-ci.yml/badge.svg)](https://github.com/ardiherdiana/taktertinggal/actions/workflows/client-ci.yml)

**Siaga di rumah, tak ada warga yang tertinggal.**

Aplikasi web (PWA) siaga bencana tingkat kelurahan. TakTertinggal membaca prakiraan cuaca BMKG, menghitung level siaga (Normal, Waspada, Siaga, Awas) untuk tiap wilayah, lalu memberi setiap keluarga daftar tugas yang jelas. Saat level naik, RT dan relawan mendapat daftar warga rentan yang perlu dijemput lebih dulu.

Dibuat untuk lomba inovasi web bertema SDGs, terutama **SDG 11.5** (mengurangi dampak bencana) dan **SDG 13.1** (ketahanan terhadap bencana iklim). Lokasi demo: Kelurahan Kampung Melayu, Jakarta Timur. Proyek perorangan oleh Ardi Herdiana.

> **Prototype dengan data contoh, bukan sistem peringatan dini resmi.** Peringatan resmi tetap dari BMKG dan BPBD. Data warga di demo adalah data rekaan.

## Dokumen

| Dokumen | Isi |
|---|---|
| [docs/plan.md](docs/plan.md) | Rencana proyek: masalah, cakupan, aturan level, jadwal 16 hari (16–31 Des 2026), risiko, pengujian |
| [docs/jadwal-implementasi.jpg](docs/jadwal-implementasi.jpg) | Gantt chart harian beserta pesan commit tiap tahap |
| [.github/CONTRIBUTING.md](.github/CONTRIBUTING.md) | Alur kerja dan pesan commit |

## Fitur utama

- **Siaga**: level siaga per kelurahan dari data BMKG, daftar tugas keluarga, dan checklist tas siaga.
- **Jemput**: daftar warga rentan berurutan menurut prioritas. Identitasnya hanya terbuka bagi relawan saat level Siaga atau Awas, dan setiap akses dicatat.
- **Tetap jalan tanpa sinyal**: aplikasi dan data penting disimpan di HP.
- **Mudah diakses**: teks besar, suara, getar, dan kontras tinggi.

## Arsitektur singkat

```
HP / browser ──► domain (HTTPS) ──► Nginx di VPS
                                     ├─ /      client React (berkas statis, PWA)
                                     └─ /api   server Go + chi ──► PostgreSQL + PostGIS
                                                    └─ ambil prakiraan tiap 3 jam ◄── API BMKG
```

Satu domain untuk semuanya, jadi tidak ada CORS di production.

## Struktur repo

```
taktertinggal/
├── server/         REST API Go + chi
│   ├── cmd/server/     titik masuk server
│   ├── cmd/seed/       pengisi data demo Kampung Melayu
│   └── internal/       config, db (koneksi + migrasi), seed, httpapi, password
├── client/         aplikasi warga, RT, relawan, dan admin (React + Vite)
├── docs/           rencana proyek dan jadwal
├── .github/        CI dan panduan kontribusi
├── docker-compose.yml  menjalankan db, server, dan client sekaligus
├── .env.example        contoh pengaturan (tanpa rahasia)
├── README.md
└── .editorconfig, .gitattributes, .gitignore   (harus di root agar terbaca alat)
```

## Menjalankan dengan Docker

```bash
cp .env.example .env      # Windows (cmd): copy .env.example .env
docker compose up --build
```

Buka http://localhost:8000. Server menjalankan migrasi skema sendiri saat start. Untuk mengisi data demo Kampung Melayu:

```bash
docker compose run --rm --entrypoint /seed server
```

## Menjalankan untuk pengembangan

Butuh Go 1.27 atau lebih baru, Node.js 24 atau lebih baru, dan PostgreSQL 17 atau lebih baru dengan PostGIS 3.5 atau lebih baru.

### Database lokal

Server membaca `DATABASE_URL` dari environment (bukan dari `.env`). Bila kosong, server tetap jalan tanpa database dan `/api/health` melaporkan `"database": "disabled"`.

Cara cepat tanpa Docker dan tanpa menyentuh PostgreSQL yang sudah terpasang: buat cluster terpisah di folder sendiri, hanya menerima koneksi dari localhost.

```bash
initdb -D ~/dev/pgdata-taktertinggal -U taktertinggal -A trust -E UTF8 --locale=C
pg_ctl -D ~/dev/pgdata-taktertinggal -o "-p 5434 -c listen_addresses=localhost" -l ~/dev/pgdata-taktertinggal.log start
createdb -h localhost -p 5434 -U taktertinggal taktertinggal
createdb -h localhost -p 5434 -U taktertinggal taktertinggal_test

export DATABASE_URL="postgres://taktertinggal@localhost:5434/taktertinggal?sslmode=disable"
```

Di PowerShell: `$env:DATABASE_URL = "postgres://..."`. Pengguna database harus boleh `CREATE EXTENSION postgis` (superuser), atau ekstensinya sudah dipasang lebih dulu oleh admin database.

### Migrasi dan data demo

Migrasi ada di `server/internal/db/migrations` (format [goose](https://github.com/pressly/goose), arah up dan down dalam satu berkas) dan ikut ter-embed di binary. Server menerapkan migrasi yang belum jalan setiap kali start bila `DATABASE_URL` terisi.

```bash
cd server
go run ./cmd/seed          # migrasi lalu isi data demo (dilewati bila sudah ada)
go run ./cmd/seed -reset   # kosongkan semua data lalu isi ulang (ditolak bila APP_ENV=production)
```

Data demo berisi Kelurahan Kampung Melayu (`adm4` 31.75.03.1001) dengan 3 RW dan 7 RT, 4 titik kumpul dengan koordinat dari OpenStreetMap, 5 rumah tangga beserta checklist tas siaga, dan akun contoh untuk setiap peran. Semua orang dan nomor HP **rekaan**: nomor berawalan +62 800 bukan nomor seluler. Tingkat rawan per RT juga contoh, bukan data resmi.

Semua akun demo memakai kata sandi **`demo1234`** (khusus demo, jangan dipakai untuk akun sungguhan).

| Peran | Nama | Nomor HP |
|---|---|---|
| Admin | Admin Kelurahan (Demo) | +6280000000001 |
| RT | Ketua RT 001/RW 01 (Demo) | +6280000000002 |
| RT | Ketua RT 001/RW 02 (Demo) | +6280000000003 |
| Relawan | Relawan Andi / Rina / Yusuf (Demo) | +6280000000004 s.d. +6280000000006 |
| Warga | Pak Budi (Demo) | +6280000000010 |
| Warga rentan | Bu Wati, Mbah Sutinah, Pak Darto, Mbah Karto, Bu Ningsih (Demo) | +6280000000011 s.d. +6280000000015 |
| Keluarga | Dewi, anak Mbah Sutinah (Demo) | +6280000000020 |

### Server dan client

```bash
# Terminal 1: server
cd server
go run ./cmd/server

# Terminal 2: client
cd client
npm install
npm run dev
```

Buka http://localhost:5173. Panggilan ke `/api` diteruskan ke server di port 8080 lewat proxy Vite. Cek server dengan `GET /api/health`.

### Tes dan pemeriksaan

```bash
cd server
gofmt -l .           # tidak boleh mencetak apa pun
go vet ./...
go test ./...
```

Tes integrasi database (migrasi up/down/up, constraint, dan seed) hanya berjalan bila `TEST_DATABASE_URL` diisi, misalnya `postgres://taktertinggal@localhost:5434/taktertinggal_test?sslmode=disable`. Tiap paket tes membuat database sementara sendiri lalu menghapusnya, jadi penggunanya harus boleh `CREATE DATABASE`.

CI menjalankan pemeriksaan yang sama (ditambah `-race`) dengan service PostGIS pada setiap push yang menyentuh `server/`, dan build client pada setiap push yang menyentuh `client/`.

## Status

Hari 2 dari 16: skema database (PostgreSQL + PostGIS) dengan migrasi up/down, data demo Kampung Melayu, dan tes integrasinya di CI. Berikutnya hari 3: pengambil data prakiraan BMKG. Rinciannya di [docs/plan.md](docs/plan.md), bagian Jadwal.

## Sumber data

- Prakiraan cuaca: [BMKG](https://data.bmkg.go.id/) (wajib dicantumkan sebagai sumber).
- Peta: © kontributor [OpenStreetMap](https://www.openstreetmap.org/copyright).

## Keamanan

- Jangan commit `.env` atau credential apa pun. Variabel baru dicatat di `.env.example` tanpa nilai rahasia.
- Data warga rentan disimpan seminimal mungkin dan hanya dengan persetujuan. Data demo seluruhnya rekaan.
