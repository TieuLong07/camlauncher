package tunnel

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"tailscale.com/ipn/store/mem"
	"tailscale.com/net/tsaddr"
	"tailscale.com/tsnet"
)

// Every invitation addresses one service on an ephemeral tailnet IPv4 node.
// The 128-bit capability is checked before opening a socket to Minecraft.
const roomPort = "25568"
const RoomLifetime = 12 * time.Hour

var codeEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

type invitation struct {
	ip     netip.Addr
	secret [16]byte
}

func (v invitation) code() string {
	return "CAM1-" + codeEncoding.EncodeToString(append(v.ip.AsSlice(), v.secret[:]...))
}

func parseInvite(code string) (invitation, error) {
	var v invitation
	code = strings.ToUpper(strings.TrimSpace(code))
	invalid := errors.New("mã mời CamTunnel không hợp lệ")
	if len(code) != 37 || !strings.HasPrefix(code, "CAM1-") {
		return v, invalid
	}
	raw, err := codeEncoding.DecodeString(code[5:])
	if err != nil || len(raw) != 20 {
		return v, invalid
	}
	v.ip = netip.AddrFrom4([4]byte(raw[:4]))
	if !tsaddr.IsTailscaleIP(v.ip) {
		return v, invalid
	}
	copy(v.secret[:], raw[4:])
	return v, nil
}

type roomNode struct {
	*tsnet.Server
	dir string
}

func openRoomNode(ctx context.Context) (*roomNode, error) {
	setup, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	key, _, err := RequestBrokerCredential(setup)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "camroom-")
	if err != nil {
		return nil, err
	}
	quiet := func(string, ...any) {}
	n := &roomNode{&tsnet.Server{Dir: dir, Store: new(mem.Store), Ephemeral: true, AuthKey: key, Hostname: filepath.Base(dir), Logf: quiet, UserLogf: quiet}, dir}
	if _, err = n.Up(setup); err != nil {
		n.close()
		return nil, fmt.Errorf("không thể mở CamTunnel: %w", err)
	}
	return n, nil
}
func (n *roomNode) close() {
	n.Server.Close()
	os.RemoveAll(n.dir)
}

// Serve until ctx is cancelled. Each accepted connection and upstream dial is
// owned by this session, including connections still authenticating.
func serveRoom(ctx context.Context, n *roomNode, ln net.Listener, connect func(context.Context, net.Conn) (net.Conn, error)) {
	go func() {
		var active sync.WaitGroup
		defer n.close()
		defer active.Wait()
		stop := context.AfterFunc(ctx, func() { ln.Close() })
		defer stop()
		slots := make(chan struct{}, 64)
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				c.Close()
				continue
			}
			active.Add(1)
			go func() {
				defer active.Done()
				defer func() { <-slots }()
				defer c.Close()
				closeClient := context.AfterFunc(ctx, func() { c.Close() })
				defer closeClient()
				up, err := connect(ctx, c)
				if err != nil {
					return
				}
				defer up.Close()
				closeUp := context.AfterFunc(ctx, func() { up.Close() })
				defer closeUp()
				done := make(chan struct{})
				go func() {
					io.Copy(up, c)
					if w, ok := up.(interface{ CloseWrite() error }); ok {
						w.CloseWrite()
					}
					close(done)
				}()
				io.Copy(c, up)
				c.Close()
				up.Close()
				<-done
			}()
		}
	}()
}

func HostRoom(ctx context.Context, port int) (string, error) {
	if port < 1 || port > 65535 {
		return "", errors.New("cổng Minecraft không hợp lệ")
	}
	var v invitation
	rand.Read(v.secret[:])
	n, err := openRoomNode(ctx)
	if err != nil {
		return "", err
	}
	v.ip, _ = n.TailscaleIPs()
	if !v.ip.Is4() {
		n.close()
		return "", errors.New("CamTunnel chưa được cấp địa chỉ phòng")
	}
	ln, err := n.Listen("tcp", net.JoinHostPort(v.ip.String(), roomPort))
	if err != nil {
		n.close()
		return "", err
	}
	target := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	serveRoom(ctx, n, ln, func(ctx context.Context, c net.Conn) (net.Conn, error) {
		c.SetDeadline(time.Now().Add(8 * time.Second))
		var supplied [17]byte
		if _, err := io.ReadFull(c, supplied[:]); err != nil || subtle.ConstantTimeCompare(supplied[:16], v.secret[:]) != 1 {
			return nil, errors.New("mã mời không khớp")
		}
		switch supplied[16] {
		case 0: // A control connection lives as long as the room.
			if _, err := c.Write([]byte{1}); err != nil {
				return nil, err
			}
			c.SetDeadline(time.Time{})
			var end [1]byte
			c.Read(end[:])
			return nil, io.EOF
		case 1: // Minecraft stream.
		default:
			return nil, errors.New("kiểu kết nối phòng không hợp lệ")
		}
		up, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", target)
		if err != nil {
			return nil, err
		}
		if _, err = c.Write([]byte{1}); err != nil {
			up.Close()
			return nil, err
		}
		c.SetDeadline(time.Time{})
		return up, nil
	})
	return v.code(), nil
}

func JoinRoom(ctx context.Context, code string, onClosed context.CancelFunc) (string, error) {
	v, err := parseInvite(code)
	if err != nil {
		return "", err
	}
	n, err := openRoomNode(ctx)
	if err != nil {
		return "", err
	}
	dialHost := func(ctx context.Context, kind byte) (net.Conn, error) {
		dial, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		c, err := n.Dial(dial, "tcp", net.JoinHostPort(v.ip.String(), roomPort))
		if err != nil {
			return nil, err
		}
		c.SetDeadline(time.Now().Add(8 * time.Second))
		var ack [1]byte
		if _, err = c.Write(append(v.secret[:], kind)); err == nil {
			_, err = io.ReadFull(c, ack[:])
		}
		if err != nil || ack[0] != 1 {
			c.Close()
			return nil, errors.New("phòng đã đóng hoặc mã mời không đúng")
		}
		c.SetDeadline(time.Time{})
		return c, nil
	}
	control, err := dialHost(ctx, 0)
	if err != nil {
		n.close()
		return "", fmt.Errorf("không vào được phòng CamTunnel: %w", err)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		control.Close()
		n.close()
		return "", err
	}
	go func() {
		defer onClosed()
		defer control.Close()
		stop := context.AfterFunc(ctx, func() { control.Close() })
		defer stop()
		var end [1]byte
		control.Read(end[:])
	}()
	go announceLANWorld(ctx, ln.Addr().(*net.TCPAddr).Port)
	serveRoom(ctx, n, ln, func(ctx context.Context, _ net.Conn) (net.Conn, error) { return dialHost(ctx, 1) })
	return ln.Addr().String(), nil
}

// Minecraft listens for LAN world announcements on UDP 4445. Unicast on loopback
// so the game discovers only this guest's local forwarder, including offline LAN play.
func announceLANWorld(ctx context.Context, port int) {
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return
	}
	defer udp.Close()
	packet := []byte(fmt.Sprintf("[MOTD]CamTunnel[/MOTD][AD]%d[/AD]", port))
	local := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 4445}
	tick := time.NewTicker(1500 * time.Millisecond)
	defer tick.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		udp.WriteToUDP(packet, local)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
