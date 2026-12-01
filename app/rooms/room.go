package rooms

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gophers/game"
	"gophers/network"
)

const (
	MaxPlayersPerRoom    = 8
	tickInterval         = 40 * time.Millisecond
	intermissionDuration = 3 * time.Second
	firstFinishGrace     = 3 * time.Second
	spawnGracePeriod     = 1200 * time.Millisecond
	boopCooldown         = 1200 * time.Millisecond
)

var defaultWaitingDuration = 10 * time.Second

type joinRequest struct {
	client   *network.Client
	username string
	furColor string
	reply    chan bool
}

type clientAction struct {
	client *network.Client
	msg    network.ClientMessage
}

type userCheckRequest struct {
	userID int64
	reply  chan bool
}

type roomIdentity struct {
	id   string
	name string
}

// Room runs a single multiplayer game room inside its own goroutine.
type Room struct {
	internalID int
	ID         string
	Name       string

	clients   map[*network.Client]*game.Player
	joinOrder []*network.Client

	objects     map[string]game.ShamanObject
	objectOrder []string
	nextObjID   int

	currentMap      game.MapData
	lastMapID       string
	lastPlayedMapID string
	roundNumber     int
	phase           string
	waitingDuration time.Duration
	roundEndsAt     time.Time
	nextRoundAt     time.Time
	finishedCount   int
	pairCollisions  map[string]time.Time

	joinCh         chan joinRequest
	leaveCh        chan *network.Client
	msgCh          chan clientAction
	userCheckCh    chan userCheckRequest
	identityCh     chan roomIdentity
	done           chan struct{}
	onEmpty        func(internalID int)
	onPlayerFinish func(userID int64, isFirstPlace bool)
}

// NewRoom creates a new room ready to be started with `go room.Run()`.
func NewRoom(id, name string, onEmpty func(roomID string)) *Room {
	return newRoom(0, id, name, func(int) {
		if onEmpty != nil {
			onEmpty(id)
		}
	}, nil)
}

func newRoom(
	internalID int,
	id, name string,
	onEmpty func(internalID int),
	onPlayerFinish func(userID int64, isFirstPlace bool),
) *Room {
	return &Room{
		internalID:      internalID,
		ID:              id,
		Name:            name,
		clients:         make(map[*network.Client]*game.Player),
		objects:         make(map[string]game.ShamanObject),
		pairCollisions:  make(map[string]time.Time),
		waitingDuration: defaultWaitingDuration,
		joinCh:          make(chan joinRequest),
		leaveCh:         make(chan *network.Client, 16),
		msgCh:           make(chan clientAction, 256),
		userCheckCh:     make(chan userCheckRequest),
		identityCh:      make(chan roomIdentity, 16),
		done:            make(chan struct{}),
		onEmpty:         onEmpty,
		onPlayerFinish:  onPlayerFinish,
	}
}

// IsClosed reports whether the room goroutine has shut down.
func (r *Room) IsClosed() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

// UpdateIdentity updates the room's relative ID and display name and notifies connected clients.
func (r *Room) UpdateIdentity(id, name string) {
	select {
	case r.identityCh <- roomIdentity{id: id, name: name}:
	case <-r.done:
	}
}

// TryJoin asks the room goroutine to admit a guest, returning false if full or closed.
func (r *Room) TryJoin(c *network.Client, username, furColor string) bool {
	reply := make(chan bool, 1)
	select {
	case r.joinCh <- joinRequest{client: c, username: username, furColor: furColor, reply: reply}:
	case <-r.done:
		return false
	}

	select {
	case accepted := <-reply:
		return accepted
	case <-r.done:
		return false
	}
}

// HasUser checks whether this room already contains a connection
// belonging to the specified account.
func (r *Room) HasUser(userID int64) bool {
	reply := make(chan bool, 1)

	select {
	case r.userCheckCh <- userCheckRequest{
		userID: userID,
		reply:  reply,
	}:
	case <-r.done:
		return false
	}

	select {
	case exists := <-reply:
		return exists
	case <-r.done:
		return false
	}
}

// HandleClientMessage forwards a player's WebSocket message to the room goroutine.
func (r *Room) HandleClientMessage(c *network.Client, msg network.ClientMessage) {
	select {
	case r.msgCh <- clientAction{client: c, msg: msg}:
	case <-r.done:
	}
}

