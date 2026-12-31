package minigamehandler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/skygarden"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

func loadOrCreateCallerGardenLocked(
	ctx context.Context,
	st *state.AppState,
	mgr *SkyGardenRoomManager,
	ident *CallerIdentity,
	nowSec int64,
) (*skygarden.GardenState, *apperr.AppError) {
	key := ident.PlayerType + ":" + ident.PlayerID.String()
	if st != nil && st.DB != nil {
		doc, appErr := mgmodel.LoadSkyGardenState(ctx, st.DB, ident.PlayerType, ident.PlayerID)
		if appErr != nil {
			return nil, appErr
		}
		if doc != nil && len(doc.StateJSON) > 2 {
			var g skygarden.GardenState
			if err := json.Unmarshal(doc.StateJSON, &g); err == nil && skygarden.HydrateGardenState(&g) {
				g.OwnerName = ident.DisplayName
				skygarden.AdvanceGarden(&g, g.LastTickSec, nowSec)
				return &g, nil
			}
		}
		fresh := skygarden.NewGarden(ident.PlayerID.String(), ident.DisplayName, skygarden.ModeZenGarden, 0, nowSec)
		if saveErr := saveGardenLocked(ctx, st, mgr, ident.PlayerType, ident.PlayerID, ident.AvatarSeed, fresh); saveErr != nil {
			return nil, saveErr
		}
		return fresh, nil
	}

	if rec, ok := mgr.memGardens[key]; ok && rec != nil && rec.Garden != nil && skygarden.HydrateGardenState(rec.Garden) {
		rec.Garden.OwnerName = ident.DisplayName
		skygarden.AdvanceGarden(rec.Garden, rec.Garden.LastTickSec, nowSec)
		rec.UpdatedAt = time.Unix(nowSec, 0).UTC()
		return rec.Garden, nil
	}
	fresh := skygarden.NewGarden(ident.PlayerID.String(), ident.DisplayName, skygarden.ModeZenGarden, 0, nowSec)
	mgr.memGardens[key] = &memSkyGardenRecord{
		PlayerType: ident.PlayerType,
		PlayerID:   ident.PlayerID,
		AvatarSeed: ident.AvatarSeed,
		Garden:     fresh,
		UpdatedAt:  time.Unix(nowSec, 0).UTC(),
	}
	return fresh, nil
}

func saveGardenLocked(
	ctx context.Context,
	st *state.AppState,
	mgr *SkyGardenRoomManager,
	playerType string,
	playerID uuid.UUID,
	avatarSeed string,
	g *skygarden.GardenState,
) *apperr.AppError {
	if g == nil {
		return nil
	}
	if st != nil && st.DB != nil {
		raw, err := json.Marshal(g)
		if err != nil {
			return apperr.FromError(err)
		}
		return mgmodel.UpsertSkyGardenState(ctx, st.DB, mgmodel.SkyGardenStoredGarden{
			PlayerType:      playerType,
			PlayerID:        playerID,
			DisplayName:     g.OwnerName,
			AvatarSeed:      avatarSeed,
			Level:           g.Level,
			UnlockedTiers:   g.UnlockedTiers,
			ProsperityScore: g.ProsperityScore,
			StateJSON:       raw,
		})
	}
	key := playerType + ":" + playerID.String()
	mgr.memGardens[key] = &memSkyGardenRecord{
		PlayerType: playerType,
		PlayerID:   playerID,
		AvatarSeed: avatarSeed,
		Garden:     g,
		UpdatedAt:  mgr.nowUTC(),
	}
	return nil
}

