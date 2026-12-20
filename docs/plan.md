# Rencana Proyek TakTertinggal

Versi 16 Des 2026. Target selesai 31 Des 2026.

## A. Masalah

Saat hujan lebat, peringatan cuaca sudah ada, tetapi belum sampai menjadi tindakan di tingkat rumah tangga. Warga tidak tahu apa yang harus dilakukan sekarang, dan warga rentan (lansia, penyandang disabilitas, ibu hamil, orang yang tinggal sendiri) sering baru diingat ketika air sudah naik.

TakTertinggal menerjemahkan prakiraan BMKG menjadi dua hal:

1. **Siaga**: level siaga per kelurahan dan daftar tugas yang jelas untuk setiap keluarga.
2. **Jemput**: daftar warga rentan berurutan menurut prioritas, untuk RT dan relawan.

Kaitan SDG: **11.5** (mengurangi korban dan dampak bencana, dengan perhatian pada kelompok rentan) dan **13.1** (ketahanan terhadap bencana iklim).

## B. Cakupan

Pengguna (semua wajib masuk dengan nomor HP dan kata sandi):

| Peran | Yang bisa dilakukan |
|---|---|
| Warga | Lihat level dan tugas, isi tas siaga, minta dijemput, tandai diri aman |
| Keluarga | Pantau status anggota keluarga yang tinggal terpisah |
| Relawan | Lihat daftar jemput saat Siaga/Awas, ubah status menjadi sedang dijemput lalu sudah dijemput |
| RT | Dashboard warga, naikkan level wilayah, kelola relawan |
| Admin | Kelola wilayah, titik kumpul, dan akun RT |

Termasuk dalam versi 1.0: semua peran di atas, mode offline, notifikasi Web Push, mode simulasi untuk juri, dan aksesibilitas (teks besar, suara, getar, kontras).

Tidak termasuk: SMS/WhatsApp gateway, aplikasi native, dan integrasi resmi dengan BPBD.

## C. Aturan inti

Level dihitung dari curah hujan 24 jam (BMKG) dan tingkat rawan wilayah. Aturan tetap, bukan AI, supaya bisa dijelaskan dan diuji.

| Hujan 24 jam | Rawan rendah | Rawan sedang | Rawan tinggi |
|---|---|---|---|
| < 20 mm | Normal | Normal | Normal |
| 20–50 mm | Normal | Waspada | Waspada |
| 50–100 mm | Waspada | Waspada | Siaga |
| 100–150 mm | Waspada | Siaga | Awas |
| > 150 mm | Siaga | Awas | Awas |

Curah hujan 24 jam memakai field `tp` BMKG. Sejak 18 Des 2026 BMKG tidak mengirim field itu, jadi slot tanpa `tp` diberi perkiraan dari kode cuaca (ringan 1 mm, sedang 5 mm, lebat 10 mm, hujan petir 10 mm per slot 3 jam) dan hasilnya ditandai sebagai perkiraan. Rinciannya di README, bagian Level siaga.

Aturan tambahan:

- Hujan petir (kode cuaca 95, 96, 97, 99) membuat level minimal Waspada.
- Dua hari hujan lebat berturut-turut di zona longsor menaikkan level satu tingkat.
- RT atau BPBD boleh menaikkan level secara manual, tetapi tidak boleh menurunkannya di bawah hasil hitungan.

Skor prioritas jemput: butuh bantuan +5, tidak bisa berjalan sendiri +3, tinggal sendiri +2, rumah satu lantai di zona rawan (RT rawan sedang/tinggi atau zona longsor) +2, hamil atau punya bayi +1. Warga yang menekan "Butuh bantuan" selalu diurutkan di atas warga yang belum merespons; rinciannya di README, bagian Jemput.

Privasi: identitas warga rentan hanya terlihat oleh relawan saat level Siaga atau Awas, dan setiap akses dicatat di log.

## D. Arsitektur dan stack

