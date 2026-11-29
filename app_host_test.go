package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestHostPortLifecycle(t *testing.T) {
	app := &App{gameInstanceID: "one"}
	app.observeHostLog("one", "[Render thread/INFO]: Started serving on 50234")
	app.observeHostLog("two", "Started serving on 50123")
	app.observeHostLog("one", "[CHAT] Started serving on 1")
	if app.GetWorldPort("one") != 50234 || app.GetWorldPort("two") != -1 {
		t.Fatal("wrong instance or port")
	}
	app.observeHostLog("one", "[Server thread/INFO]: Stopping server")
	if app.GetWorldPort("one") != 0 {
		t.Fatal("closed world still advertised")
	}
}

// Opt-in smoke test exercises the local machine's LAN adapters.
func TestWorldInvitesOnLocalNetworks(t *testing.T) {
	if os.Getenv("CAM_TEST_HOST_NETWORKS") == "" {
		t.Skip("needs connected LAN")
	}
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(2 * time.Second))
				var size [1]byte
				if _, err := io.ReadFull(c, size[:]); err != nil {
					return
				}
				if _, err := io.ReadFull(c, make([]byte, int(size[0])+2)); err != nil {
					return
				}
				payload := []byte(`{"version":{"name":"test"},"players":{"max":4,"online":1}}`)
				c.Write(append([]byte{byte(len(payload) + 2), 0, byte(len(payload))}, payload...))
			}()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	app := &App{gameInstanceID: "host"}
	app.observeHostLog("host", fmt.Sprintf("Started serving on %d", port))
	for _, mode := range []string{"lan"} {
		invites, err := app.WorldInvites("host", mode, app.GetWorldPort("host"))
		if err != nil || len(invites) == 0 {
			t.Fatalf("%s: %v", mode, err)
		}
		for _, addr := range invites {
			_, p, err := net.SplitHostPort(addr)
			if err != nil || p != strconv.Itoa(port) {
				t.Fatal(addr)
			}
		}
	}
}