// Leave notifies the room goroutine that a player disconnected.
func (r *Room) Leave(c *network.Client) {
	select {
	case r.leaveCh <- c:
	case <-r.done:
	}
}

// Run owns all game logic and state mutations for this room on a dedicated goroutine.
func (r *Room) Run() {
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	for {
		select {
		case req := <-r.joinCh:
			req.reply <- r.addClient(
				req.client,
				req.username,
				req.furColor,
				time.Now(),
			)

		case req := <-r.userCheckCh:
			exists := false

			for c := range r.clients {
				if c.UserID == req.userID {
					exists = true
					break
				}
			}

			req.reply <- exists

		case c := <-r.leaveCh:
			if empty := r.removeClient(c); empty {
				close(r.done)

				if r.onEmpty != nil {
					go r.onEmpty(r.internalID)
				}

				return
			}

		case ident := <-r.identityCh:
			if r.ID != ident.id || r.Name != ident.name {
				r.ID = ident.id
				r.Name = ident.name
				if len(r.clients) > 0 {
					r.broadcast(network.ServerMessage{
						Type:        "room_updated",
						RoomID:      r.ID,
						RoomName:    r.Name,
						RoomPlayers: len(r.clients),
						MaxPlayers:  MaxPlayersPerRoom,
					})
				}
			}

		case act := <-r.msgCh:
			r.handleAction(act.client, act.msg, time.Now())

		case now := <-ticker.C:
			r.stepTick(now)
		}
	}
}

func (r *Room) addClient(c *network.Client, rawName, rawColor string, now time.Time) bool {
	if len(r.clients) >= MaxPlayersPerRoom {
		return false
	}

	if len(r.clients) == 0 && r.roundNumber == 0 && r.phase == "" {
		r.startWaitingPhase(now)
	}

	username := r.uniqueUsername(sanitizeUsername(rawName))
	furColor := sanitizeColor(rawColor)

	slotOffset := float64((len(r.clients)%5)-2) * 14
	player := &game.Player{
		Username:            username,
		FurColor:            furColor,
		X:                   r.currentMap.Spawn.X + slotOffset,
		Y:                   r.currentMap.Spawn.Y,
		Facing:              1,
		Anim:                "idle",
		Items:               game.DefaultItemInventory(),
		SpawnProtectedUntil: now.Add(spawnGracePeriod),
	}

	c.Username = username
	c.FurColor = furColor

	r.clients[c] = player
	r.joinOrder = append(r.joinOrder, c)

	endsAt := r.roundEndsAt
	var nextRoundAtMs int64
	if r.phase == game.PhaseIntermission {
		endsAt = r.nextRoundAt
		nextRoundAtMs = r.nextRoundAt.UnixMilli()
	}

	// Send full room snapshot to the newly joined player.
	c.SendJSON(network.ServerMessage{
		Type:         "welcome",
		SelfUsername: username,
		RoomID:       r.ID,
		RoomName:     r.Name,
		RoomPlayers:  len(r.clients),
		MaxPlayers:   MaxPlayersPerRoom,
		RoundNumber:  r.roundNumber,
		Phase:        r.phase,
		Map:          &r.currentMap,
		RoundEndsAt:  endsAt.UnixMilli(),
		NextRoundAt:  nextRoundAtMs,
		RemainingMs:  remainingMillis(endsAt, now),
		Objects:      r.objectList(),
		Players:      r.playerSnapshots(true),
	})

	// Notify everyone else in the room.
	r.broadcastExcept(c, network.ServerMessage{
		Type:        "player_joined",
		Player:      player,
		RoomID:      r.ID,
		RoomName:    r.Name,
		RoomPlayers: len(r.clients),
		MaxPlayers:  MaxPlayersPerRoom,
	})

	return true
}

func (r *Room) removeClient(c *network.Client) bool {
	player, exists := r.clients[c]
	if !exists {
		return len(r.clients) == 0
	}

	delete(r.clients, c)
	c.CloseSend()

	for i, existing := range r.joinOrder {
		if existing == c {
			r.joinOrder = append(r.joinOrder[:i], r.joinOrder[i+1:]...)
			break
		}
	}

	if len(r.clients) == 0 {
		return true
	}

	r.broadcast(network.ServerMessage{
		Type:        "player_left",
		Username:    player.Username,
		RoomID:      r.ID,
		RoomName:    r.Name,
		RoomPlayers: len(r.clients),
		MaxPlayers:  MaxPlayersPerRoom,
	})

	return false
}

