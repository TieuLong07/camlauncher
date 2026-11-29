package tunnel

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"
)

func TestInviteFormat(t *testing.T) {
	v := invitation{ip: netip.MustParseAddr("100.78.90.12"), secret: [16]byte{42}}
	parsed, err := parseInvite(" " + strings.ToLower(v.code()) + " ")
	if parsed != v || err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", v.code() + "A", strings.Repeat("x", 37), (invitation{ip: netip.MustParseAddr("127.0.0.1")}).code()} {
		if _, err := parseInvite(bad); err == nil {
			t.Fatal("invalid invitation accepted")
		}
	}
}

func TestLiveRoom(t *testing.T) {
	if os.Getenv("CAM_TEST_FRIEND_ROOM") == "" {
		t.Skip("requires live broker and two embedded nodes")
	}
	echo, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	host, cancel := context.WithCancel(context.Background())
	defer cancel()
	code, err := HostRoom(host, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	guest, leave := context.WithCancel(context.Background())
	defer leave()
	addr, err := JoinRoom(guest, code, leave)
	if err != nil {
		t.Fatal(err)
	}
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(12 * time.Second))
	payload := bytes.Repeat([]byte("CamTunnel"), 8192)
	if _, err = c.Write(payload); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err = io.ReadFull(c, got); err != nil || !bytes.Equal(payload, got) {
		t.Fatalf("forwarding: %v", err)
	}
	v, _ := parseInvite(code)
	v.secret[0] ^= 1
	if _, err = JoinRoom(guest, v.code(), leave); err == nil {
		t.Fatal("wrong secret accepted")
	}
	cancel()
	select {
	case <-guest.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("guest did not detect closed room")
	}
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err = c.Read(got); err == nil {
		t.Fatal("room still connected")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal(fmt.Errorf("room did not revoke stream: %w", err))
	}
}
