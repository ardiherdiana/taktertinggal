package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"taktertinggal/server/internal/alert"
	"taktertinggal/server/internal/auth"
	"taktertinggal/server/internal/pickup"
)

// PickupService dipenuhi oleh *pickup.Service.
type PickupService interface {
	List(ctx context.Context, viewer auth.User, regionID int64) (pickup.List, error)
	Resident(ctx context.Context, viewer auth.User, residentID int64) (pickup.Entry, alert.Level, error)
	Report(ctx context.Context, actor auth.User, residentID int64, status, note string) (pickup.Entry, error)
	Claim(ctx context.Context, actor auth.User, residentID int64) (pickup.Entry, error)
	Complete(ctx context.Context, actor auth.User, residentID int64) (pickup.Entry, error)
	Release(ctx context.Context, actor auth.User, residentID int64) (pickup.Entry, error)
}

type ruleJSON struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Points int    `json:"points"`
}

func toRulesJSON(rs []pickup.Rule) []ruleJSON {
	out := make([]ruleJSON, len(rs))
	for i, r := range rs {
		out[i] = ruleJSON{Code: r.Code, Label: r.Label, Points: r.Points}
	}
	return out
}

type pointJSON struct {
	Lat float64 `json:"lat"`
	Lon float64 `json:"lon"`
}

type personJSON struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
}

// pickupStatusJSON adalah status jemput tanpa identitas warga.
type pickupStatusJSON struct {
	ResidentID  int64       `json:"resident_id"`
	Status      string      `json:"status"`
	StatusAt    *string     `json:"status_at"`
	RequestedAt *string     `json:"requested_at"`
	ClaimedAt   *string     `json:"claimed_at"`
	ResolvedAt  *string     `json:"resolved_at"`
	Volunteer   *personJSON `json:"volunteer"`
}

func toPickupStatusJSON(e pickup.Entry) pickupStatusJSON {
	out := pickupStatusJSON{
		ResidentID:  e.ResidentID,
		Status:      e.Status,
		StatusAt:    rfc3339(e.StatusAt()),
		RequestedAt: rfc3339(e.RequestedAt),
		ClaimedAt:   rfc3339(e.ClaimedAt),
		ResolvedAt:  rfc3339(e.ResolvedAt),
	}
	if v := e.Volunteer; v != nil {
		out.Volunteer = &personJSON{ID: v.ID, FullName: v.FullName}
	}
	return out
}

type needsJSON struct {
	CanWalkAlone      bool `json:"can_walk_alone"`
	LivesAlone        bool `json:"lives_alone"`
	SingleStoreyHouse bool `json:"single_storey_house"`
	PregnantOrInfant  bool `json:"pregnant_or_infant"`
}

// pickupEntryJSON adalah satu warga dengan identitas. Hanya dikirim setelah
// lolos auth.CanViewVulnerableIdentity dan aksesnya dicatat.
type pickupEntryJSON struct {
	Rank *int `json:"rank,omitempty"`
	pickupStatusJSON
	FullName       string     `json:"full_name"`
	Phone          string     `json:"phone"`
	RTID           *int64     `json:"rt_id"`
	Vulnerable     bool       `json:"vulnerable"`
	Category       *string    `json:"category"`
	Needs          *needsJSON `json:"needs"`
	AssistanceNote string     `json:"assistance_note"`
	Landmark       string     `json:"landmark"`
	Location       *pointJSON `json:"location"`
	Note           string     `json:"note"`
	Score          int        `json:"score"`
	ScoreBreakdown []ruleJSON `json:"score_breakdown"`
}

func toPickupEntryJSON(e pickup.Entry, withRank bool) pickupEntryJSON {
	out := pickupEntryJSON{
		pickupStatusJSON: toPickupStatusJSON(e),
		FullName:         e.FullName,
		Phone:            e.Phone,
		RTID:             e.RTID,
		Vulnerable:       e.Vulnerable,
		AssistanceNote:   e.AssistanceNote,
		Landmark:         e.Landmark,
		Note:             e.Note,
		Score:            e.Score.Total,
		ScoreBreakdown:   toRulesJSON(e.Score.Parts),
	}
	if withRank {
		r := e.Rank
		out.Rank = &r
	}
	if e.Vulnerable {
		c := e.Category
		out.Category = &c
		out.Needs = &needsJSON{
			CanWalkAlone:      e.CanWalkAlone,
			LivesAlone:        e.LivesAlone,
			SingleStoreyHouse: e.SingleStoreyHouse,
			PregnantOrInfant:  e.PregnantOrInfant,
		}
	}
	if p := e.Location; p != nil {
		out.Location = &pointJSON{Lat: p.Lat, Lon: p.Lon}
	}
	return out
}

type summaryJSON struct {
	Total           int `json:"total"`
	Vulnerable      int `json:"vulnerable"`
	CannotWalkAlone int `json:"cannot_walk_alone"`
	NeedHelp        int `json:"need_help"`
	BeingPickedUp   int `json:"being_picked_up"`
	PickedUp        int `json:"picked_up"`
	Safe            int `json:"safe"`
	NoResponse      int `json:"no_response"`
}

func toSummaryJSON(s pickup.Summary) summaryJSON {
	return summaryJSON(s)
}

type rtSummaryJSON struct {
	Region     regionJSON  `json:"region"`
	Level      string      `json:"level"`
	LevelLabel string      `json:"level_label"`
	Summary    summaryJSON `json:"summary"`
}

