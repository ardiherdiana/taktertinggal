package auth

import "taktertinggal/server/internal/alert"

// VulnerableTarget adalah warga rentan yang identitasnya hendak dibuka.
type VulnerableTarget struct {
	ResidentID int64
	RTID       int64
	// ApprovedFamily bernilai true bila pembuka adalah anggota keluarga yang
	// tautannya (family_links) sudah disetujui warga itu.
	ApprovedFamily bool
}

// Kode alasan keputusan akses.
const (
	AccessSelf             = "self"
	AccessRTHead           = "rt_head_same_rt"
	AccessVolunteer        = "volunteer_siaga_or_awas"
	AccessFamily           = "approved_family"
	DenyLevelBelowSiaga    = "level_below_siaga"
	DenyOtherRT            = "other_rt"
	DenyAdminCountsOnly    = "admin_counts_only"
	DenyNotPermitted       = "not_permitted"
	DenyVolunteerWithoutRT = "volunteer_without_rt"
)

// Decision adalah hasil pemeriksaan akses identitas warga rentan.
type Decision struct {
	Allowed bool
	Reason  string
	// Log bernilai true bila akses ini wajib ditulis ke vulnerable_access_logs
	// (semua akses yang diizinkan, kecuali warga membuka datanya sendiri).
	Log bool
}

// CanViewVulnerableIdentity menerapkan aturan privasi dari dokumen konsep:
//
//   - warga selalu boleh melihat datanya sendiri;
//   - ketua RT boleh melihat warga rentan di RT-nya kapan saja (verifikasi);
//   - relawan hanya boleh melihat warga rentan di RT tugasnya saat level
//     Siaga atau Awas;
//   - keluarga boleh melihat warga yang tautannya sudah disetujui;
//   - admin kelurahan hanya melihat jumlah, tanpa identitas.
//
// level adalah level siaga yang berlaku untuk RT warga tersebut.
func CanViewVulnerableIdentity(viewer User, target VulnerableTarget, level alert.Level) Decision {
	if viewer.ID == target.ResidentID {
		return Decision{Allowed: true, Reason: AccessSelf}
	}
	sameRT := viewer.RTID != nil && *viewer.RTID == target.RTID
	switch viewer.Role {
	case RoleRTHead:
		if sameRT {
			return Decision{Allowed: true, Reason: AccessRTHead, Log: true}
		}
		return Decision{Reason: DenyOtherRT}
	case RoleVolunteer:
		switch {
		case viewer.RTID == nil:
			return Decision{Reason: DenyVolunteerWithoutRT}
		case !sameRT:
			return Decision{Reason: DenyOtherRT}
		case level < alert.Siaga:
			return Decision{Reason: DenyLevelBelowSiaga}
		}
		return Decision{Allowed: true, Reason: AccessVolunteer, Log: true}
	case RoleAdmin:
		return Decision{Reason: DenyAdminCountsOnly}
	}
	if target.ApprovedFamily {
		return Decision{Allowed: true, Reason: AccessFamily, Log: true}
	}
	return Decision{Reason: DenyNotPermitted}
}
