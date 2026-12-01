package rooms

import (
	"fmt"
	"sync"

	"gophers/network"
)

type managedRoom struct {
	internalID int
	relNum     int
	room       *Room
}

// Manager creates and tracks active game rooms, keeping up to 8 players per room.
type Manager struct {
	mu             sync.Mutex
	rooms          []*managedRoom
	nextInternalID int
	onPlayerFinish func(userID int64, isFirstPlace bool)
}

// NewManager initializes an empty room Manager.
func NewManager() *Manager {
	return &Manager{}
}

// SetOnPlayerFinish registers a callback invoked when a player finishes a round.
func (m *Manager) SetOnPlayerFinish(fn func(userID int64, isFirstPlace bool)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onPlayerFinish = fn
}

// JoinGuest places a player into the first room with open capacity,
// or creates a new room. Active rooms are always numbered 1..N.
//
// The manager lock ensures two simultaneous connections from the same
// account cannot both pass the duplicate-account check.
func (m *Manager) JoinGuest(
	c *network.Client,
	username, furColor string,
) (network.RoomHandle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.pruneClosedRoomsLocked() {
		m.relabelRoomsLocked()
	}

	// Check every active room before allowing this account to join.
	for _, mr := range m.rooms {
		if mr.room.HasUser(c.UserID) {
			return nil, fmt.Errorf(
				"user %d already has an active game connection",
				c.UserID,
			)
		}
	}

	// Try to join an existing room (lowest relative room number first).
	for _, mr := range m.rooms {
		if mr.room.TryJoin(c, username, furColor) {
			return mr.room, nil
		}
	}

	// No existing room has capacity, so create a new one with the next relative number.
	m.nextInternalID++
	internalID := m.nextInternalID
	relNum := len(m.rooms) + 1

	roomID := fmt.Sprintf("room-%d", relNum)
	roomName := fmt.Sprintf("Room %d", relNum)

	room := newRoom(internalID, roomID, roomName, m.removeRoom, m.onPlayerFinish)
	m.rooms = append(m.rooms, &managedRoom{
		internalID: internalID,
		relNum:     relNum,
		room:       room,
	})

	go room.Run()

	if !room.TryJoin(c, username, furColor) {
		return nil, fmt.Errorf("failed to join newly created room %s", roomID)
	}

	return room, nil
}

func (m *Manager) removeRoom(internalID int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	removed := false
	for i, mr := range m.rooms {
		if mr.internalID == internalID {
			m.rooms = append(m.rooms[:i], m.rooms[i+1:]...)
			removed = true
			break
		}
	}

	if m.pruneClosedRoomsLocked() || removed {
		m.relabelRoomsLocked()
	}
}

func (m *Manager) pruneClosedRoomsLocked() bool {
	if len(m.rooms) == 0 {
		return false
	}

	kept := m.rooms[:0]
	pruned := false
	for _, mr := range m.rooms {
		if mr.room.IsClosed() {
			pruned = true
			continue
		}
		kept = append(kept, mr)
	}
	m.rooms = kept
	return pruned
}

func (m *Manager) relabelRoomsLocked() {
	for i, mr := range m.rooms {
		relNum := i + 1
		if mr.relNum != relNum {
			mr.relNum = relNum
			mr.room.UpdateIdentity(
				fmt.Sprintf("room-%d", relNum),
				fmt.Sprintf("Room %d", relNum),
			)
		}
	}
}
