package auth

import (
	"testing"

	"taktertinggal/server/internal/alert"
)

func id(v int64) *int64 { return &v }

func TestCanViewVulnerableIdentity(t *testing.T) {
	target := VulnerableTarget{ResidentID: 10, RTID: 3}
	family := VulnerableTarget{ResidentID: 10, RTID: 3, ApprovedFamily: true}
	tests := []struct {
		name   string
		viewer User
		target VulnerableTarget
		level  alert.Level
		allow  bool
		reason string
		log    bool
	}{
		{"warga melihat dirinya sendiri", User{ID: 10, Role: RoleResident, RTID: id(3)}, target, alert.Normal, true, AccessSelf, false},
		{"ketua RT saat Normal", User{ID: 2, Role: RoleRTHead, RTID: id(3)}, target, alert.Normal, true, AccessRTHead, true},
		{"ketua RT lain", User{ID: 2, Role: RoleRTHead, RTID: id(4)}, target, alert.Awas, false, DenyOtherRT, false},
		{"relawan saat Normal", User{ID: 4, Role: RoleVolunteer, RTID: id(3)}, target, alert.Normal, false, DenyLevelBelowSiaga, false},
		{"relawan saat Waspada", User{ID: 4, Role: RoleVolunteer, RTID: id(3)}, target, alert.Waspada, false, DenyLevelBelowSiaga, false},
		{"relawan saat Siaga", User{ID: 4, Role: RoleVolunteer, RTID: id(3)}, target, alert.Siaga, true, AccessVolunteer, true},
		{"relawan saat Awas", User{ID: 4, Role: RoleVolunteer, RTID: id(3)}, target, alert.Awas, true, AccessVolunteer, true},
		{"relawan RT lain saat Awas", User{ID: 4, Role: RoleVolunteer, RTID: id(5)}, target, alert.Awas, false, DenyOtherRT, false},
		{"relawan tanpa RT", User{ID: 4, Role: RoleVolunteer}, target, alert.Awas, false, DenyVolunteerWithoutRT, false},
		{"admin hanya jumlah", User{ID: 1, Role: RoleAdmin}, target, alert.Awas, false, DenyAdminCountsOnly, false},
		{"keluarga yang disetujui", User{ID: 20, Role: RoleFamily}, family, alert.Normal, true, AccessFamily, true},
		{"keluarga belum disetujui", User{ID: 20, Role: RoleFamily}, target, alert.Awas, false, DenyNotPermitted, false},
		{"warga lain se-RT", User{ID: 11, Role: RoleResident, RTID: id(3)}, target, alert.Awas, false, DenyNotPermitted, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := CanViewVulnerableIdentity(tt.viewer, tt.target, tt.level)
			if d.Allowed != tt.allow || d.Reason != tt.reason || d.Log != tt.log {
				t.Errorf("keputusan = %+v, ingin allowed=%v reason=%s log=%v", d, tt.allow, tt.reason, tt.log)
			}
		})
	}
}