type pickupListJSON struct {
	Region      regionJSON        `json:"region"`
	Level       string            `json:"level"`
	LevelLabel  string            `json:"level_label"`
	Locked      bool              `json:"locked"`
	Access      string            `json:"access"`
	Message     string            `json:"message,omitempty"`
	Summary     summaryJSON       `json:"summary"`
	Entries     []pickupEntryJSON `json:"entries"`
	RTs         []rtSummaryJSON   `json:"rts,omitempty"`
	ScoreRules  []ruleJSON        `json:"score_rules"`
	EvaluatedAt string            `json:"evaluated_at"`
}

func toRegionJSON(r pickup.Region) regionJSON {
	return regionJSON{ID: r.ID, Kind: r.Kind, Name: r.Name}
}

func toPickupListJSON(l pickup.List) pickupListJSON {
	out := pickupListJSON{
		Region:      toRegionJSON(l.Region),
		Level:       l.Level.String(),
		LevelLabel:  l.Level.Label(),
		Locked:      l.Locked,
		Access:      l.Access,
		Summary:     toSummaryJSON(l.Summary),
		Entries:     make([]pickupEntryJSON, 0, len(l.Entries)),
		ScoreRules:  toRulesJSON(pickup.Rules),
		EvaluatedAt: l.EvaluatedAt.UTC().Format(time.RFC3339),
	}
	if l.Locked {
		out.Message = (&pickup.AccessError{Reason: l.Access}).Error()
	}
	for _, e := range l.Entries {
		out.Entries = append(out.Entries, toPickupEntryJSON(e, true))
	}
	for _, rt := range l.RTs {
		out.RTs = append(out.RTs, rtSummaryJSON{
			Region:     toRegionJSON(rt.Region),
			Level:      rt.Level.String(),
			LevelLabel: rt.Level.Label(),
			Summary:    toSummaryJSON(rt.Summary),
		})
	}
	return out
}

// forbiddenBody menambah kode alasan pada galat 403 Jemput.
type forbiddenBody struct {
	errorBody
	Reason string `json:"reason"`
}

// writePickupError memetakan galat paket pickup ke respons API.
func writePickupError(w http.ResponseWriter, r *http.Request, err error) {
	var denied *pickup.AccessError
	switch {
	case errors.As(err, &denied):
		writeJSON(w, http.StatusForbidden, forbiddenBody{
			errorBody: errorBody{Error: "forbidden", Message: denied.Error()},
			Reason:    denied.Reason,
		})
	case errors.Is(err, pickup.ErrRegionNotFound):
		writeError(w, http.StatusNotFound, "region_not_found", err.Error())
	case errors.Is(err, pickup.ErrResidentNotFound):
		writeError(w, http.StatusNotFound, "resident_not_found", err.Error())
	case errors.Is(err, pickup.ErrInvalidStatus):
		writeError(w, http.StatusBadRequest, "invalid_status", err.Error())
	case errors.Is(err, pickup.ErrInvalidNote):
		writeError(w, http.StatusBadRequest, "invalid_note", err.Error())
	case errors.Is(err, pickup.ErrAlreadyClaimed):
		writeError(w, http.StatusConflict, "already_claimed", err.Error())
	case errors.Is(err, pickup.ErrNotBeingPickedUp):
		writeError(w, http.StatusConflict, "not_being_picked_up", err.Error())
	case errors.Is(err, pickup.ErrNotInList):
		writeError(w, http.StatusConflict, "not_in_pickup_list", err.Error())
	default:
		// Jangan catat data warga; cukup jalur dan galatnya.
		slog.ErrorContext(r.Context(), "galat jemput", "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "terjadi galat di server")
	}
}

func pathID(w http.ResponseWriter, r *http.Request, code, message string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, code, message)
		return 0, false
	}
	return id, true
}

func residentID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	return pathID(w, r, "invalid_resident_id", "id warga harus bilangan bulat positif")
}

// pickupList melayani GET /api/regions/{id}/pickups.
func pickupList(svc PickupService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "invalid_region_id", "id wilayah harus bilangan bulat positif")
		if !ok {
			return
		}
		viewer, _ := auth.UserFrom(r.Context())
		l, err := svc.List(r.Context(), viewer, id)
		if err != nil {
			writePickupError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, toPickupListJSON(l))
	}
}

type residentStatusJSON struct {
	Resident   pickupEntryJSON `json:"resident"`
	Level      string          `json:"level"`
	LevelLabel string          `json:"level_label"`
}

// residentStatus melayani GET /api/residents/{id}/status.
func residentStatus(svc PickupService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := residentID(w, r)
		if !ok {
			return
		}
		viewer, _ := auth.UserFrom(r.Context())
		e, level, err := svc.Resident(r.Context(), viewer, id)
		if err != nil {
			writePickupError(w, r, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, residentStatusJSON{
			Resident: toPickupEntryJSON(e, false), Level: level.String(), LevelLabel: level.Label(),
		})
	}
}

type reportRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

// reportStatus melayani POST /api/residents/{id}/status: "Saya aman" atau
// "Butuh bantuan".
func reportStatus(svc PickupService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := residentID(w, r)
		if !ok {
			return
		}
		var req reportRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		actor, _ := auth.UserFrom(r.Context())
		e, err := svc.Report(r.Context(), actor, id, req.Status, req.Note)
		if err != nil {
			writePickupError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toPickupStatusJSON(e))
	}
}

// pickupAction melayani POST /api/residents/{id}/pickup/claim, /complete,
// dan /release.
func pickupAction(action func(context.Context, auth.User, int64) (pickup.Entry, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := residentID(w, r)
		if !ok {
			return
		}
		actor, _ := auth.UserFrom(r.Context())
		e, err := action(r.Context(), actor, id)
		if err != nil {
			writePickupError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, toPickupStatusJSON(e))
	}
}

func pickupDisabled(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusServiceUnavailable, "database_disabled", "server berjalan tanpa database")
}
