package alert

// Task adalah satu tugas siaga keluarga. Key stabil supaya status centang di
// HP tetap cocok walau teksnya diperbaiki.
type Task struct {
	Key  string
	Text string
}

// Tugas per level dari dokumen konsep (bagian "Tugas per level"). Isinya
// masih perlu dicocokkan dengan panduan kesiapsiagaan BNPB sebelum rilis.
var tasks = [...][]Task{
	Normal: {
		{"normal_check_go_bag", "Cek isi tas siaga seminggu sekali"},
		{"normal_save_contacts", "Simpan nomor darurat dan lokasi titik kumpul"},
	},
	Waspada: {
		{"waspada_charge_devices", "Isi daya HP dan powerbank"},
		{"waspada_waterproof_documents", "Masukkan dokumen penting ke plastik kedap air"},
		{"waspada_clear_drain", "Bersihkan saluran air di depan rumah"},
		{"waspada_monitor_updates", "Pantau pembaruan prakiraan tiap 3 jam"},
	},
	Siaga: {
		{"siaga_move_valuables", "Pindahkan barang berharga dan peralatan listrik ke tempat tinggi"},
		{"siaga_go_bag_by_door", "Taruh tas siaga di dekat pintu"},
		{"siaga_contact_vulnerable", "Hubungi anggota keluarga yang rentan"},
		{"siaga_check_route", "Cek jalur ke titik kumpul"},
	},
	Awas: {
		{"awas_cut_power", "Matikan listrik dari MCB kalau air mulai masuk rumah"},
		{"awas_go_to_assembly_point", "Menuju titik kumpul"},
		{"awas_report_status", "Tekan \"Saya aman\" atau \"Butuh bantuan\""},
		{"awas_follow_officials", "Ikuti arahan RT dan BPBD"},
	},
}

// Tasks mengembalikan salinan daftar tugas keluarga untuk sebuah level.
func Tasks(l Level) []Task {
	if l < Normal || l > Awas {
		return nil
	}
	return append([]Task(nil), tasks[l]...)
}
