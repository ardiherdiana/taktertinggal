package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"taktertinggal/server/internal/alert"
	"taktertinggal/server/internal/auth"
	"taktertinggal/server/internal/config"
	"taktertinggal/server/internal/pickup"
)

// fakePickups meniru paket pickup cukup untuk menguji pemetaan HTTP.
type fakePickups struct{}

var fakeNow = time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC)

func (fakePickups) List(_ context.Context, viewer auth.User, regionID int64) (pickup.List, error) {
	reg := pickup.Region{ID: regionID, Kind: "rt", Name: "RT 003"}
	switch {
	case regionID == 404:
		return pickup.List{}, pickup.ErrRegionNotFound
	case viewer.Role == auth.RoleAdmin:
		return pickup.List{Region: reg, Level: alert.Awas, Locked: true, Access: auth.DenyAdminCountsOnly,
			Summary: pickup.Summary{Total: 2, Vulnerable: 2}, EvaluatedAt: fakeNow,
			RTs: []pickup.RTSummary{{Region: reg, Level: alert.Awas, Summary: pickup.Summary{Total: 2, Vulnerable: 2}}}}, nil
	case regionID != 3:
		return pickup.List{}, &pickup.AccessError{Reason: auth.DenyOtherRT}
	case viewer.Role == auth.RoleVolunteer:
		return pickup.List{Region: reg, Level: alert.Waspada, Locked: true, Access: auth.DenyLevelBelowSiaga,
			Summary: pickup.Summary{Total: 2, Vulnerable: 2}, EvaluatedAt: fakeNow}, nil
	}
	req := fakeNow.Add(-5 * time.Minute)
	return pickup.List{Region: reg, Level: alert.Normal, Access: auth.AccessRTHead, EvaluatedAt: fakeNow,
		Summary: pickup.Summary{Total: 1, Vulnerable: 1, NeedHelp: 1},
		Entries: []pickup.Entry{{Rank: 1, ResidentID: 10, FullName: "Mbah Sri (Demo)", Phone: "+6280000000012",
			Vulnerable: true, Category: "elderly", Status: pickup.StatusNeedHelp, RequestedAt: &req, ReportedAt: &req,
			Location: &pickup.Point{Lat: -6.22, Lon: 106.86},
			Score:    pickup.Compute(pickup.Factors{NeedsHelp: true, LivesAlone: true})}}}, nil
}

func (fakePickups) Resident(_ context.Context, viewer auth.User, id int64) (pickup.Entry, alert.Level, error) {
	if viewer.Role == auth.RoleAdmin {
		return pickup.Entry{}, 0, &pickup.AccessError{Reason: auth.DenyAdminCountsOnly}
	}
	if id == 404 {
		return pickup.Entry{}, 0, pickup.ErrResidentNotFound
	}
	return pickup.Entry{ResidentID: id, FullName: "Pak Budi (Demo)", Status: pickup.StatusNoResponse}, alert.Siaga, nil
}

func (fakePickups) Report(_ context.Context, _ auth.User, id int64, status, _ string) (pickup.Entry, error) {
	if status != pickup.StatusSafe && status != pickup.StatusNeedHelp {
		return pickup.Entry{}, pickup.ErrInvalidStatus
	}
	at := fakeNow
	return pickup.Entry{ResidentID: id, Status: status, ReportedAt: &at}, nil
}

func (fakePickups) Claim(_ context.Context, actor auth.User, id int64) (pickup.Entry, error) {
	if id == 409 {
		return pickup.Entry{}, pickup.ErrAlreadyClaimed
	}
	at := fakeNow
	return pickup.Entry{ResidentID: id, Status: pickup.StatusBeingPickedUp, ClaimedAt: &at,
		Volunteer: &pickup.Person{ID: actor.ID, FullName: "Relawan"}}, nil
}

func (fakePickups) Complete(_ context.Context, _ auth.User, id int64) (pickup.Entry, error) {
	return pickup.Entry{}, pickup.ErrNotBeingPickedUp
}

func (fakePickups) Release(_ context.Context, _ auth.User, id int64) (pickup.Entry, error) {
	return pickup.Entry{}, &pickup.AccessError{Reason: pickup.DenyClaimedByOther}
}

