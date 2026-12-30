package minigamehandler

import "time"

// Unified disconnect-reclaim and finished-room departure helpers for Gunny, UNO,
// Exploding Kittens, Bomber, Ludo, and Bau Cua (matching Monopoly's reclaim flow).

// --- Monopoly finished-room departure helper ---

func (rm *monopolyRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}

// --- Gunny disconnect-reclaim & finished-room departure ---

func (rm *gunnyRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *gunnyRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].IsBot = false
			rm.Players[i].PlayerType = origType
			rm.Players[i].BotDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			break
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Actors {
			if rm.Game.Actors[j].ID == playerID {
				rm.Game.Actors[j].IsBot = false
				rm.Game.Actors[j].PlayerType = origType
				rm.Game.Actors[j].BotDifficulty = ""
				break
			}
		}
	}
	if rm.HostActorID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	return true
}

func (rm *gunnyRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}

// --- UNO disconnect-reclaim & finished-room departure ---

func (rm *unoRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *unoRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].IsAI = false
			rm.Players[i].PlayerType = origType
			rm.Players[i].AIDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			break
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == playerID {
				rm.Game.Players[j].IsAI = false
				rm.Game.Players[j].PlayerType = origType
				rm.Game.Players[j].AIDifficulty = ""
				break
			}
		}
	}
	if rm.HostActorID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	return true
}

func (rm *unoRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}

// --- Exploding Kittens disconnect-reclaim & finished-room departure ---

func (rm *kittensRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *kittensRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].IsAI = false
			rm.Players[i].PlayerType = origType
			rm.Players[i].AIDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			break
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == playerID {
				rm.Game.Players[j].IsAI = false
				rm.Game.Players[j].PlayerType = origType
				rm.Game.Players[j].AIDifficulty = ""
				break
			}
		}
	}
	if rm.HostActorID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	return true
}

func (rm *kittensRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}

// --- Bomber disconnect-reclaim & finished-room departure ---

func (rm *bomberRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *bomberRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].IsBot = false
			rm.Players[i].PlayerType = origType
			rm.Players[i].BotDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			break
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == playerID {
				rm.Game.Players[j].IsBot = false
				rm.Game.Players[j].PlayerType = origType
				rm.Game.Players[j].BotDifficulty = ""
				break
			}
		}
	}
	if rm.HostActorID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	return true
}

func (rm *bomberRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}

// --- Ludo disconnect-reclaim & finished-room departure ---

func (rm *ludoRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *ludoRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].IsBot = false
			rm.Players[i].PlayerType = origType
			rm.Players[i].BotDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			break
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == playerID {
				rm.Game.Players[j].IsBot = false
				rm.Game.Players[j].PlayerType = origType
				rm.Game.Players[j].BotDifficulty = ""
				break
			}
		}
	}
	if rm.HostActorID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	return true
}

func (rm *ludoRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}

// --- Bau Cua disconnect-reclaim & finished-room departure ---

func (rm *bauCuaRoom) isDisconnectedBotTakeoverLocked(playerID string) bool {
	if playerID == "" || rm.disconnectedBotOrigin == nil {
		return false
	}
	_, ok := rm.disconnectedBotOrigin[playerID]
	return ok
}

func (rm *bauCuaRoom) reclaimDisconnectedHumanLocked(playerID string, now time.Time) bool {
	if playerID == "" || rm.closed || rm.Status != "playing" || rm.disconnectedBotOrigin == nil {
		return false
	}
	origType, ok := rm.disconnectedBotOrigin[playerID]
	if !ok {
		return false
	}
	delete(rm.disconnectedBotOrigin, playerID)
	for i := range rm.Players {
		if rm.Players[i].ID == playerID {
			rm.Players[i].IsBot = false
			rm.Players[i].PlayerType = origType
			rm.Players[i].BotDifficulty = ""
			rm.Players[i].Connected = true
			rm.Players[i].IsBotTakeover = false
			break
		}
	}
	if rm.Game != nil {
		for j := range rm.Game.Players {
			if rm.Game.Players[j].ID == playerID {
				rm.Game.Players[j].IsBot = false
				rm.Game.Players[j].PlayerType = origType
				rm.Game.Players[j].BotDifficulty = ""
				break
			}
		}
	}
	if rm.HostActorID == "" {
		rm.assignHostLocked(playerID)
	}
	rm.presence.initPlayer(playerID, now)
	rm.Version++
	rm.UpdatedAt = now
	return true
}

func (rm *bauCuaRoom) markLeftFinishedLocked(playerID string, now time.Time) {
	if playerID == "" {
		return
	}
	for i := range rm.Players {
		if rm.Players[i].ID == playerID && rm.Players[i].Connected {
			rm.Players[i].Connected = false
			break
		}
	}
	rm.presence.markLeft(playerID, now)
}
