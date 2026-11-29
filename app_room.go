package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Aether/pkg/minecraft"
	"Aether/pkg/tunnel"
)

func (a *App) ListRooms() ([]tunnel.RoomInfo, error) { return tunnel.PublicRooms(context.Background()) }

func (a *App) GetFriendRoom() tunnel.RoomStatus {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	if a.roomStarting {
		return tunnel.RoomStatus{Starting: true}
	}
	if a.room != nil {
		return a.room.Status()
	}
	return tunnel.RoomStatus{}
}

func (a *App) StopFriendRoom() {
	a.cmdMu.Lock()
	if a.roomCancel != nil {
		a.roomCancel()
		a.roomCancel = nil
	}
	l := a.room
	a.room = nil
	a.cmdMu.Unlock()
	if l != nil {
		l.Close()
	}
}

// Only publish the current game's Open to LAN port after a Minecraft status
// handshake. Check the game state again because the probe runs outside cmdMu.
func (a *App) publishedPort() int {
	a.cmdMu.Lock()
	id, port := a.gameInstanceID, a.lanPort
	a.cmdMu.Unlock()
	if id == "" || port == 0 {
		return 0
	}
	if _, err := minecraft.PingServerAddress(fmt.Sprintf("127.0.0.1:%d", port), time.Second); err != nil {
		return 0
	}
	if a.GetWorldPort(id) != port {
		return 0
	}
	return port
}

func (a *App) CreateRoom(public bool, capacity int, password string) error {
	return a.enterRoom("create", tunnel.RoomOptions{Public: public, Capacity: capacity, Password: password})
}

func (a *App) JoinRoom(id, password string) error {
	return a.enterRoom("join", tunnel.RoomOptions{ID: strings.ToUpper(strings.TrimSpace(id)), Password: password})
}

func (a *App) enterRoom(op string, options tunnel.RoomOptions) error {
	a.cmdMu.Lock()
	if a.roomStarting || (a.room != nil && a.room.Status().ID != "") {
		a.cmdMu.Unlock()
		return errors.New("hãy rời phòng hiện tại trước")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.roomStarting = true
	a.roomCancel = cancel
	a.room = nil
	a.cmdMu.Unlock()
	options.Name = "CamPlayer"
	if account := a.store.GetActiveAccount(); account != nil && account.Username != "" {
		options.Name = account.Username
	}
	lobby, err := tunnel.OpenLobby(ctx, op, options, a.publishedPort)
	a.cmdMu.Lock()
	a.roomStarting = false
	if err != nil || ctx.Err() != nil {
		a.roomCancel = nil
		a.cmdMu.Unlock()
		cancel()
		if lobby != nil {
			lobby.Close()
		}
		if err != nil {
			return err
		}
		return errors.New("đã hủy kết nối")
	}
	a.room = lobby
	a.cmdMu.Unlock()
	return nil
}
