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
│   └── internal/       config, db (koneksi + migrasi), seed, httpapi, password,
│                       bmkg (klien API), forecast (cache + penjadwal BMKG),
│                       alert (mesin aturan level siaga dan tugas keluarga),
│                       auth (akun, sesi, dan hak akses per peran)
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

Semua akun demo memakai kata sandi **`demo1234`**. Kata sandi ini sengaja ditulis terbuka supaya juri bisa mencoba setiap peran: semua akun dan datanya rekaan, jadi jangan dipakai untuk akun sungguhan.

| Peran | Nama | Nomor HP |
|---|---|---|
| Admin | Admin Kelurahan (Demo) | +6280000000001 |
| RT | Ketua RT 001/RW 01 (Demo) | +6280000000002 |
| RT | Ketua RT 001/RW 02 (Demo) | +6280000000003 |
| Relawan | Relawan Andi / Rina / Yusuf (Demo) | +6280000000004 s.d. +6280000000006 |
| Warga | Pak Budi (Demo) | +6280000000010 |
| Warga rentan | Bu Wati, Mbah Sutinah, Pak Darto, Mbah Karto, Bu Ningsih (Demo) | +6280000000011 s.d. +6280000000015 |
| Keluarga | Dewi, anak Mbah Sutinah (Demo) | +6280000000020 |

### Prakiraan BMKG

Server menarik prakiraan cuaca BMKG untuk setiap kelurahan di tabel `regions` (yang punya kode `adm4`): sekali saat start, lalu berkala. Hasilnya disimpan per slot 3 jam di tabel `forecast_slots`, dan status pengambilan (waktu sukses terakhir, galat terakhir) di `forecast_fetch_status`. Respons mentah diarsipkan di `bmkg_forecasts`.

- Bila BMKG gagal atau lambat, data lama tetap dipakai dan API menandainya `stale` beserta waktu sukses terakhir. Putaran berikutnya dimajukan menjadi 15 menit setelah gagal.
- Antar-kelurahan diberi jeda 2 detik supaya jauh di bawah batas laju BMKG. Klien memakai timeout 20 detik dan User-Agent generik.
- Slot lampau disimpan 7 hari, arsip respons mentah 30 hari.
- Penjadwal hanya jalan bila `DATABASE_URL` terisi, dan berhenti rapi saat server dimatikan.

| Variabel | Bawaan | Keterangan |
|---|---|---|
| `BMKG_FETCH_INTERVAL` | `3h` | Jarak antar-penarikan (format durasi Go: `3h`, `30m`). Minimal `10m`. Isi `0` untuk mematikan penjadwal, misalnya saat bekerja tanpa internet. |
| `BMKG_BASE_URL` | `https://api.bmkg.go.id/publik/prakiraan-cuaca` | Endpoint prakiraan. Bisa diarahkan ke server tiruan saat pengembangan. |

Baca hasilnya lewat `GET /api/regions/{id}/forecast`. `id` adalah id wilayah (kelurahan, RW, atau RT; RW dan RT memakai prakiraan kelurahan induknya). Contoh respons (dipangkas):

```json
{
  "region": {"id": 3, "kind": "rt", "name": "RT 001"},
  "kelurahan": {"id": 1, "kind": "kelurahan", "name": "Kampung Melayu", "adm4": "31.75.03.1001"},
  "source": "BMKG",
  "status": "fresh",
  "fetched_at": "2026-12-18T01:00:57Z",
  "last_attempt_at": "2026-12-18T01:00:57Z",
  "analysis_at": "2026-12-17T12:00:00Z",
  "next_24h": {"from": "2026-12-18T01:00:00Z", "to": "2026-12-19T01:00:00Z",
               "rainfall_mm": 1, "rain_estimated": true, "estimated_slots": 8, "total_rainfall_mm": 0,
               "slots": 8, "slots_with_rainfall": 0, "rainy_slots": 1, "thunderstorm": false, "complete": false},
  "slots": [
    {"time": "2026-12-18T04:00:00Z", "rainfall_mm": null, "rainfall_estimate_mm": 1, "weather_code": 61,
     "weather_desc": "Hujan Ringan", "weather_desc_en": "Light Rain", "temperature_c": 28, "humidity_pct": 83,
     "wind_speed_kmh": 3.6, "wind_from": "NW"}
  ]
}
```

