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
│   ├── cmd/server/     titik masuk (main)
│   └── internal/       config, httpapi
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

Buka http://localhost:8000.

## Menjalankan untuk pengembangan

Butuh Go 1.27 atau lebih baru dan Node.js 24 atau lebih baru.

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

CI menjalankan pemeriksaan yang sama (ditambah `-race`) pada setiap push yang menyentuh `server/`, dan build client pada setiap push yang menyentuh `client/`.

## Status

Hari 1 dari 16: kerangka server dan client, Docker Compose, CI, dan rencana proyek sudah ada. Database dan data demo dikerjakan mulai hari 2. Rinciannya di [docs/plan.md](docs/plan.md), bagian Jadwal.

## Sumber data

- Prakiraan cuaca: [BMKG](https://data.bmkg.go.id/) (wajib dicantumkan sebagai sumber).
- Peta: © kontributor [OpenStreetMap](https://www.openstreetmap.org/copyright).

## Keamanan

- Jangan commit `.env` atau credential apa pun. Variabel baru dicatat di `.env.example` tanpa nilai rahasia.
- Data warga rentan disimpan seminimal mungkin dan hanya dengan persetujuan. Data demo seluruhnya rekaan.