func loadNeighborGardenLocked(
	ctx context.Context,
	st *state.AppState,
	mgr *SkyGardenRoomManager,
	targetID string,
	nowSec int64,
) (g *skygarden.GardenState, isNPC bool, playerType string, playerUUID uuid.UUID, avatarSeed string, appErr *apperr.AppError) {
	if skygarden.IsNPCNeighbor(targetID) {
		if existing, ok := mgr.memNPCGardens[targetID]; ok && existing != nil {
			skygarden.AdvanceGarden(existing, existing.LastTickSec, nowSec)
			for _, spec := range skygarden.NPCNeighbors {
				if spec.TargetID == targetID {
					return existing, true, "", uuid.Nil, spec.AvatarSeed, nil
				}
			}
		}
		built, ok := skygarden.BuildNPCGarden(targetID, nowSec)
		if !ok {
			return nil, false, "", uuid.Nil, "", apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy khu vườn hàng xóm")
		}
		mgr.memNPCGardens[targetID] = built
		for _, spec := range skygarden.NPCNeighbors {
			if spec.TargetID == targetID {
				return built, true, "", uuid.Nil, spec.AvatarSeed, nil
			}
		}
		return built, true, "", uuid.Nil, "", nil
	}

	uid, err := uuid.Parse(targetID)
	if err != nil || uid == uuid.Nil {
		return nil, false, "", uuid.Nil, "", apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy khu vườn hàng xóm")
	}

	if st != nil && st.DB != nil {
		doc, loadErr := mgmodel.FindSkyGardenByPlayerID(ctx, st.DB, uid)
		if loadErr != nil {
			return nil, false, "", uuid.Nil, "", loadErr
		}
		if doc == nil {
			return nil, false, "", uuid.Nil, "", apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy khu vườn hàng xóm")
		}
		var parsed skygarden.GardenState
		if uErr := json.Unmarshal(doc.StateJSON, &parsed); uErr != nil || !skygarden.HydrateGardenState(&parsed) {
			return nil, false, "", uuid.Nil, "", apperr.StatusMessage(http.StatusNotFound, "Khu vườn hàng xóm chưa sẵn sàng")
		}
		skygarden.AdvanceGarden(&parsed, parsed.LastTickSec, nowSec)
		return &parsed, false, doc.PlayerType, doc.PlayerID, doc.AvatarSeed, nil
	}

	for _, rec := range mgr.memGardens {
		if rec != nil && rec.PlayerID == uid && rec.Garden != nil && skygarden.HydrateGardenState(rec.Garden) {
			skygarden.AdvanceGarden(rec.Garden, rec.Garden.LastTickSec, nowSec)
			return rec.Garden, false, rec.PlayerType, rec.PlayerID, rec.AvatarSeed, nil
		}
	}
	return nil, false, "", uuid.Nil, "", apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy khu vườn hàng xóm")
}

func mapSkyGardenEngineError(err error) *apperr.AppError {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, skygarden.ErrMatchFinished), errors.Is(err, skygarden.ErrAlreadyStealLocked), errors.Is(err, skygarden.ErrAlreadyClaimed), errors.Is(err, skygarden.ErrMachineBusy):
		return apperr.StatusMessage(http.StatusConflict, err.Error())
	default:
		return apperr.StatusMessage(http.StatusBadRequest, err.Error())
	}
}

// GET /api/minigames/skygarden/garden
func getSkyGarden(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:garden:get", 120, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	mgr := skyGardenManagerForState(st)
	nowSec := mgr.nowUTC().Unix()

	mgr.gardenMu.Lock()
	g, appErr := loadOrCreateCallerGardenLocked(r.Context(), st, mgr, ident, nowSec)
	if appErr != nil {
		mgr.gardenMu.Unlock()
		appErr.WriteResponse(w)
		return
	}
	snap := g.Clone()
	mgr.gardenMu.Unlock()

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenGardenResponse{
		Garden:       snap,
		MarketPrices: skygarden.MarketPricesAt(snap.GardenSeed, nowSec),
		HotDealItems: skygarden.MarketHotDealsAt(snap.GardenSeed, nowSec),
		ServerNowSec: nowSec,
	})
}

const maxSkyGardenReplaySec = 3 * 24 * 60 * 60

// skyGardenActionTime returns when an action takes effect. Actions made while disconnected are
// replayed at their own time, so seeds planted offline grow as they did on the player's screen.
// The engine never goes back before the garden's last tick, so this grants no extra time.
func skyGardenActionTime(atSec, nowSec int64) int64 {
	if atSec <= 0 || atSec >= nowSec {
		return nowSec
	}
	return max(atSec, nowSec-maxSkyGardenReplaySec)
}

// POST /api/minigames/skygarden/garden/action
func postSkyGardenAction(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:garden:action", 180, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[skygarden.GardenActionPayload](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}

	mgr := skyGardenManagerForState(st)
	nowSec := mgr.nowUTC().Unix()
	atSec := skyGardenActionTime(body.AtSec, nowSec)

	mgr.gardenMu.Lock()
	g, loadErr := loadOrCreateCallerGardenLocked(r.Context(), st, mgr, ident, atSec)
	if loadErr != nil {
		mgr.gardenMu.Unlock()
		loadErr.WriteResponse(w)
		return
	}
	res, err := skygarden.ApplyAction(g, body, atSec)
	if err != nil {
		mgr.gardenMu.Unlock()
		mapSkyGardenEngineError(err).WriteResponse(w)
		return
	}
	if !res.Deduplicated {
		if saveErr := saveGardenLocked(r.Context(), st, mgr, ident.PlayerType, ident.PlayerID, ident.AvatarSeed, g); saveErr != nil {
			mgr.gardenMu.Unlock()
			saveErr.WriteResponse(w)
			return
		}
	}
	snap := g.Clone()
	mgr.gardenMu.Unlock()
	skygarden.AdvanceGarden(snap, snap.LastTickSec, nowSec)

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenGardenActionResponse{
		Garden:       snap,
		Result:       res,
		MarketPrices: skygarden.MarketPricesAt(snap.GardenSeed, nowSec),
		HotDealItems: skygarden.MarketHotDealsAt(snap.GardenSeed, nowSec),
		ServerNowSec: nowSec,
	})
}

