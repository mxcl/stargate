package main

import (
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPairingCards(t *testing.T) {
	d := t.TempDir()
	c := Config{Address: "100.64.1.2:7298", Owner: 42, Root: "/workspace", Daemon: "/bin/false", Backup: true}
	if err := writeConfig(d, c); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := generate(other); err != nil {
		t.Fatal(err)
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(other, "node.crt"), filepath.Join(other, "node.key"))
	if err != nil {
		t.Fatal(err)
	}
	original := card{Version: 1, From: "sender", To: "receiver", IP: "100.64.1.3", Leaf: pair.Certificate[0]}
	a, err := decodeCard(original.encode())
	if err != nil {
		t.Fatal(err)
	}
	if err = a.validate("receiver", "sender", a.IP); err != nil {
		t.Fatal(err)
	}
	if a.validate("other", "sender", a.IP) == nil || a.validate("receiver", "other", a.IP) == nil || a.validate("receiver", "sender", "100.64.1.5") == nil {
		t.Fatal("accepted another device")
	}
	if err = enroll(d, "example", a, c); err != nil {
		t.Fatal(err)
	}
	if err = enroll(d, "example", a, c); err != nil {
		t.Fatal(err)
	}
	if enroll(d, "../bad", a, c) == nil || enroll(d, "other", a, c) == nil {
		t.Fatal("accepted conflicting enrollment")
	}
	a.Leaf = nil
	if enroll(d, "example", a, c) == nil || a.validate("receiver", "sender", a.IP) == nil {
		t.Fatal("replaced pin")
	}
	saved, err := loadConfig(d)
	if err != nil || len(saved.Peers) != 1 || !saved.Backup || saved.Root != c.Root || saved.Daemon != c.Daemon {
		t.Fatal("lost settings")
	}
	if _, err = os.Stat(filepath.Join(d, "node.key")); !os.IsNotExist(err) {
		t.Fatal("copied private key")
	}
}

func TestPairExchange(t *testing.T) {
	client, server := t.TempDir(), t.TempDir()
	a := Config{Address: "100.64.0.1:7298", Owner: 42}
	b := Config{Address: "100.64.0.2:7298", Owner: 42, Root: "/projects/", Daemon: "/bin/false"}
	for dir, c := range map[string]Config{client: a, server: b} {
		if err := generate(dir); err != nil {
			t.Fatal(err)
		}
		if err := writeConfig(dir, c); err != nil {
			t.Fatal(err)
		}
	}
	lookup := func(ip string) (string, error) {
		return map[string]string{"100.64.0.1": "client", "100.64.0.2": "server"}[ip], nil
	}
	var out strings.Builder
	if err := a.exchange(client, []string{"request", "100.64.0.2", "server"}, lookup, &out); err != nil {
		t.Fatal(err)
	}
	request := strings.TrimSpace(out.String())
	out.Reset()
	if err := b.exchange(server, []string{"approve", request}, lookup, &out); err != nil {
		t.Fatal(err)
	}
	reply := strings.TrimSpace(out.String())
	out.Reset()
	if a.exchange(client, []string{"accept", "example", "100.64.0.2", "wrong", reply}, lookup, &out) == nil {
		t.Fatal("accepted wrong device")
	}
	if err := a.exchange(client, []string{"accept", "example", "100.64.0.2", "server", reply}, lookup, &out); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out.String()) != b.Root {
		t.Fatal("changed root")
	}
	config := func(dir, name string, isServer bool) *tls.Config {
		c, err := loadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := credentials(dir, c.Peers[name], isServer)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	x, y := net.Pipe()
	defer x.Close()
	defer y.Close()
	x.SetDeadline(time.Now().Add(2 * time.Second))
	y.SetDeadline(time.Now().Add(2 * time.Second))
	done := make(chan error, 1)
	srv := tls.Server(x, config(server, "client", true))
	go func() { done <- srv.Handshake() }()
	if err := tls.Client(y, config(client, "example", false)).Handshake(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
