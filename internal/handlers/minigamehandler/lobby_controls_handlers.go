package minigamehandler

import (
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/CodeAndCafe/cnc-mini-games-api/internal/apperr"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/minigame/monopoly"
	mgmodel "github.com/CodeAndCafe/cnc-mini-games-api/internal/models/minigame"
	"github.com/CodeAndCafe/cnc-mini-games-api/internal/state"
)

const (
	maxRoomPasswordRunes = 16
	defaultKickReasonVi  = "Chủ phòng đã mời bạn rời phòng"
	wrongRoomPasswordMsg = "Mật khẩu phòng không đúng"
	quickJoinNotFoundMsg = "Hiện chưa có phòng công khai đang chờ"
)

type lobbyErrorBody struct {
	Error   string `json:"error"`
	Message string `json:"message"`
	Status  int    `json:"status"`
}

func writeLobbyErrorJSON(w http.ResponseWriter, status int, msg string) {
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, status, lobbyErrorBody{
		Error:   msg,
		Message: msg,
		Status:  status,
	})
}

func sanitizeRoomPassword(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range trimmed {
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= maxRoomPasswordRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func checkRoomPasswordLocked(roomPassword, inputPassword string) bool {
	if roomPassword == "" {
		return true
	}
	return sanitizeRoomPassword(inputPassword) == roomPassword
}

func applyRoomPasswordConfig(dst *string, password *string, clearPassword bool) {
	if dst == nil {
		return
	}
	if clearPassword {
		*dst = ""
		return
	}
	if password != nil {
		if cleaned := sanitizeRoomPassword(*password); cleaned != "" {
			*dst = cleaned
		}
	}
}

func applyHostLobbyFields(
	nameDst *string,
	isPrivateDst *bool,
	passwordDst *string,
	maxPlayersDst *int,
	currentPlayers, minP, maxP int,
	name *string,
	isPrivate *bool,
	password *string,
	clearPassword bool,
	maxPlayers *int,
) {
	if nameDst != nil && name != nil {
		if cleaned := mgmodel.SanitizeGuestDisplayName(*name); cleaned != "" {
			*nameDst = cleaned
		}
	}
	if isPrivateDst != nil && isPrivate != nil {
		*isPrivateDst = *isPrivate
	}
	applyRoomPasswordConfig(passwordDst, password, clearPassword)
	if maxPlayersDst != nil && maxPlayers != nil {
		mp := *maxPlayers
		if mp < minP {
			mp = minP
		}
		if mp > maxP {
			mp = maxP
		}
		if mp < currentPlayers {
			mp = currentPlayers
		}
		*maxPlayersDst = mp
	}
}

func decodeOptionalJSON[T any](r *http.Request) (T, *apperr.AppError) {
	var zero T
	if r == nil || r.Body == nil || r.Body == http.NoBody || r.ContentLength == 0 {
		return zero, nil
	}
	return apperr.DecodeAppJSON[T](r)
}

func registerLobbyControlRoutes(mux routeRegistrar, st *state.AppState) {
	mux.HandleFunc("GET /api/minigames/lobby", func(w http.ResponseWriter, r *http.Request) {
		getArcadeLobbySummary(w, r, st)
	})

	// 1-click quick-join across all 8 games
	mux.HandleFunc("POST /api/minigames/monopoly/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinMonopolyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinGunnyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/uno/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinUnoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/kittens/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinKittensRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinBomberRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinLudoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinBauCuaRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/quick-join", func(w http.ResponseWriter, r *http.Request) {
		quickJoinSkyGardenRoom(w, r, st)
	})

	// Interactive ready toggle (Bau Cua already registers its own /ready route)
	mux.HandleFunc("POST /api/minigames/monopoly/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readyMonopolyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readyGunnyRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/uno/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readyUnoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/kittens/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readyKittensRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readyBomberRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readyLudoRoom(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/ready", func(w http.ResponseWriter, r *http.Request) {
		readySkyGardenRoom(w, r, st)
	})

	// Host kick player across all 8 games
	mux.HandleFunc("POST /api/minigames/monopoly/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickMonopolyRoomPlayer(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickGunnyRoomPlayer(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/uno/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickUnoRoomPlayer(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/kittens/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickKittensRoomPlayer(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/bomber/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickBomberRoomPlayer(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/ludo/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickLudoRoomPlayer(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/baucua/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickBauCuaRoomPlayer(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/skygarden/rooms/{id}/kick", func(w http.ResponseWriter, r *http.Request) {
		kickSkyGardenRoomPlayer(w, r, st)
	})

	// Waiting-room config for Monopoly & Gunny alias
	mux.HandleFunc("POST /api/minigames/monopoly/rooms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		updateMonopolyRoomConfig(w, r, st)
	})
	mux.HandleFunc("POST /api/minigames/gunny/rooms/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		updateGunnyLoadout(w, r, st)
	})
}