func (r *Room) handleAction(c *network.Client, msg network.ClientMessage, now time.Time) {
	player, ok := r.clients[c]
	if !ok {
		return
	}

	switch msg.Type {
	case "state":
		if (r.phase != game.PhasePlaying && r.phase != game.PhaseWaiting) || player.Finished {
			return
		}
		player.X = clampFloat(msg.X, -80, 1680)
		player.Y = clampFloat(msg.Y, -200, 960)
		player.VX = clampFloat(msg.VX, -30, 30)
		player.VY = clampFloat(msg.VY, -30, 30)
		if msg.Facing == -1 || msg.Facing == 1 {
			player.Facing = msg.Facing
		}
		if msg.Anim != "" {
			player.Anim = msg.Anim
		}

	case "carrot_pickup":
		if r.phase != game.PhasePlaying || player.Finished || player.HasCarrot {
			return
		}
		player.HasCarrot = true
		r.broadcast(network.ServerMessage{
			Type:     "carrot_picked",
			Username: player.Username,
			X:        r.currentMap.Carrot.X,
			Y:        r.currentMap.Carrot.Y,
		})

	case "stump_reach":
		if r.phase != game.PhasePlaying || player.Finished || !player.HasCarrot {
			return
		}

		r.finishedCount++
		place := r.finishedCount
		isWin := place == 1 && len(r.clients) > 1
		player.Finished = true
		player.Place = &place
		player.CarrotsCollected++
		if isWin {
			player.FirstPlaces++
		}

		if r.onPlayerFinish != nil && c.UserID > 0 {
			r.onPlayerFinish(c.UserID, isWin)
		}

		r.broadcast(network.ServerMessage{
			Type:             "bunny_nested",
			Username:         player.Username,
			Place:            place,
			X:                r.currentMap.Stump.X,
			Y:                r.currentMap.Stump.Y,
			CarrotsCollected: player.CarrotsCollected,
			FirstPlaces:      player.FirstPlaces,
		})

		// Shorten remaining round time to a few seconds once the first bunny finishes.
		if place == 1 && r.roundEndsAt.Sub(now) > firstFinishGrace {
			r.roundEndsAt = now.Add(firstFinishGrace)
			r.broadcast(network.ServerMessage{
				Type:        "round_ending_soon",
				RoundEndsAt: r.roundEndsAt.UnixMilli(),
				RemainingMs: remainingMillis(r.roundEndsAt, now),
			})
		}

	case "respawn_request":
		if (r.phase != game.PhasePlaying && r.phase != game.PhaseWaiting) || player.Finished {
			return
		}
		dropped := player.HasCarrot
		player.HasCarrot = false
		player.X = r.currentMap.Spawn.X
		player.Y = r.currentMap.Spawn.Y
		player.VX = 0
		player.VY = 0
		player.SpawnProtectedUntil = now.Add(spawnGracePeriod)

		c.SendJSON(network.ServerMessage{
			Type:          "respawn",
			X:             player.X,
			Y:             player.Y,
			DroppedCarrot: dropped,
		})

	case "boop":
		if (r.phase != game.PhasePlaying && r.phase != game.PhaseWaiting) || player.Finished || now.Sub(player.LastBoopAt) < boopCooldown {
			return
		}
		player.LastBoopAt = now
		impulses := game.ResolveBoop(player, r.playerPtrs(), now)
		r.broadcast(network.ServerMessage{
			Type:     "boop_effect",
			From:     player.Username,
			X:        player.X,
			Y:        player.Y,
			Impulses: impulses,
		})

	case "shaman_spawn":
		if r.phase != game.PhasePlaying || player.Finished {
			return
		}
		if !isValidShamanItem(msg.ItemType) || player.Items[msg.ItemType] <= 0 {
			return
		}
		player.Items[msg.ItemType]--
		r.nextObjID++
		obj := game.ShamanObject{
			ID:    fmt.Sprintf("obj-%d-%d", r.roundNumber, r.nextObjID),
			Type:  msg.ItemType,
			X:     clampFloat(msg.X, 0, 1600),
			Y:     clampFloat(msg.Y, 0, 800),
			Angle: msg.Angle,
		}
		r.objects[obj.ID] = obj
		r.objectOrder = append(r.objectOrder, obj.ID)
		r.broadcast(network.ServerMessage{
			Type:   "object_spawned",
			Object: &obj,
			Shaman: &player.Username,
		})
		c.SendJSON(network.ServerMessage{
			Type:  "inventory_update",
			Items: cloneItems(player.Items),
		})

	case "shaman_remove":
		if r.phase != game.PhasePlaying || player.Finished {
			return
		}
		if player.Items["deleter"] <= 0 {
			return
		}
		if _, exists := r.objects[msg.ObjectID]; !exists {
			return
		}
		player.Items["deleter"]--
		delete(r.objects, msg.ObjectID)
		r.broadcast(network.ServerMessage{
			Type: "object_removed",
			ID:   msg.ObjectID,
		})
		c.SendJSON(network.ServerMessage{
			Type:  "inventory_update",
			Items: cloneItems(player.Items),
		})

	case "emote":
		if msg.Emote == "" {
			return
		}
		r.broadcast(network.ServerMessage{
			Type:     "emote",
			Username: player.Username,
			Emote:    msg.Emote,
		})
	}
}

