package tunnel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveDirectory(t *testing.T) {
	if os.Getenv("CAM_TEST_FRIEND_ROOM") == "" {
		t.Skip("uses live room service")
	}
	ctx := context.Background()
	var secret [16]byte
	rand.Read(secret[:])
	options := RoomOptions{Name: "RoomTest", IP: "100.100.10.1", Capacity: 2, Password: hex.EncodeToString(secret[:])}
	create := func(opts RoomOptions) admission {
		var a admission
		if err := directory(ctx, "create", opts, &a); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = directory(ctx, "leave", map[string]string{"id": a.ID, "token": a.Token}, nil) })
		return a
	}
	private := create(options)
	options.Public = true
	public := create(options)
	rooms, err := PublicRooms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rooms {
		if r.ID == private.ID {
			t.Fatal("private room listed")
		}
		if r.ID == public.ID {
			found = r.Locked && r.Count == 1
		}
	}
	if !found {
		t.Fatal("public room missing")
	}
	options.ID = private.ID
	options.IP = "100.100.10.2"
	wrong := options
	wrong.Password += "!"
	expect := func(err error, status int) {
		t.Helper()
		var d *directoryError
		if !errors.As(err, &d) || d.status != status {
			t.Fatalf("expected HTTP %d: %v", status, err)
		}
	}
	expect(directory(ctx, "join", wrong, nil), 403)
	type attempt struct {
		admission
		err error
	}
	results := make(chan attempt, 2)
	for _, ip := range []string{"100.100.10.2", "100.100.10.3"} {
		opts := options
		opts.IP = ip
		go func() { var a admission; err := directory(ctx, "join", opts, &a); results <- attempt{a, err} }()
	}
	a, b := <-results, <-results
	if a.err != nil {
		a, b = b, a
	}
	if a.err != nil || a.Count != 2 {
		t.Fatalf("admission: %v", a.err)
	}
	expect(b.err, 409)
	expect(directory(ctx, "sync", map[string]string{"id": public.ID, "token": a.Token}, nil), 401)
	if err := directory(ctx, "leave", map[string]string{"id": private.ID, "token": a.Token}, nil); err != nil {
		t.Fatal(err)
	}
	if err := directory(ctx, "join", options, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLiveLobbyReverseWorld(t *testing.T) {
	if os.Getenv("CAM_TEST_FRIEND_ROOM") == "" {
		t.Skip("uses two real embedded Tailscale nodes")
	}
	var published atomic.Int32
	owner, err := OpenLobby(context.Background(), "create", RoomOptions{Name: "Creator", Capacity: 2}, func() int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	guest, err := OpenLobby(context.Background(), "join", RoomOptions{Name: "Guest", ID: owner.Status().ID}, func() int { return int(published.Load()) })
	if err != nil {
		t.Fatal(err)
	}
	defer guest.Close()
	initial := guest.Status()
	if initial.Count != 2 || len(initial.Members) != 2 || initial.Members[0].Address != "" {
		t.Fatal("must join without a game")
	}
	host, self := initial.Members[0], initial.Members[1]
	if !host.Owner || host.Self || self.Owner || !self.Self || net.ParseIP(host.IP) == nil || net.ParseIP(self.IP) == nil || host.IP == self.IP {
		t.Fatal("incorrect member identities or tunnel IPs")
	}
	world, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer world.Close()
	go func() {
		for {
			c, err := world.Accept()
			if err != nil {
				return
			}
			go func() { defer c.Close(); io.Copy(c, c) }()
		}
	}()
	published.Store(int32(world.Addr().(*net.TCPAddr).Port))
	wait := func(f func() bool) {
		t.Helper()
		deadline := time.Now().Add(time.Minute)
		for !f() {
			if time.Now().After(deadline) {
				t.Fatal("timed out waiting for room state")
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	var addr string
	wait(func() bool {
		for _, m := range owner.Status().Members {
			if m.Name == "Guest" && m.Address != "" {
				addr = m.Address
				return true
			}
		}
		return false
	})
	c, err := net.Dial("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if h, _, err := net.SplitHostPort(addr); err != nil || h != "127.0.0.1" || guest.Status().LocalWorldPort != int(published.Load()) {
		t.Fatal("wrong direct-connect address or local world port")
	}
	payload := strings.Repeat("Minecraft LAN", 4096)
	c.SetDeadline(time.Now().Add(20 * time.Second))
	if _, err = c.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(payload))
	if _, err = io.ReadFull(c, got); err != nil || string(got) != payload {
		t.Fatalf("reverse stream: %v", err)
	}
	published.Store(0)
	wait(func() bool {
		s := owner.Status()
		return s.Count == 2 && len(s.Members) == 2 && s.Members[1].Address == ""
	})
	if _, err = c.Read(got); err == nil {
		t.Fatal("world stream still open")
	}
	guest.Close()
	wait(func() bool { return owner.Status().Count == 1 })
}