type readyToggleRequest struct {
	Ready *bool `json:"ready,omitempty"`
}

type kickRoomPlayerRequest struct {
	ActorID  string `json:"actorId,omitempty"`
	PlayerID string `json:"playerId,omitempty"`
}

func (k kickRoomPlayerRequest) targetID() string {
	if s := strings.TrimSpace(k.ActorID); s != "" {
		return s
	}
	return strings.TrimSpace(k.PlayerID)
}

// --- Interactive Ready Toggle (Generic Helper + 6 Games; Bau Cua uses readyBauCuaRoom) ---

func handleReadyManagedRoom[R managedRoom, S any](
	w http.ResponseWriter,
	r *http.Request,
	st *state.AppState,
	rateLimitScope string,
	notFoundMsg string,
	eventKind string,
	idx *roomIndex[R],
	setReadyLocked func(rm R, callerID string, ready *bool) bool,
	snapshotFn func(rm R, callerID string) S,
) {
	if !allowLimit(w, r, st, rateLimitScope, 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := decodeOptionalJSON[readyToggleRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	rm, found := idx.get(r.PathValue("id"))
	if !found {
		apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
		return
	}
	callerID := ident.PlayerID.String()
	now := time.Now().UTC()

	rm.lock()
	if rm.isClosedLocked() {
		rm.unlock()
		apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
		return
	}
	if rm.statusLocked() != "waiting" {
		rm.unlock()
		apperr.StatusMessage(http.StatusConflict, "Chỉ có thể đổi trạng thái sẵn sàng trong phòng chờ").WriteResponse(w)
		return
	}
	if !setReadyLocked(rm, callerID, body.Ready) {
		rm.unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không có mặt trong phòng chờ này").WriteResponse(w)
		return
	}
	touchManagedSeatedPlayerLocked(rm, callerID, now)
	ver := rm.bumpVersionAndTouchLocked(now)
	roomID := rm.id()
	snap := snapshotFn(rm, callerID)
	rm.unlock()

	publishMinigameWakeup(st, roomID, ver, eventKind, "")
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, struct {
		Room S `json:"room"`
	}{Room: snap})
}

func readyMonopolyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleReadyManagedRoom(w, r, st, "mg:room:ready", "Không tìm thấy phòng chơi", "state_update",
		&managerForState(st).roomIndex,
		func(rm *monopolyRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && rm.Players[i].PlayerType != monopoly.PlayerTypeBot {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					return true
				}
			}
			return false
		},
		func(rm *monopolyRoom, callerID string) RoomSnapshotDTO { return rm.snapshotLockedFor(callerID) },
	)
}

func readyGunnyRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleReadyManagedRoom(w, r, st, "mg:gunny:room:ready", "Không tìm thấy phòng chơi Gunny", "state_update",
		&gunnyManagerForState(st).roomIndex,
		func(rm *gunnyRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && !rm.Players[i].IsBot {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					return true
				}
			}
			return false
		},
		func(rm *gunnyRoom, callerID string) GunnyRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func readyUnoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleReadyManagedRoom(w, r, st, "mg:uno:room:ready", "Không tìm thấy phòng chơi UNO", "state_changed",
		&unoManagerForState(st).roomIndex,
		func(rm *unoRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && !rm.Players[i].IsAI {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					return true
				}
			}
			return false
		},
		func(rm *unoRoom, callerID string) UnoRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func readyKittensRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleReadyManagedRoom(w, r, st, "mg:kittens:room:ready", "Không tìm thấy phòng chơi Mèo Nổ", "state_changed",
		&kittensManagerForState(st).roomIndex,
		func(rm *kittensRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && !rm.Players[i].IsAI {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					return true
				}
			}
			return false
		},
		func(rm *kittensRoom, callerID string) KittensRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func readyBomberRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleReadyManagedRoom(w, r, st, "mg:bomber:room:ready", "Không tìm thấy phòng chơi Đặt Boom", "state_update",
		&bomberManagerForState(st).roomIndex,
		func(rm *bomberRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && !rm.Players[i].IsBot {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					return true
				}
			}
			return false
		},
		func(rm *bomberRoom, callerID string) BomberRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func readyLudoRoom(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleReadyManagedRoom(w, r, st, "mg:ludo:room:ready", "Không tìm thấy phòng chơi Cờ Cá Ngựa", "state_update",
		&ludoManagerForState(st).roomIndex,
		func(rm *ludoRoom, callerID string, ready *bool) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == callerID && !rm.Players[i].IsBot {
					if ready != nil {
						rm.Players[i].Ready = *ready
					} else {
						rm.Players[i].Ready = !rm.Players[i].Ready
					}
					return true
				}
			}
			return false
		},
		func(rm *ludoRoom, callerID string) LudoRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