`status` bernilai `fresh`, `stale` (pengambilan terakhir gagal atau data lebih tua dari 6 jam), atau `empty` (belum pernah berhasil). Semua waktu dalam UTC; tampilan mengubahnya ke WIB. `rainfall_mm` per slot bernilai `null` bila BMKG tidak mengirim curah hujan (`tp`). Per 18 Des 2026 respons BMKG tidak memuat field itu (dokumentasi resmi BMKG per 21 Des 2026 juga tidak lagi mencantumkannya), jadi `complete` bernilai `false` dan curah hujan diperkirakan dari kode cuaca: `rainfall_estimate_mm` per slot, lalu `next_24h.rainfall_mm` (tp bila ada, ditambah perkiraan) dengan `rain_estimated: true`. `total_rainfall_mm` tetap hanya menjumlahkan tp.

### Level siaga dan tugas keluarga

Paket `server/internal/alert` menghitung level dengan aturan tetap (bukan AI) dari [docs/plan.md](docs/plan.md) bagian C. Ambangnya rancangan tim, bukan peringatan resmi BMKG.

1. **Matriks** curah hujan 24 jam × tingkat rawan wilayah (`regions.risk_level`). Batas 20, 50, dan 100 mm ikut pita di atasnya; 150 mm masih "100–150" karena pita teratas tertulis "di atas 150 mm".
2. **Hujan petir** (kode 95, 96, 97, 99) membuat level paling rendah Waspada. Kode 17 (petir tanpa hujan) tidak dihitung.
3. **Tanah jenuh**: hujan 50 mm ke atas dua hari berturut-turut di wilayah `landslide_zone` menaikkan level satu tingkat. Hujan "hari sebelumnya" diambil dari slot lampau yang tersimpan di cache.
4. **Kenaikan manual** RT/BPBD atau mode simulasi (baris `alert_levels` dengan `source` `manual`/`simulation`) berlaku 24 jam untuk wilayah itu dan wilayah di bawahnya. Hanya bisa menaikkan, tidak pernah menurunkan hasil hitungan.

Perkiraan curah hujan bila `tp` kosong, per slot 3 jam:

| Kode BMKG | Cuaca | Perkiraan per slot | Sehari penuh (8 slot) |
|---|---|---|---|
| 0–45 (termasuk 17 petir tanpa hujan) | Cerah sampai kabut | 0 mm | 0 mm |
| 60, 61 | Hujan ringan | 1 mm | 8 mm (ringan, 5–20) |
| 63 | Hujan sedang | 5 mm | 40 mm (sedang, 20–50) |
| 65 | Hujan lebat | 10 mm | 80 mm (lebat, 50–100) |
| 95, 96, 97, 99 | Hujan petir | 10 mm | 80 mm |
| kode lain ≥ 60 | dibaca dari deskripsi, bawaan ringan | 1–10 mm | |

