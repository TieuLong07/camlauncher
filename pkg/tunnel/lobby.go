package tunnel

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"tailscale.com/net/tsaddr"
)

type route struct {
	peer
	ctx       context.Context
	cancel    context.CancelFunc
	address   string
	unpublish context.CancelFunc
}

type Lobby struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
	node   *roomNode
	status RoomStatus
	routes map[string]*route
	port   func() int
}

func OpenLobby(parent context.Context, op string, opts RoomOptions, port func() int) (*Lobby, error) {
	ctx, cancel := context.WithCancel(parent)
	n, err := openRoomNode(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	ip, _ := n.TailscaleIPs()
	ln, err := n.Listen("tcp", net.JoinHostPort(ip.String(), roomPort))
	if err != nil {
		cancel()
		n.close()
		return nil, err
	}
	opts.IP = ip.String()
	var first admission
	if err := directory(ctx, op, opts, &first); err != nil {
		cancel()
		ln.Close()
		n.close()
		return nil, err
	}
	l := &Lobby{ctx: ctx, cancel: cancel, done: make(chan struct{}), node: n, routes: make(map[string]*route), port: port}
	l.apply(first, 0)
	serveRoom(ctx, ln, l.incoming)
	go l.run(first.ID, first.Token)
	return l, nil
}

func (l *Lobby) Status() RoomStatus {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status // apply replaces the entire immutable members slice
}

func (l *Lobby) Close() { l.cancel(); <-l.done }

func (l *Lobby) run(id, token string) {
	defer close(l.done)
	defer l.node.close()
	defer func() { _ = directory(context.Background(), "leave", map[string]any{"id": id, "token": token}, nil) }()
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var last = time.Now()
	for {
		select {
		case <-l.ctx.Done():
			return
		case <-tick.C:
		}
		var state admission
		localPort := l.port()
		err := directory(l.ctx, "sync", map[string]any{"id": id, "token": token, "world": localPort > 0}, &state)
		if err == nil {
			last = time.Now()
			l.apply(state, localPort)
			continue
		}
		if l.ctx.Err() != nil {
			return
		}
		var remote *directoryError
		ended := errors.As(err, &remote) && (remote.status == 401 || remote.status == 404) || time.Since(last) > 55*time.Second
		l.mu.Lock()
		if ended {
			l.status = RoomStatus{Notice: err.Error()}
			l.cancel()
		} else {
			l.status.Notice = "Đang kết nối lại dịch vụ phòng…"
		}
		l.mu.Unlock()
		if ended {
			return
		}
	}
}

func (l *Lobby) apply(state admission, localPort int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	status := RoomStatus{RoomInfo: state.RoomInfo, Owner: state.Owner, LocalWorldPort: localPort, Members: make([]RoomMember, 0, len(state.Peers))}
	seen := make(map[string]bool)
	// The directory keeps the room creator first, even when names coincide.
	for i, p := range state.Peers {
		member := RoomMember{Name: p.Name, IP: p.IP, Owner: i == 0, World: p.World, Self: p.ID == state.Self}
		if !member.Self {
			ip, err := netip.ParseAddr(p.IP)
			if err != nil || !ip.Is4() || !tsaddr.IsTailscaleIP(ip) || len(p.Key) != 48 {
				continue
			}
			seen[p.ID] = true
			r := l.routes[p.ID]
			if r == nil {
				ctx, cancel := context.WithCancel(l.ctx)
				r = &route{peer: p, ctx: ctx, cancel: cancel}
				l.routes[p.ID] = r
			}
			if !p.World && r.unpublish != nil {
				r.unpublish()
				r.unpublish = nil
				r.address = ""
			}
			if p.World && r.unpublish == nil {
				ln, err := net.Listen("tcp4", "127.0.0.1:0")
				if err == nil {
					ctx, stop := context.WithCancel(r.ctx)
					r.unpublish = stop
					r.address = ln.Addr().String()
					serveRoom(ctx, ln, func(ctx context.Context, _ net.Conn) (net.Conn, error) { return l.dial(ctx, p) })
					go announceLANWorld(ctx, ln.Addr().(*net.TCPAddr).Port, p.Name)
				} else {
					status.Notice = "Không mở được cổng LAN cục bộ."
				}
			}
			member.Address = r.address
		}
		status.Members = append(status.Members, member)
	}
	for id, r := range l.routes {
		if !seen[id] {
			r.cancel()
			delete(l.routes, id)
		}
	}
	l.status = status
}

func (l *Lobby) dial(ctx context.Context, p peer) (net.Conn, error) {
	dial, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	c, err := l.node.Dial(dial, "tcp", net.JoinHostPort(p.IP, roomPort))
	if err != nil {
		return nil, err
	}
	c.SetDeadline(time.Now().Add(6 * time.Second))
	var ack [1]byte
	if _, err = c.Write([]byte(p.Key)); err == nil {
		_, err = io.ReadFull(c, ack[:])
	}
	if err != nil || ack[0] != 1 {
		c.Close()
		return nil, errors.New("thế giới đã đóng")
	}
	c.SetDeadline(time.Time{})
	return c, nil
}

type memberStream struct {
	net.Conn
	stop func() bool
}

func (c *memberStream) Close() error { c.stop(); return c.Conn.Close() }
func (l *Lobby) incoming(ctx context.Context, c net.Conn) (net.Conn, error) {
	c.SetDeadline(time.Now().Add(6 * time.Second))
	var supplied [48]byte
	if _, err := io.ReadFull(c, supplied[:]); err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(c.RemoteAddr().String())
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	var peerCtx context.Context
	for _, r := range l.routes {
		if r.IP == host && subtle.ConstantTimeCompare([]byte(r.Key), supplied[:]) == 1 {
			peerCtx = r.ctx
			break
		}
	}
	l.mu.Unlock()
	port := l.port()
	if peerCtx == nil || port <= 0 || ctx.Err() != nil {
		return nil, errors.New("không có quyền vào thế giới")
	}
	up, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(peerCtx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(peerCtx, func() { up.Close(); c.Close() })
	if _, err = c.Write([]byte{1}); err != nil {
		stop()
		up.Close()
		return nil, fmt.Errorf("phản hồi kết nối: %w", err)
	}
	c.SetDeadline(time.Time{})
	return &memberStream{up, stop}, nil
}