// --- Host Kick Player (All 7 Games) ---

func handleKickManagedRoom[R managedRoom, S any](
	w http.ResponseWriter,
	r *http.Request,
	st *state.AppState,
	rateLimitScope string,
	notFoundMsg string,
	idx *roomIndex[R],
	removeTargetLocked func(rm R, targetID string) bool,
	snapshotFn func(rm R, callerID string) S,
) {
	if !allowLimit(w, r, st, rateLimitScope, 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[kickRoomPlayerRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	targetID := body.targetID()
	if targetID == "" {
		apperr.StatusMessage(http.StatusBadRequest, "Thiếu thông tin người chơi cần mời ra").WriteResponse(w)
		return
	}
	rm, found := idx.get(r.PathValue("id"))
	if !found {
		apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.lock()
	if rm.isClosedLocked() {
		rm.unlock()
		apperr.StatusMessage(http.StatusNotFound, notFoundMsg).WriteResponse(w)
		return
	}
	if rm.hostIDLocked() != callerID {
		rm.unlock()
		apperr.StatusMessage(http.StatusForbidden, "Chỉ chủ phòng mới có quyền mời người chơi rời phòng").WriteResponse(w)
		return
	}
	if rm.statusLocked() != "waiting" {
		rm.unlock()
		apperr.StatusMessage(http.StatusConflict, "Chỉ có thể mời người chơi rời phòng khi đang ở phòng chờ").WriteResponse(w)
		return
	}
	if targetID == callerID {
		rm.unlock()
		apperr.StatusMessage(http.StatusBadRequest, "Chủ phòng không thể tự mời mình rời phòng").WriteResponse(w)
		return
	}
	if !removeTargetLocked(rm, targetID) {
		rm.unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy người chơi này trong phòng").WriteResponse(w)
		return
	}
	rm.presenceLocked().remove(targetID)
	rm.presenceLocked().touch(callerID, now)
	ver := rm.bumpVersionAndTouchLocked(now)
	roomID := rm.id()
	snap := snapshotFn(rm, callerID)
	rm.unlock()

	publishMinigameRoomKicked(st, roomID, ver, targetID, defaultKickReasonVi)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, struct {
		Room S `json:"room"`
	}{Room: snap})
}

func kickMonopolyRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:room:kick", "Không tìm thấy phòng chơi",
		&managerForState(st).roomIndex,
		func(rm *monopolyRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					return true
				}
			}
			return false
		},
		func(rm *monopolyRoom, callerID string) RoomSnapshotDTO { return rm.snapshotLockedFor(callerID) },
	)
}

func kickGunnyRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:gunny:room:kick", "Không tìm thấy phòng chơi Gunny",
		&gunnyManagerForState(st).roomIndex,
		func(rm *gunnyRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					return true
				}
			}
			return false
		},
		func(rm *gunnyRoom, callerID string) GunnyRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func kickUnoRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:uno:room:kick", "Không tìm thấy phòng chơi UNO",
		&unoManagerForState(st).roomIndex,
		func(rm *unoRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					for j := range rm.Players {
						rm.Players[j].SeatIndex = j
					}
					return true
				}
			}
			return false
		},
		func(rm *unoRoom, callerID string) UnoRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func kickKittensRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:kittens:room:kick", "Không tìm thấy phòng chơi Mèo Nổ",
		&kittensManagerForState(st).roomIndex,
		func(rm *kittensRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					for j := range rm.Players {
						rm.Players[j].SeatIndex = j
					}
					return true
				}
			}
			return false
		},
		func(rm *kittensRoom, callerID string) KittensRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func kickBomberRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:bomber:room:kick", "Không tìm thấy phòng chơi Đặt Boom",
		&bomberManagerForState(st).roomIndex,
		func(rm *bomberRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					for j := range rm.Players {
						rm.Players[j].SeatIndex = j
					}
					return true
				}
			}
			return false
		},
		func(rm *bomberRoom, callerID string) BomberRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func kickLudoRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:ludo:room:kick", "Không tìm thấy phòng chơi Cờ Cá Ngựa",
		&ludoManagerForState(st).roomIndex,
		func(rm *ludoRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					reassignLudoSeatColorsLocked(rm)
					return true
				}
			}
			return false
		},
		func(rm *ludoRoom, callerID string) LudoRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

func kickBauCuaRoomPlayer(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	handleKickManagedRoom(w, r, st, "mg:baucua:room:kick", "Không tìm thấy phòng chơi Bầu Cua 3D",
		&bauCuaManagerForState(st).roomIndex,
		func(rm *bauCuaRoom, targetID string) bool {
			for i := range rm.Players {
				if rm.Players[i].ID == targetID {
					rm.Players = append(rm.Players[:i], rm.Players[i+1:]...)
					for j := range rm.Players {
						rm.Players[j].SeatIndex = j
					}
					return true
				}
			}
			return false
		},
		func(rm *bauCuaRoom, callerID string) BauCuaRoomSnapshotDTO { return rm.snapshotLocked(callerID) },
	)
}

