package main

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Aether/pkg/minecraft"

	"tailscale.com/net/tsaddr"
)

var openedLAN = regexp.MustCompile(`(?i)(?:started serving on|local game hosted on port)\s+(\d{1,5})\b`)

func (a *App) observeHostLog(id, line string) {
	if strings.Contains(line, "[CHAT]") {
		return
	}
	if strings.Contains(line, "Stopping server") {
		a.cmdMu.Lock()
		if id == a.gameInstanceID {
			a.lanPort = 0
			if a.room != nil && a.room.status.Mode == "host" {
				a.stopRoomLocked()
			}
		}
		a.cmdMu.Unlock()
		return
	}
	match := openedLAN.FindStringSubmatch(line)
	if match == nil {
		return
	}
	port, _ := strconv.Atoi(match[1])
	if port > 0 && port <= 65535 {
		a.cmdMu.Lock()
		if id == a.gameInstanceID {
			if a.room != nil && a.room.status.Mode == "host" && a.room.port != port {
				a.stopRoomLocked()
			}
			a.lanPort = port
		}
		a.cmdMu.Unlock()
	}
}

// Zero denotes a running/starting game that has not published its LAN port yet.
func (a *App) GetWorldPort(id string) int {
	a.cmdMu.Lock()
	defer a.cmdMu.Unlock()
	if id == "" || a.gameInstanceID != id {
		return -1
	}
	return a.lanPort
}

func hostIPs(mode string) ([]netip.Addr, error) {
	if mode != "lan" {
		return nil, errors.New("kiểu mạng không hợp lệ")
	}
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := iface.Addrs()
		for _, address := range addresses {
			p, err := netip.ParsePrefix(address.String())
			if err != nil {
				continue
			}
			ip := p.Addr().Unmap()
			if ip.Is4() && !tsaddr.IsTailscaleIP(ip) && !ip.IsLoopback() && !ip.IsUnspecified() {
				ips = append(ips, ip)
			}
		}
	}
	return ips, nil
}

func (a *App) WorldInvites(id, mode string, port int) ([]string, error) {
	if a.GetWorldPort(id) < 0 {
		return nil, errors.New("hãy chạy bản cài này trước")
	}
	if port < 1 || port > 65535 {
		return nil, errors.New("hãy nhập cổng được Minecraft hiển thị khi mở LAN")
	}
	ips, err := hostIPs(mode)
	if err != nil {
		return nil, err
	}
	var invites []string
	for _, ip := range ips {
		addr := net.JoinHostPort(ip.String(), strconv.Itoa(port))
		if _, err := minecraft.PingServerAddress(addr, time.Second); err == nil {
			invites = append(invites, addr)
		}
	}
	if len(invites) == 0 {
		return nil, fmt.Errorf("chưa kết nối được tới Minecraft qua %s ở cổng %d. Kiểm tra Open to LAN và quyền mạng của Java", mode, port)
	}
	return invites, nil
}
