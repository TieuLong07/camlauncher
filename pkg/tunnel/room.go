package tunnel

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"tailscale.com/ipn/store/mem"
	"tailscale.com/tsnet"
)

const roomPort = "25568"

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
func serveRoom(ctx context.Context, ln net.Listener, connect func(context.Context, net.Conn) (net.Conn, error)) {
	go func() {
		var active sync.WaitGroup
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

// Minecraft listens for LAN world announcements on UDP 4445. Unicast on loopback
// so the game discovers only this guest's local forwarder, including offline LAN play.
func announceLANWorld(ctx context.Context, port int, name string) {
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		return
	}
	defer udp.Close()
	packet := []byte(fmt.Sprintf("[MOTD]CamTunnel · %s[/MOTD][AD]%d[/AD]", name, port))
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