Dasarnya kategori intensitas BMKG di Surat Edaran Deputi Bidang Meteorologi SE.3/DM/XII/2024 (ringan 1–5 mm/jam, sedang 5–10, lebat 10–20). Hujan dalam satu slot jarang turun penuh 3 jam, jadi tiap slot dihitung satu jam hujan pada batas bawah intensitasnya; hasilnya, sehari penuh dengan kode yang sama jatuh di kategori harian BMKG yang sama. Hujan petir tidak punya ambang mm di surat edaran itu dan disamakan dengan hujan lebat karena biasanya deras dalam waktu singkat. Tabel kode cuaca: [bmkg.go.id/data/prakiraan-cuaca](https://www.bmkg.go.id/data/prakiraan-cuaca).

Baca hasilnya lewat `GET /api/regions/{id}/alert` (RT dan RW memakai tingkat rawannya sendiri dengan prakiraan kelurahan induknya). Contoh (dipangkas):

```json
{
  "region": {"id": 3, "kind": "rt", "name": "RT 001"},
  "risk_level": "high",
  "landslide_zone": true,
  "level": "waspada",
  "level_label": "Waspada",
  "computed_level": "waspada",
  "manual": null,
  "reasons": [
    {"code": "rainfall_matrix", "message": "Hujan 24 jam 22 mm (hujan sedang, sebagian atau seluruhnya perkiraan dari kode cuaca BMKG) di wilayah rawan tinggi: Waspada."},
    {"code": "thunderstorm", "message": "Ada prakiraan hujan petir, jadi level paling rendah Waspada."}
  ],
  "tasks": [{"key": "waspada_charge_devices", "text": "Isi daya HP dan powerbank"}],
  "next_24h": {"from": "2026-12-20T18:00:00Z", "rainfall_mm": 22, "rain_estimated": true, "thunderstorm": true,
               "previous_rainfall_mm": 3, "level": "waspada", "computed_level": "waspada", "matrix_level": "waspada"},
  "days": [{"date": "2026-12-21", "rainfall_mm": 22, "level": "waspada"}],
  "forecast_status": "fresh",
  "source": "BMKG",
  "disclaimer": "Level ini hasil aturan TakTertinggal dari prakiraan BMKG, bukan peringatan resmi. Ikuti arahan resmi BMKG dan BPBD."
}
```

`level` adalah level yang berlaku (sudah termasuk kenaikan manual), `computed_level` hasil aturan saja. `days` berisi perkiraan level per hari WIB tanpa kenaikan manual. Kode alasan: `rainfall_matrix`, `no_forecast`, `thunderstorm`, `landslide_saturation`, `manual_raise`. Key tugas stabil (misalnya `siaga_go_bag_by_door`) supaya status centang di HP tetap cocok.

### Akun dan hak akses

Semua pengguna, termasuk keluarga, wajib masuk dengan nomor HP dan kata sandi. Nomor HP boleh ditulis `0812...`, `62812...`, atau `+62812...` (spasi dan tanda hubung diabaikan) dan disimpan sebagai `+62...`; hanya nomor seluler Indonesia yang diterima. Kata sandi 8–72 karakter, di-hash dengan bcrypt cost 12.

| Endpoint | Siapa | Keterangan |
|---|---|---|
| `POST /api/auth/register` | publik | Warga (`role` `resident`, wajib `rt_id`) atau keluarga (`family`, `rt_id` opsional) mendaftar sendiri dan langsung mendapat sesi |
| `POST /api/auth/login` | publik | `{"phone": "080000000010", "password": "demo1234"}` → token sesi |
| `POST /api/auth/logout` | sudah masuk | Menghapus sesi token yang dipakai |
| `GET /api/me` | sudah masuk | Akun yang sedang masuk |
| `POST /api/users` | admin, ketua RT | Admin membuat akun ketua RT, relawan, warga, atau keluarga; ketua RT hanya membuat relawan di RT-nya |

Contoh respons masuk:

```json
{
  "token": "<43 karakter acak>",
  "token_type": "Bearer",
  "expires_at": "2026-12-28T01:00:00Z",
  "user": {"id": 7, "phone": "+6280000000010", "full_name": "Pak Budi (Demo)", "role": "resident", "rt_id": 3, "household_id": 1}
}
```

Kirim token di header `Authorization: Bearer <token>`. Database hanya menyimpan hash SHA-256 token. Sesi diperpanjang setiap kali dipakai sampai 7 hari sejak pemakaian terakhir, dan paling lama 30 hari sejak masuk. Setelah 10 percobaan gagal untuk satu nomor dalam 15 menit, server membalas `429` dengan header `Retry-After`. Nomor yang tidak terdaftar dan kata sandi yang salah sama-sama dibalas `invalid_credentials`.

Kode galat akun: `invalid_phone`, `invalid_password`, `invalid_name`, `invalid_role`, `invalid_rt`, `phone_taken` (409), `invalid_credentials` (401), `unauthorized` (401, tanpa token), `invalid_token` (401, token salah atau kedaluwarsa), `account_disabled` (403), `forbidden` (403, peran tidak boleh), `too_many_attempts` (429).

Prakiraan dan level siaga (`/api/regions/{id}/forecast` dan `/alert`) tetap terbuka karena isinya data publik BMKG dan dipakai di halaman depan. Data pribadi selalu lewat endpoint yang wajib masuk.

Aturan identitas warga rentan (`auth.CanViewVulnerableIdentity`, dipakai API Jemput): ketua RT boleh melihat warga rentan di RT-nya kapan saja untuk verifikasi, relawan hanya di RT tugasnya saat level Siaga atau Awas, keluarga hanya bila tautannya sudah disetujui warga, dan admin kelurahan hanya melihat jumlah. Setiap akses selain membuka data sendiri wajib dicatat di `vulnerable_access_logs`.

### Jemput: daftar prioritas dan status warga

Paket `server/internal/pickup`. Semua endpoint wajib masuk.

| Endpoint | Siapa | Keterangan |
|---|---|---|
| `GET /api/regions/{id}/pickups` | relawan, ketua RT, admin | Daftar jemput satu RT, urut prioritas. Admin boleh meminta kelurahan, RW, atau RT dan hanya mendapat jumlah per RT |
| `GET /api/residents/{id}/status` | lihat aturan akses | Status, skor, dan identitas satu warga (untuk warga sendiri, keluarga, ketua RT, relawan) |
| `POST /api/residents/{id}/status` | warga sendiri, serumah, keluarga disetujui, ketua RT-nya | Tombol "Saya aman" / "Butuh bantuan": `{"status": "safe" \| "need_help", "note": "opsional, maks. 300 karakter"}` |
| `POST /api/residents/{id}/pickup/claim` | relawan RT itu (Siaga/Awas), ketua RT-nya | "Saya yang jemput": status menjadi `being_picked_up` |
| `POST /api/residents/{id}/pickup/complete` | relawan yang mengklaim, ketua RT-nya | Sudah dijemput (`picked_up`) |
| `POST /api/residents/{id}/pickup/release` | relawan yang mengklaim, ketua RT-nya | "Serahkan ke relawan lain": kembali `need_help`, atau `no_response` bila klaim dibuat tanpa permintaan |

**Siapa masuk daftar.** Warga rentan terdaftar di RT itu (punya profil dengan persetujuan tercatat), ditambah warga lain selama permintaan "Butuh bantuan"-nya masih terbuka.

**Skor prioritas** (aturan tetap dari [docs/plan.md](docs/plan.md) bagian C, bukan AI). Setiap entri membawa `score` dan `score_breakdown`, dan respons daftar membawa `score_rules` supaya relawan bisa membaca alasannya.

| Faktor | Poin | Sumber data |
|---|---|---|
| Butuh bantuan | +5 | Permintaan terbuka (`need_help` atau `being_picked_up`) |
| Tidak bisa berjalan sendiri | +3 | `vulnerable_profiles.can_walk_alone = false` |
| Tinggal sendiri | +2 | `lives_alone` |
| Rumah 1 lantai di zona rawan | +2 | `single_storey_house` dan RT-nya rawan sedang/tinggi atau zona longsor |
| Hamil atau punya bayi | +1 | `pregnant_or_infant` |

Kategori kerentanan (lansia, difabel, dan seterusnya) tidak diberi poin sendiri karena yang dinilai kebutuhannya saat evakuasi; dengan begitu satu kondisi tidak dihitung dua kali. Skor tertinggi 13.

**Urutan:** (1) butuh bantuan, (2) belum merespons, (3) sedang dijemput, (4) sudah aman, (5) sudah dijemput. Warga yang menekan "Butuh bantuan" selalu di atas warga yang belum merespons, sesuai dokumen konsep. Di dalam kelompok: skor tertinggi, lalu yang paling lama menunggu, lalu id warga. Status `safe` dan `picked_up` berlaku 24 jam, setelah itu warga kembali `no_response`.

**Kunci Siaga/Awas.** Level diambil dari `GET /api/regions/{id}/alert` untuk RT itu (termasuk kenaikan manual atau simulasi).

| Peminta | Normal/Waspada | Siaga/Awas | RT lain |
|---|---|---|---|
| Relawan | `locked: true`, `access: "level_below_siaga"`, hanya `summary` | terbuka | 403 `other_rt` |
| Ketua RT | terbuka | terbuka | 403 `other_rt` |
| Admin | hanya jumlah (`admin_counts_only`, plus `rts` per RT) | hanya jumlah | hanya jumlah |
| Warga, keluarga | 403 `role_not_allowed` | 403 | 403 |

Daftar yang terkunci tetap mengirim `summary` (jumlah warga rentan, yang tidak bisa berjalan sendiri, dan jumlah per status) supaya relawan bisa menyiapkan orang dan alat, tetapi `entries` selalu kosong. Detail satu warga (`GET /api/residents/{id}/status`) memakai aturan yang sama, ditambah warga sendiri dan keluarga yang tautannya disetujui.

**Log akses.** Sebelum identitas dikirim, server menulis satu baris `vulnerable_access_logs` per warga: siapa, perannya, aksi (`list` atau `detail`), level saat itu, dan waktunya. Bila log gagal ditulis, datanya tidak dikirim. Tabel ini hanya bisa ditambah: trigger menolak `UPDATE` dan `DELETE`.

**Klaim ganda.** Dua relawan yang menekan "Saya yang jemput" bersamaan tidak bisa sama-sama berhasil: baris permintaan dikunci (`SELECT ... FOR UPDATE`), dan bila warga belum meminta bantuan, indeks unik "satu permintaan terbuka per warga" menolak baris kedua. Yang kalah mendapat `409 already_claimed`.

**"Saya aman"** menutup permintaan yang masih terbuka (termasuk yang sedang dijemput, sehingga relawan melihat warga itu pindah ke kelompok aman). "Butuh bantuan" saat permintaan masih terbuka tidak membuat permintaan baru.

Contoh daftar terbuka (dipangkas):

```json
{
  "region": {"id": 4, "kind": "rt", "name": "RT 002"},
  "level": "siaga",
  "locked": false,
  "access": "volunteer_siaga_or_awas",
  "summary": {"total": 1, "vulnerable": 1, "cannot_walk_alone": 1, "need_help": 1, "being_picked_up": 0, "picked_up": 0, "safe": 0, "no_response": 0},
  "entries": [{
    "rank": 1, "resident_id": 9, "status": "need_help", "requested_at": "2026-12-20T18:15:34Z", "volunteer": null,
    "full_name": "Mbah Sutinah (Demo)", "phone": "+6280000000012", "category": "elderly",
    "needs": {"can_walk_alone": false, "lives_alone": true, "single_storey_house": true, "pregnant_or_infant": false},
    "assistance_note": "Perlu dipapah, pendengaran berkurang", "location": {"lat": -6.2216, "lon": 106.8655},
    "note": "air masuk rumah", "score": 12,
    "score_breakdown": [{"code": "needs_help", "label": "Butuh bantuan", "points": 5}, {"code": "cannot_walk_alone", "label": "Tidak bisa berjalan sendiri", "points": 3}]
  }],
  "score_rules": [{"code": "needs_help", "label": "Butuh bantuan", "points": 5}]
}
```

Status: `need_help`, `being_picked_up`, `picked_up`, `safe`, `no_response`. Kode galat Jemput: `forbidden` (403, dengan `reason`: `other_rt`, `level_below_siaga`, `admin_counts_only`, `not_permitted`, `role_not_allowed`, `claimed_by_other`, `volunteer_without_rt`), `region_not_found` dan `resident_not_found` (404), `invalid_status` dan `invalid_note` (400), `already_claimed`, `not_being_picked_up`, dan `not_in_pickup_list` (409).

Coba dengan data demo: masuk sebagai Relawan Rina (`080000000005`) lalu buka `GET /api/regions/4/pickups`. Saat level Normal daftarnya terkunci; naikkan level lewat baris `alert_levels` bersumber `simulation` (mode simulasi untuk juri menyusul di hari 12) untuk melihatnya terbuka.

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

Tes integrasi database (migrasi up/down/up, constraint, seed, cache prakiraan, level manual, akun dan sesi, serta daftar jemput, log akses, dan klaim bersamaan) hanya berjalan bila `TEST_DATABASE_URL` diisi, misalnya `postgres://taktertinggal@localhost:5434/taktertinggal_test?sslmode=disable`. Tiap paket tes membuat database sementara sendiri lalu menghapusnya, jadi penggunanya harus boleh `CREATE DATABASE`. Tes tidak pernah memanggil BMKG sungguhan: klien diuji dengan server `httptest` dan respons asli yang disimpan di `server/internal/bmkg/testdata`.

CI menjalankan pemeriksaan yang sama (ditambah `-race`) dengan service PostGIS pada setiap push yang menyentuh `server/`, dan build client pada setiap push yang menyentuh `client/`.

## Status

Hari 6 dari 16, **API inti selesai**: API Jemput (skor prioritas, kunci identitas Siaga/Awas, log akses, status "Saya aman / Butuh bantuan", dan klaim "Saya yang jemput"). Sebelumnya: akun dan hak akses per peran (hari 5), mesin aturan level siaga (hari 4), pengambil prakiraan BMKG (hari 3), serta skema database dan data demo (hari 2). Berikutnya hari 7: fondasi client dan akun. Rinciannya di [docs/plan.md](docs/plan.md), bagian Jadwal.

## Sumber data

- Prakiraan cuaca: [BMKG](https://data.bmkg.go.id/) (wajib dicantumkan sebagai sumber).
- Peta: © kontributor [OpenStreetMap](https://www.openstreetmap.org/copyright).

## Keamanan

- Jangan commit `.env` atau credential apa pun. Variabel baru dicatat di `.env.example` tanpa nilai rahasia.
- Data warga rentan disimpan seminimal mungkin dan hanya dengan persetujuan. Data demo seluruhnya rekaan.