func (r *Room) stepTick(now time.Time) {
	if len(r.clients) == 0 {
		return
	}

	if r.phase == game.PhaseWaiting || r.phase == game.PhasePlaying {
		// Run player-to-player collision checks inside the room goroutine.
		collisions := game.ResolvePlayerCollisions(r.playerPtrs(), r.pairCollisions, now)
		for _, col := range collisions {
			r.broadcast(network.ServerMessage{
				Type:     "player_collision",
				X:        col.X,
				Y:        col.Y,
				Impulses: col.Impulses,
			})
		}
	}

	if r.phase == game.PhaseWaiting {
		if !now.Before(r.roundEndsAt) {
			r.startNewRound(now)
			r.broadcast(network.ServerMessage{
				Type:        "round_start",
				RoundNumber: r.roundNumber,
				Map:         &r.currentMap,
				RoundEndsAt: r.roundEndsAt.UnixMilli(),
				RemainingMs: remainingMillis(r.roundEndsAt, now),
				Players:     r.playerSnapshots(true),
			})
		}
	} else if r.phase == game.PhasePlaying {
		// End round if timer expired or every player in the room reached the burrow.
		allFinished := len(r.clients) > 0
		for _, p := range r.clients {
			if !p.Finished {
				allFinished = false
				break
			}
		}
		if now.After(r.roundEndsAt) || allFinished {
			r.phase = game.PhaseIntermission
			r.nextRoundAt = now.Add(intermissionDuration)
			r.broadcast(network.ServerMessage{
				Type:        "round_ended",
				RoundNumber: r.roundNumber,
				NextRoundAt: r.nextRoundAt.UnixMilli(),
				RemainingMs: remainingMillis(r.nextRoundAt, now),
			})
		}
	} else if r.phase == game.PhaseIntermission && !now.Before(r.nextRoundAt) {
		r.startWaitingPhase(now)
		r.broadcast(network.ServerMessage{
			Type:        "waiting_start",
			RoundNumber: r.roundNumber,
			Map:         &r.currentMap,
			RoundEndsAt: r.roundEndsAt.UnixMilli(),
			RemainingMs: remainingMillis(r.roundEndsAt, now),
			Players:     r.playerSnapshots(false),
			RoomID:      r.ID,
			RoomName:    r.Name,
			RoomPlayers: len(r.clients),
			MaxPlayers:  MaxPlayersPerRoom,
		})
	}

	r.broadcast(network.ServerMessage{
		Type:       "snapshot",
		Players:    r.playerSnapshots(false),
		ServerTime: now.UnixMilli(),
	})
}

func (r *Room) startWaitingPhase(now time.Time) {
	r.currentMap = game.WaitingLobbyMap
	r.phase = game.PhaseWaiting
	r.roundEndsAt = now.Add(r.waitingDuration)
	r.finishedCount = 0
	r.objects = make(map[string]game.ShamanObject)
	r.objectOrder = nil
	r.pairCollisions = make(map[string]time.Time)

	for idx, c := range r.joinOrder {
		p := r.clients[c]
		offset := float64((idx%5)-2) * 14
		p.X = r.currentMap.Spawn.X + offset
		p.Y = r.currentMap.Spawn.Y
		p.VX = 0
		p.VY = 0
		p.HasCarrot = false
		p.Finished = false
		p.Place = nil
		p.Anim = "idle"
		p.Items = game.DefaultItemInventory()
		p.SpawnProtectedUntil = now.Add(spawnGracePeriod)
	}
}

