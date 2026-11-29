package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"Aether/pkg/minecraft"
	"Aether/pkg/tunnel"
)

type FriendRoomStatus struct {
	Mode       string `json:"mode"`
	InstanceID string `json:"instanceId"`
	Code       string `json:"code"`
	Address    string `json:"address"`
	Starting   bool   `json:"starting"`
}
type friendRoom struct {
	ctx    context.Context
	cancel context.CancelFunc
	status FriendRoomStatus
	port   int
}

func (a *App) stopRoomLocked() {
	if a.room != nil {
		a.room.cancel()
		a.room = nil
	}
}

func (a *App) StopFriendRoom() {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	a.stopRoomLocked()
}

func (a *App) GetFriendRoom() FriendRoomStatus {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	if a.room != nil && a.room.ctx.Err() == nil {
		return a.room.status
	}
	return FriendRoomStatus{}
}

func (a *App) beginRoom(mode, id string, port int) (*friendRoom, error) {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	if a.room != nil && a.room.ctx.Err() == nil {
		return nil, errors.New("hãy đóng phòng hiện tại trước")
	}
	if mode == "host" && (id == "" || id != a.gameInstanceID || port < 1 || port > 65535 || (a.lanPort > 0 && port != a.lanPort)) {
		return nil, errors.New("hãy mở thế giới qua Open to LAN và kiểm tra cổng Minecraft")
	}
	if mode == "guest" && a.gameInstanceID != "" && a.gameInstanceID != id {
		return nil, errors.New("hãy chọn bản cài đang chạy hoặc thoát Minecraft trước")
	}
	ctx, cancel := context.WithTimeout(context.Background(), tunnel.RoomLifetime)
	room := &friendRoom{ctx: ctx, cancel: cancel, port: port, status: FriendRoomStatus{Mode: mode, InstanceID: id, Starting: true}}
	a.room = room
	return room, nil
}

func (a *App) finishRoom(room *friendRoom, code, address string, err error) (FriendRoomStatus, error) {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	if a.room != room || room.ctx.Err() != nil {
		return FriendRoomStatus{}, errors.New("phiên CamTunnel đã kết thúc")
	}
	if err != nil {
		a.stopRoomLocked()
		return FriendRoomStatus{}, err
	}
	room.status.Starting = false
	room.status.Code = code
	room.status.Address = address
	return room.status, nil
}

func (a *App) CreateFriendRoom(id string, port int) (FriendRoomStatus, error) {
	room, err := a.beginRoom("host", id, port)
	if err != nil {
		return FriendRoomStatus{}, err
	}
	loopback := fmt.Sprintf("127.0.0.1:%d", port)
	if _, err = minecraft.PingServerAddress(loopback, 2*time.Second); err != nil {
		return a.finishRoom(room, "", "", errors.New("chưa thấy thế giới Minecraft ở cổng này. Hãy kiểm tra Open to LAN"))
	}
	code, err := tunnel.HostRoom(room.ctx, port)
	return a.finishRoom(room, code, "", err)
}

func (a *App) JoinFriendRoom(id, code string) (FriendRoomStatus, error) {
	room, err := a.beginRoom("guest", id, 0)
	if err != nil {
		return FriendRoomStatus{}, err
	}
	addr, err := tunnel.JoinRoom(room.ctx, code, room.cancel)
	if err == nil {
		if _, err = minecraft.PingServerAddress(addr, 12*time.Second); err != nil {
			err = errors.New("đã tìm thấy phòng nhưng thế giới Minecraft chưa trả lời")
		}
	}
	return a.finishRoom(room, "", addr, err)
}
