# Panduan Berkontribusi

Proyek ini dikerjakan sendiri, jadi panduannya singkat: cukup untuk menjaga riwayat `main` tetap rapi.

## Alur kerja

1. Cabang `main` selalu dalam keadaan jalan. Selama pengembangan 16–31 Des 2026, commit langsung ke `main`.
2. Minimal satu commit per hari, di hari yang sama dengan pekerjaannya, mengikuti tahap di [docs/plan.md](../docs/plan.md). Jangan mengubah tanggal commit.
3. Commit kecil dan sering. Satu commit, satu perubahan yang utuh.
4. Pastikan CI hijau setelah push. Kalau merah, perbaikan menjadi commit berikutnya.
5. Setelah rilis v1.0.0, perubahan lewat pull request dari cabang `jenis/ringkasan-singkat`, misalnya `fix/skor-jemput`.

## Pesan commit

Format [Conventional Commits](https://www.conventionalcommits.org/id/v1.0.0/) dengan ringkasan berbahasa Indonesia:

```
jenis(lingkup): ringkasan singkat dalam kalimat perintah

Isi (opsional): kenapa perubahan ini dibuat, bukan apa yang diubah.
```

| Jenis | Dipakai untuk |
|---|---|
| `feat` | Fitur baru |
| `fix` | Perbaikan bug |
| `docs` | Dokumentasi saja |
| `refactor` | Merapikan kode tanpa mengubah perilaku |
| `test` | Menambah atau memperbaiki tes |
| `chore` | Pekerjaan pendukung (struktur repo, dependensi) |
| `ci` | GitHub Actions dan alur otomatis |

Lingkup: `server`, `client`, `docs`, atau dikosongkan bila mencakup beberapa area.

Contoh yang baik:

```
feat(server): tambah mesin aturan level siaga dari curah hujan
fix(client): tampilkan level terakhir saat tidak ada sinyal
docs: perbarui matriks level di rencana proyek
```

Ringkasan maksimal sekitar 72 karakter, tanpa titik di akhir.

## Standar kode

- **Go:** kode harus lolos `gofmt`, `go vet ./...`, dan `go test ./...` sebelum di-push. CI memeriksa hal yang sama.
- **Bahasa:** komentar, pesan commit, dan dokumentasi berbahasa Indonesia. Nama variabel, fungsi, tabel, dan kode galat berbahasa Inggris.
- **Waktu** selalu UTC di database dan RFC 3339 di API. Tampilan memakai WIB.
- Fitur baru disertai tes, terutama aturan inti: matriks level siaga, skor prioritas jemput, dan kunci akses Siaga/Awas.

## Keamanan dan privasi

- Jangan pernah commit `.env`, kunci VAPID, kata sandi database, atau data warga sungguhan. Variabel baru dicatat di `.env.example` tanpa nilai rahasia.
- Kalau rahasia sempat ter-commit, anggap sudah bocor: ganti kuncinya dulu, baru bersihkan riwayat.
- Data warga rentan (nama, alamat, kondisi) adalah data sensitif. Tidak boleh masuk log, dan data demo harus rekaan.