func (r *Room) startNewRound(now time.Time) {
	r.roundNumber++
	r.currentMap = game.PickRandomMap(r.lastPlayedMapID)
	r.lastMapID = r.currentMap.ID
	r.lastPlayedMapID = r.currentMap.ID
	r.phase = game.PhasePlaying
	r.roundEndsAt = now.Add(time.Duration(r.currentMap.RoundDurationSec) * time.Second)
	r.finishedCount = 0
	r.objects = make(map[string]game.ShamanObject)
	r.objectOrder = nil
	r.pairCollisions = make(map[string]time.Time)

	for idx, c := range r.joinOrder {
		p := r.clients[c]
		offset := float64((idx%5)-2) * 14
		p.X = r.currentMap.Spawn.X + offset
		p.Y = r.currentMap.Spawn.Y
		p.VX = 0
		p.VY = 0
		p.HasCarrot = false
		p.Finished = false
		p.Place = nil
		p.Anim = "idle"
		p.Items = game.DefaultItemInventory()
		p.SpawnProtectedUntil = now.Add(spawnGracePeriod)
	}
}

func (r *Room) playerPtrs() []*game.Player {
	list := make([]*game.Player, 0, len(r.joinOrder))
	for _, c := range r.joinOrder {
		if p, ok := r.clients[c]; ok {
			list = append(list, p)
		}
	}
	return list
}

func (r *Room) playerSnapshots(includeItems bool) []game.Player {
	list := make([]game.Player, 0, len(r.joinOrder))
	for _, c := range r.joinOrder {
		if p, ok := r.clients[c]; ok {
			snap := *p
			if includeItems {
				snap.Items = cloneItems(p.Items)
			} else {
				snap.Items = nil
			}
			list = append(list, snap)
		}
	}
	return list
}

func cloneItems(src map[string]int) map[string]int {
	if src == nil {
		return nil
	}
	dst := make(map[string]int, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func (r *Room) objectList() []game.ShamanObject {
	list := make([]game.ShamanObject, 0, len(r.objectOrder))
	for _, id := range r.objectOrder {
		if obj, ok := r.objects[id]; ok {
			list = append(list, obj)
		}
	}
	return list
}

func (r *Room) playerByName(username string) *game.Player {
	for _, p := range r.clients {
		if p.Username == username {
			return p
		}
	}
	return nil
}

func (r *Room) uniqueUsername(base string) string {
	candidate := base
	suffix := 2
	for r.playerByName(candidate) != nil {
		tag := fmt.Sprintf("%d", suffix)
		maxBase := 20 - len(tag)
		if len(base) > maxBase {
			candidate = base[:maxBase] + tag
		} else {
			candidate = base + tag
		}
		suffix++
	}
	return candidate
}

func (r *Room) broadcast(msg network.ServerMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for _, c := range r.joinOrder {
		c.SendBytes(data)
	}
}

func (r *Room) broadcastExcept(skip *network.Client, msg network.ServerMessage) {
	data, err := json.Marshal(msg)
	if err != nil {
		return
	}
	for _, c := range r.joinOrder {
		if c != skip {
			c.SendBytes(data)
		}
	}
}

func sanitizeUsername(raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" {
		name = "Guest"
	}
	if len(name) > 20 {
		name = name[:20]
	}
	return name
}

func sanitizeColor(raw string) string {
	c := strings.TrimSpace(raw)
	if len(c) == 7 && c[0] == '#' {
		return c
	}
	return "#f8efe4"
}

func isValidShamanItem(item string) bool {
	switch item {
	case "plank", "crate", "mushroom", "gust":
		return true
	default:
		return false
	}
}

func clampFloat(v, minVal, maxVal float64) float64 {
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func remainingMillis(target, now time.Time) int64 {
	ms := target.Sub(now).Milliseconds()
	if ms < 0 {
		return 0
	}
	return ms
}