// GET /api/minigames/skygarden/neighbors
func listSkyGardenNeighbors(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:neighbors:list", 120, time.Minute) {
		return
	}
	ident, appErr := resolveCallerIdentity(r, st, false)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	callerID := uuid.Nil
	if ident != nil {
		callerID = ident.PlayerID
	}

	mgr := skyGardenManagerForState(st)
	nowSec := mgr.nowUTC().Unix()
	out := make([]skygarden.NeighborSummary, 0, 16)

	mgr.gardenMu.Lock()
	// 1. Always include the 4 NPC neighbors.
	for _, spec := range skygarden.NPCNeighbors {
		g, _, _, _, _, _ := loadNeighborGardenLocked(r.Context(), st, mgr, spec.TargetID, nowSec)
		if g != nil {
			out = append(out, skygarden.SummarizeNeighbor(g, true, spec.AvatarSeed))
		}
	}
	// 2. Append online real players' gardens.
	if st != nil && st.DB != nil {
		docs, qErr := mgmodel.ListOnlineSkyGardens(r.Context(), st.DB, callerID, 12)
		if qErr == nil {
			for _, d := range docs {
				var parsed skygarden.GardenState
				if json.Unmarshal(d.StateJSON, &parsed) == nil && skygarden.HydrateGardenState(&parsed) {
					skygarden.AdvanceGarden(&parsed, parsed.LastTickSec, nowSec)
					out = append(out, skygarden.SummarizeNeighbor(&parsed, false, d.AvatarSeed))
				}
			}
		}
	} else {
		for _, rec := range mgr.memGardens {
			if rec == nil || rec.Garden == nil || rec.PlayerID == callerID {
				continue
			}
			skygarden.AdvanceGarden(rec.Garden, rec.Garden.LastTickSec, nowSec)
			out = append(out, skygarden.SummarizeNeighbor(rec.Garden, false, rec.AvatarSeed))
		}
	}
	mgr.gardenMu.Unlock()

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenNeighborsResponse{
		Neighbors:    out,
		ServerNowSec: nowSec,
	})
}

// GET /api/minigames/skygarden/neighbors/{targetId}
func getSkyGardenNeighbor(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:neighbors:get", 120, time.Minute) {
		return
	}
	targetID := strings.TrimSpace(r.PathValue("targetId"))
	mgr := skyGardenManagerForState(st)
	nowSec := mgr.nowUTC().Unix()

	mgr.gardenMu.Lock()
	g, isNPC, _, _, avatarSeed, loadErr := loadNeighborGardenLocked(r.Context(), st, mgr, targetID, nowSec)
	if loadErr != nil {
		mgr.gardenMu.Unlock()
		loadErr.WriteResponse(w)
		return
	}
	summary := skygarden.SummarizeNeighbor(g, isNPC, avatarSeed)
	snap := g.Clone()
	mgr.gardenMu.Unlock()

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenNeighborDetailResponse{
		Summary:      summary,
		Garden:       snap,
		ServerNowSec: nowSec,
	})
}

// POST /api/minigames/skygarden/neighbors/{targetId}/interact
func interactSkyGardenNeighbor(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:skygarden:neighbors:interact", 120, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[skygarden.NeighborInteractPayload](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	targetID := strings.TrimSpace(r.PathValue("targetId"))
	mgr := skyGardenManagerForState(st)
	nowSec := mgr.nowUTC().Unix()

	mgr.gardenMu.Lock()
	visitor, vErr := loadOrCreateCallerGardenLocked(r.Context(), st, mgr, ident, nowSec)
	if vErr != nil {
		mgr.gardenMu.Unlock()
		vErr.WriteResponse(w)
		return
	}
	target, isNPC, targetType, targetUUID, targetSeed, tErr := loadNeighborGardenLocked(r.Context(), st, mgr, targetID, nowSec)
	if tErr != nil {
		mgr.gardenMu.Unlock()
		tErr.WriteResponse(w)
		return
	}
	res, err := skygarden.InteractNeighbor(visitor, target, body, nowSec)
	if err != nil {
		mgr.gardenMu.Unlock()
		mapSkyGardenEngineError(err).WriteResponse(w)
		return
	}
	if !res.Deduplicated {
		if saveErr := saveGardenLocked(r.Context(), st, mgr, ident.PlayerType, ident.PlayerID, ident.AvatarSeed, visitor); saveErr != nil {
			mgr.gardenMu.Unlock()
			saveErr.WriteResponse(w)
			return
		}
		if !isNPC && targetUUID != uuid.Nil {
			_ = saveGardenLocked(r.Context(), st, mgr, targetType, targetUUID, targetSeed, target)
		}
	}
	vSnap := visitor.Clone()
	tSnap := target.Clone()
	mgr.gardenMu.Unlock()

	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, skyGardenNeighborInteractResponse{
		Result:         res,
		VisitorGarden:  vSnap,
		NeighborGarden: tSnap,
		ServerNowSec:   nowSec,
	})
}
