package main

import (
	"bytes"
	"crypto/tls"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEnrollment(t *testing.T) {
	c := Config{Owner: 42}
	p := Peer{IP: "100.70.0.1", ID: "enrolled"}
	addr := netip.MustParseAddrPort(p.IP + ":123")
	var id Identity
	id.Node.StableID = p.ID
	id.Node.User = c.Owner
	id.UserProfile.ID = c.Owner
	if err := c.authorize(p, addr, id); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Identity){
		func(i *Identity) { i.Node.User++ }, func(i *Identity) { i.UserProfile.ID++ },
		func(i *Identity) { i.Node.Tags = []string{"tag:other"} }, func(i *Identity) { i.Node.StableID = "other" },
	} {
		bad := id
		change(&bad)
		if c.authorize(p, addr, bad) == nil {
			t.Fatal("accepted different peer")
		}
	}
}

func TestPinnedTLS(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	for _, d := range []string{a, b} {
		if err := generate(d); err != nil {
			t.Fatal(err)
		}
		if generate(d) == nil {
			t.Fatal("identity replaced")
		}
	}
	for _, wrong := range []string{"", a, b} {
		configs := []*tls.Config{}
		for i, d := range []string{a, b} {
			peer := []string{b, a}[i]
			if d == wrong {
				peer = d
			}
			data, err := os.ReadFile(filepath.Join(peer, "node.crt"))
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(filepath.Join(d, "peer.crt"), data, 0600); err != nil {
				t.Fatal(err)
			}
			cfg, err := credentials(d, Peer{Certificate: "peer.crt"}, i == 0)
			if err != nil {
				t.Fatal(err)
			}
			configs = append(configs, cfg)
		}
		x, y := net.Pipe()
		x.SetDeadline(time.Now().Add(2 * time.Second))
		y.SetDeadline(time.Now().Add(2 * time.Second))
		done := make(chan error, 1)
		go func() { done <- tls.Server(x, configs[0]).Handshake(); x.Close() }()
		client := tls.Client(y, configs[1]).Handshake()
		y.Close()
		server := <-done
		if (server == nil && client == nil) != (wrong == "") {
			t.Fatal(server, client)
		}
	}
}

func TestScope(t *testing.T) {
	c := Config{Root: "/projects"}
	for _, a := range [][]string{{"relay-backup"}, {"shell"}, {"daemon", "--root", "/projects"}, {"inspect", "--root", "/"}, {"daemon", "--stdio", "--root", "/projects", "--state", "/other"}, {"inspect", "--root", "/projects", "--root", "/"}} {
		if c.validate(a) == nil {
			t.Fatal(a)
		}
	}
	c.Backup = true
	for _, a := range [][]string{{"relay-backup"}, {"daemon", "--stdio", "--root", "/projects", "--selective", "--repository", "demo"}} {
		if err := c.validate(a); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := recv(bytes.NewReader([]byte{'O', 255, 255, 255, 255})); err == nil {
		t.Fatal("accepted oversized frame")
	}
}

func TestStdio(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture")
	if err := os.WriteFile(path, []byte("#!/bin/sh\ncat\necho diagnostic >&2\nexit 7\n"), 0700); err != nil {
		t.Fatal(err)
	}
	c := Config{Daemon: path, Backup: true}
	x, y := net.Pipe()
	defer y.Close()
	go func() { defer x.Close(); c.serve(x) }()
	var out, diag bytes.Buffer
	err := c.client(y, []string{"check-backup"}, bytes.NewReader([]byte{0, 1, 255}), &out, &diag)
	if err == nil || !bytes.Equal(out.Bytes(), []byte{0, 1, 255}) || diag.String() != "diagnostic\n" {
		t.Fatal(err, out, diag)
	}
}

func TestWorkerEOFReleasesSession(t *testing.T) {
	for _, op := range []string{"daemon", "relay-backup", "watch-projects"} {
		t.Run(op, func(t *testing.T) {
			x, y := net.Pipe()
			defer x.Close()
			defer y.Close()
			done := make(chan error, 1)
			go func() { done <- (Config{}).client(y, []string{op}, bytes.NewReader(nil), io.Discard, io.Discard) }()
			x.SetReadDeadline(time.Now().Add(2 * time.Second))
			if k, _, err := recv(x); err != nil || k != 'Q' {
				t.Fatal(k, err)
			}
			if _, _, err := recv(x); err != io.EOF {
				t.Fatalf("expected disconnect, got %v", err)
			}
			if err := <-done; err == nil {
				t.Fatal("disconnect reported as success")
			}
		})
	}
}