func TestPickupEndpoints(t *testing.T) {
	h := NewRouter(config.Config{Env: "test"}, Deps{Auth: newFakeAuth(), Pickups: fakePickups{}})

	tests := []struct {
		name, method, path, token, body string
		wantCode                        int
		wantErr                         string
		wantReason                      string
	}{
		{"daftar tanpa token", "GET", "/api/regions/3/pickups", "", "", 401, "unauthorized", ""},
		{"daftar oleh warga ditolak", "GET", "/api/regions/3/pickups", goodToken, "", 403, "forbidden", ""},
		{"daftar oleh ketua RT", "GET", "/api/regions/3/pickups", "token-rt", "", 200, "", ""},
		{"daftar terkunci untuk relawan", "GET", "/api/regions/3/pickups", "token-relawan", "", 200, "", ""},
		{"daftar RT lain ditolak", "GET", "/api/regions/4/pickups", "token-relawan", "", 403, "forbidden", auth.DenyOtherRT},
		{"daftar wilayah tidak ada", "GET", "/api/regions/404/pickups", "token-rt", "", 404, "region_not_found", ""},
		{"daftar id salah", "GET", "/api/regions/abc/pickups", "token-rt", "", 400, "invalid_region_id", ""},
		{"admin hanya jumlah", "GET", "/api/regions/3/pickups", "token-admin", "", 200, "", ""},
		{"detail oleh admin ditolak", "GET", "/api/residents/10/status", "token-admin", "", 403, "forbidden", auth.DenyAdminCountsOnly},
		{"detail warga tidak ada", "GET", "/api/residents/404/status", goodToken, "", 404, "resident_not_found", ""},
		{"detail sendiri", "GET", "/api/residents/10/status", goodToken, "", 200, "", ""},
		{"saya aman", "POST", "/api/residents/10/status", goodToken, `{"status":"safe"}`, 200, "", ""},
		{"butuh bantuan dengan catatan", "POST", "/api/residents/10/status", goodToken, `{"status":"need_help","note":"air naik"}`, 200, "", ""},
		{"status tidak dikenal", "POST", "/api/residents/10/status", goodToken, `{"status":"picked_up"}`, 400, "invalid_status", ""},
		{"status field asing", "POST", "/api/residents/10/status", goodToken, `{"status":"safe","volunteer_id":4}`, 400, "invalid_body", ""},
		{"klaim oleh warga ditolak", "POST", "/api/residents/10/pickup/claim", goodToken, "", 403, "forbidden", ""},
		{"klaim oleh admin ditolak", "POST", "/api/residents/10/pickup/claim", "token-admin", "", 403, "forbidden", ""},
		{"klaim oleh relawan", "POST", "/api/residents/10/pickup/claim", "token-relawan", "", 200, "", ""},
		{"klaim ganda", "POST", "/api/residents/409/pickup/claim", "token-relawan", "", 409, "already_claimed", ""},
		{"selesai tanpa klaim", "POST", "/api/residents/10/pickup/complete", "token-relawan", "", 409, "not_being_picked_up", ""},
		{"lepas klaim relawan lain", "POST", "/api/residents/10/pickup/release", "token-relawan", "", 403, "forbidden", pickup.DenyClaimedByOther},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, body := do(t, h, tt.method, tt.path, tt.token, tt.body)
			if rec.Code != tt.wantCode {
				t.Fatalf("status HTTP = %d, ingin %d (%s)", rec.Code, tt.wantCode, rec.Body)
			}
			if tt.wantErr != "" && body["error"] != tt.wantErr {
				t.Errorf("error = %v, ingin %s", body["error"], tt.wantErr)
			}
			if tt.wantReason != "" && body["reason"] != tt.wantReason {
				t.Errorf("reason = %v, ingin %s", body["reason"], tt.wantReason)
			}
		})
	}
}

func TestPickupListJSON(t *testing.T) {
	h := NewRouter(config.Config{Env: "test"}, Deps{Auth: newFakeAuth(), Pickups: fakePickups{}})

	// Terbuka: entri lengkap dengan skor dan rinciannya.
	rec, body := do(t, h, "GET", "/api/regions/3/pickups", "token-rt", "")
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("daftar jemput harus no-store")
	}
	entries := body["entries"].([]any)
	if body["locked"] != false || len(entries) != 1 {
		t.Fatalf("terbuka: %v", body)
	}
	e := entries[0].(map[string]any)
	if e["full_name"] != "Mbah Sri (Demo)" || e["score"] != float64(7) || e["rank"] != float64(1) ||
		e["status"] != "need_help" || e["requested_at"] != "2026-12-21T07:55:00Z" {
		t.Errorf("entri = %v", e)
	}
	if parts := e["score_breakdown"].([]any); len(parts) != 2 {
		t.Errorf("rincian skor = %v", parts)
	}
	if rules := body["score_rules"].([]any); len(rules) != len(pickup.Rules) {
		t.Errorf("aturan skor = %v", rules)
	}

	// Terkunci: tidak ada identitas sama sekali, hanya jumlah dan alasan.
	rec, body = do(t, h, "GET", "/api/regions/3/pickups", "token-relawan", "")
	if body["locked"] != true || body["access"] != auth.DenyLevelBelowSiaga || len(body["entries"].([]any)) != 0 {
		t.Fatalf("terkunci: %v", body)
	}
	if s := body["summary"].(map[string]any); s["vulnerable"] != float64(2) {
		t.Errorf("ringkasan = %v", s)
	}
	for _, leak := range []string{"Mbah", "+62", "phone", "full_name"} {
		if strings.Contains(rec.Body.String(), leak) {
			t.Errorf("respons terkunci memuat %q: %s", leak, rec.Body)
		}
	}

	// Admin: ringkasan per RT, tanpa identitas.
	_, body = do(t, h, "GET", "/api/regions/3/pickups", "token-admin", "")
	if body["access"] != auth.DenyAdminCountsOnly || len(body["rts"].([]any)) != 1 {
		t.Errorf("admin: %v", body)
	}

	// Aksi status tidak mengirim identitas.
	rec, body = do(t, h, "POST", "/api/residents/10/pickup/claim", "token-relawan", "")
	if body["status"] != "being_picked_up" || body["claimed_at"] != "2026-12-21T08:00:00Z" || strings.Contains(rec.Body.String(), "phone") {
		t.Errorf("klaim: %s", rec.Body)
	}
}

func TestPickupDisabledWithoutDatabase(t *testing.T) {
	h := NewRouter(config.Config{Env: "test"}, Deps{Auth: newFakeAuth()})
	rec, body := do(t, h, "GET", "/api/regions/3/pickups", "token-rt", "")
	if rec.Code != 503 || body["error"] != "database_disabled" {
		t.Errorf("tanpa database: %d %v", rec.Code, body)
	}
}