// --- Monopoly Waiting-Room Config ---

type configMonopolyRoomRequest struct {
	Name          *string                   `json:"name,omitempty"`
	Mode          string                    `json:"mode,omitempty"`
	MaxPlayers    *int                      `json:"maxPlayers,omitempty"`
	IsPrivate     *bool                     `json:"isPrivate,omitempty"`
	Password      *string                   `json:"password,omitempty"`
	ClearPassword bool                      `json:"clearPassword,omitempty"`
	BotDifficulty string                    `json:"botDifficulty,omitempty"`
	Rules         *monopoly.GameRulesConfig `json:"rules,omitempty"`
	TokenID       string                    `json:"tokenId,omitempty"`
	Ready         *bool                     `json:"ready,omitempty"`
}

// POST /api/minigames/monopoly/rooms/{id}/config
func updateMonopolyRoomConfig(w http.ResponseWriter, r *http.Request, st *state.AppState) {
	if !allowLimit(w, r, st, "mg:room:config", 60, time.Minute) {
		return
	}
	ident, ok := requireCallerIdentity(w, r, st)
	if !ok {
		return
	}
	body, appErr := apperr.DecodeAppJSON[configMonopolyRoomRequest](r)
	if appErr != nil {
		appErr.WriteResponse(w)
		return
	}
	rm := managerForState(st).getRoom(r.PathValue("id"))
	if rm == nil {
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
		return
	}

	callerID := ident.PlayerID.String()
	now := time.Now().UTC()
	rm.mu.Lock()
	if rm.closed {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusNotFound, "Không tìm thấy phòng chơi").WriteResponse(w)
		return
	}
	if rm.Status != "waiting" {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusConflict, "Không thể đổi cấu hình khi ván đấu đã bắt đầu").WriteResponse(w)
		return
	}
	seatIdx := -1
	for i := range rm.Players {
		if rm.Players[i].ID == callerID && rm.Players[i].PlayerType != monopoly.PlayerTypeBot {
			seatIdx = i
			break
		}
	}
	if seatIdx < 0 {
		rm.mu.Unlock()
		apperr.StatusMessage(http.StatusForbidden, "Bạn không ở trong phòng chơi này").WriteResponse(w)
		return
	}
	rm.touchSeatedPlayerLocked(callerID, now)

	// Any seated player can update own token (if unused) and ready status.
	if tokRaw := strings.ToLower(strings.TrimSpace(body.TokenID)); tokRaw != "" {
		cand := monopoly.TokenID(tokRaw)
		if monopoly.IsValidTokenID(cand) {
			inUse := false
			for i := range rm.Players {
				if i != seatIdx && rm.Players[i].TokenID == cand {
					inUse = true
					break
				}
			}
			if !inUse {
				rm.Players[seatIdx].TokenID = cand
			}
		}
	}
	if body.Ready != nil {
		rm.Players[seatIdx].Ready = *body.Ready
	}

	// Host-only lobby settings.
	if rm.HostPlayerID == callerID {
		applyHostLobbyFields(
			&rm.Name, &rm.IsPrivate, &rm.Password, &rm.MaxPlayers,
			len(rm.Players), monopoly.MinPlayers, monopoly.MaxPlayers,
			body.Name, body.IsPrivate, body.Password, body.ClearPassword, body.MaxPlayers,
		)
		switch strings.ToLower(strings.TrimSpace(body.Mode)) {
		case "online", "online_pvp", "multiplayer":
			rm.Mode = monopoly.ModeOnline
			rm.WireMode = "online_pvp"
		case "online_mixed":
			rm.Mode = monopoly.ModeOnline
			rm.WireMode = "online_mixed"
		}
		if dRaw := strings.ToLower(strings.TrimSpace(body.BotDifficulty)); dRaw != "" {
			d := monopoly.BotDifficulty(dRaw)
			if d == monopoly.BotEasy || d == monopoly.BotMedium || d == monopoly.BotHard {
				rm.BotDifficulty = d
			}
		}
		if body.Rules != nil {
			rm.Rules = body.Rules.Normalize()
		}
	}

	rm.bumpVersionAndTouchLocked(now)
	snap := rm.snapshotLockedFor(callerID)
	rm.mu.Unlock()

	publishRoomUpdate(st, snap)
	apperr.SetCacheControl(w, apperr.CacheControlPrivateNoStore)
	apperr.WriteExpressJSON(w, http.StatusOK, roomEnvelopeResponse{Room: snap})
}