| Lapis | Teknologi | Alasan |
|---|---|---|
| Client | React + Vite, PWA (Workbox), Leaflet + OpenStreetMap, IndexedDB | Bisa dipasang di HP, jalan offline, peta gratis tanpa API key |
| Server | Go + chi, penjadwal internal untuk tarik data BMKG, Web Push (VAPID) | Ringan, satu binary, kuat untuk tugas berkala |
| Database | PostgreSQL + PostGIS | Query jarak dan wilayah untuk titik kumpul dan daftar jemput |
| Deploy | Docker Compose + Nginx di VPS, HTTPS dari Let's Encrypt | Satu perintah untuk menjalankan semuanya |

Sumber data: API prakiraan BMKG per kelurahan (`adm4`), Kampung Melayu = `31.75.03.1001`.

## E. Jadwal

Satu tahap per hari, minimal satu commit per hari. Gantt chart: [jadwal-implementasi.jpg](jadwal-implementasi.jpg).

| Hari | Tanggal | Tahap | Pesan commit utama |
|---|---|---|---|
| 1 | Rab 16 Des | Init repo dan infrastruktur | `chore: siapkan kerangka monorepo` |
| 2 | Kam 17 Des | Skema database dan data demo | `feat(server): tambah migrasi skema dan seed Kampung Melayu` |
| 3 | Jum 18 Des | Pengambil data BMKG | `feat(server): tarik prakiraan BMKG tiap 3 jam dan simpan cache` |
| 4 | Sab 19 Des | Mesin aturan level dan tugas | `feat(server): tambah matriks level siaga beserta tes` |
| 5 | Min 20 Des | Akun dan hak akses per peran | `feat(server): tambah daftar dan masuk dengan nomor HP` |
| 6 | Sen 21 Des | API Jemput. **Milestone: API inti selesai** | `feat(server): tambah skor jemput dan kunci akses Siaga/Awas` |
| 7 | Sel 22 Des | Fondasi client dan akun | `feat(client): tambah routing, tema, masuk, dan daftar` |
| 8 | Rab 23 Des | Beranda Siaga, tugas, tas siaga | `feat(client): tambah kartu level, prakiraan, dan checklist` |
| 9 | Kam 24 Des | Peta dan layar Jemput (HP) | `feat(client): tambah peta Leaflet dan daftar jemput` |
| 10 | Jum 25 Des | Dashboard RT, admin, landing. **Milestone: semua layar jadi** | `feat(client): tambah layar desktop dan halaman depan` |
| 11 | Sab 26 Des | Mode offline dan notifikasi | `feat(client): tambah service worker, IndexedDB, dan Web Push` |
| 12 | Min 27 Des | Aksesibilitas dan mode simulasi | `feat(client): tambah suara, getar, kontras, dan simulasi` |
| 13 | Sen 28 Des | Testing dan perbaikan bug | `test: tambah tes alur utama dengan Playwright` |
| 14 | Sel 29 Des | Deploy ke VPS. **Milestone: live** | `ci: tambah deploy Docker Compose, Nginx, dan HTTPS` |
| 15 | Rab 30 Des | README dan proposal | `docs: lengkapi README, panduan juri, dan proposal` |
| 16 | Kam 31 Des | Video demo dan rilis. **Milestone: v1.0.0** | `docs: tambah tautan video demo` lalu tag `v1.0.0` |

Akhir pekan dan Natal tetap ada commit, bebannya boleh lebih ringan.

## F. Risiko

| Risiko | Dampak | Penanganan |
|---|---|---|
| Waktu sempit, dikerjakan sendiri | Fitur tidak selesai | Prioritas: aturan level dan Jemput dulu, polesan terakhir |
| API BMKG lambat atau berubah | Level tidak muncul | Cache di database, tampilkan data terakhir beserta waktunya |
| Tidak ada hujan lebat saat penjurian | Fitur Jemput tidak terlihat | Mode simulasi untuk menaikkan level secara buatan |
| Data warga rentan bocor | Pelanggaran privasi | Kunci Siaga/Awas, log akses, data demo rekaan |

## G. Pengujian

- Tes unit Go untuk matriks level, aturan tambahan, dan skor jemput (tabel kasus).
- Tes alur utama dengan Playwright: daftar, lihat level, minta jemput, relawan menjemput.
- Aksesibilitas dengan axe dan Lighthouse, target skor aksesibilitas 90 ke atas.
- Uji offline: matikan jaringan, pastikan level dan tugas terakhir tetap tampil.
