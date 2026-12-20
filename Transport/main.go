// stargate-link transports the existing portald stdio protocols over an enrolled tailnet link.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxFrame = 1 << 20

// Keep binary stdout, diagnostics, half-close and the final exit result distinct.
type stream struct {
	sync.Mutex
	w io.Writer
}

func (s *stream) send(kind byte, b []byte) error {
	if len(b) > maxFrame {
		return errors.New("oversized frame")
	}
	s.Lock()
	defer s.Unlock()
	var header [5]byte
	header[0] = kind
	binary.BigEndian.PutUint32(header[1:], uint32(len(b)))
	if _, err := s.w.Write(header[:]); err != nil {
		return err
	}
	if len(b) == 0 {
		return nil
	}
	_, err := s.w.Write(b)
	return err
}
func recv(r io.Reader) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(header[1:])
	if n > maxFrame {
		return 0, nil, errors.New("oversized frame")
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return header[0], b, err
}

type channel struct {
	s    *stream
	kind byte
}

func (c channel) Write(b []byte) (int, error) {
	if err := c.s.send(c.kind, b); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (c Config) validate(args []string) error {
	denied := errors.New("request outside enrolled scope")
	if len(args) == 0 {
		return denied
	}
	if len(args) == 1 && c.Backup {
		switch args[0] {
		case "check-backup", "relay-backup", "relay-backup-control":
			return nil
		}
	}
	if !filepath.IsAbs(c.Root) {
		return denied
	}
	var options string
	switch args[0] {
	case "daemon":
		options = "--stdio --selective --repository --sync-checkouts"
	case "inspect", "restore-project":
	case "watch-projects":
		options = "--watch-version"
	case "project-search":
		options = "--repository --query --search-version"
	case "project-content":
		options = "--repository --show-auxiliary-history"
	case "project-staging":
		options = "--repository"
	case "project-diff":
		options = "--repository --oid --working-changes --staged"
	case "project-state":
		options = "--repository --project-id --branch --placement"
	case "rename-project":
		options = "--rename-version --record --step"
	default:
		return denied
	}
	allowed := map[string]bool{"--root": true}
	for _, k := range strings.Fields(options) {
		allowed[k] = true
	}
	seen := make(map[string]bool)
	for i := 1; i < len(args); i++ {
		k := args[i]
		if !allowed[k] || (seen[k] && k != "--repository") {
			return denied
		}
		seen[k] = true
		switch k {
		case "--stdio", "--selective", "--sync-checkouts", "--show-auxiliary-history", "--working-changes", "--staged":
			continue
		}
		i++
		if i == len(args) || strings.IndexByte(args[i], 0) >= 0 || strings.HasPrefix(args[i], "--") {
			return denied
		}
		if k == "--root" && args[i] != c.Root {
			return denied
		}
	}
	if !seen["--root"] || args[0] == "daemon" && !seen["--stdio"] {
		return denied
	}
	return nil
}

func (c Config) serve(conn net.Conn) error {
	kind, data, err := recv(conn)
	if err != nil {
		return err
	}
	var args []string
	if kind != 'Q' || json.Unmarshal(data, &args) != nil {
		return errors.New("invalid operation")
	}
	if err = c.validate(args); err != nil {
		return err
	}
	if args[0] == "daemon" && c.State != "" {
		args = append(args, "--state", c.State)
	}
	conn.SetDeadline(time.Time{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, c.Daemon, args...)
	cmd.WaitDelay = 5 * time.Second
	s := &stream{w: conn}
	cmd.Stdout = channel{s, 'O'}
	cmd.Stderr = channel{s, 'E'}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	log.Printf("started %s pid=%d", args[0], cmd.Process.Pid)
	go func() {
		defer in.Close()
		for {
			kind, b, err := recv(conn)
			if err != nil {
				cancel()
				return
			}
			if kind == 'F' && len(b) == 0 {
				in.Close()
				// After half-close the client still waits for a response. Detect a lost client.
				_, _, _ = recv(conn)
				cancel()
				return
			}
			if kind != 'I' {
				cancel()
				return
			}
			if _, err = in.Write(b); err != nil {
				cancel()
				return
			}
		}
	}()
	result := cmd.Wait()
	code := byte(0)
	if result != nil {
		code = 1
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err = s.send('X', []byte{code}); err != nil {
		return err
	}
	return result
}

func (c Config) client(conn net.Conn, args []string, stdin io.Reader, out, diagnostic io.Writer) error {
	data, err := json.Marshal(args)
	if err != nil {
		return err
	}
	s := &stream{w: conn}
	if err = s.send('Q', data); err != nil {
		return err
	}
	conn.SetDeadline(time.Time{})
	go func() {
		if _, err := io.Copy(channel{s, 'I'}, stdin); err != nil {
			conn.Close()
			return
		}
		// Replication and watchers require a live writer for their entire lifetime.
		// A half-close here would strand the receiving daemon and its state lock.
		switch args[0] {
		case "daemon", "relay-backup", "watch-projects":
			conn.Close()
			return
		}
		if s.send('F', nil) != nil {
			conn.Close()
		}
	}()
	for {
		k, b, err := recv(conn)
		if err != nil {
			return fmt.Errorf("link lost: %w", err)
		}
		switch k {
		case 'O':
			_, err = out.Write(b)
		case 'E':
			_, err = diagnostic.Write(b)
		case 'X':
			if len(b) == 1 && b[0] == 0 {
				return nil
			}
			return errors.New("remote portald failed")
		default:
			return errors.New("invalid response")
		}
		if err != nil {
			return err
		}
	}
}

func (c Config) handle(dir string, conn *net.TCPConn) error {
	defer conn.Close()
	addr := conn.RemoteAddr().(*net.TCPAddr).AddrPort()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	// Re-read only the enrollment list. Root and daemon changes require a restart.
	current, err := loadConfig(dir)
	if err != nil {
		return err
	}
	if current.Owner != c.Owner || current.Address != c.Address {
		return errors.New("listener configuration changed")
	}
	for alias, p := range current.Peers {
		if p.IP != addr.Addr().String() {
			continue
		}
		t, err := c.authenticate(dir, conn, p, true)
		if err != nil {
			return err
		}
		defer t.Close()
		log.Printf("authenticated %s from %s", alias, addr)
		return c.serve(t)
	}
	return errors.New("unrecognized source address")
}

func (c Config) listen(dir string) error {
	if !filepath.IsAbs(c.Daemon) {
		return errors.New("absolute portald path required")
	}
	addr, err := netip.ParseAddrPort(c.Address)
	if err != nil || !tailnet.Contains(addr.Addr()) || addr.Port() == 0 {
		return errors.New("expected local Tailscale IPv4:port")
	}
	ln, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(addr))
	if err != nil {
		return err
	}
	defer ln.Close()
	limit := make(chan struct{}, 32)
	for {
		conn, err := ln.AcceptTCP()
		if err != nil {
			return err
		}
		select {
		case limit <- struct{}{}:
			go func() {
				defer func() { <-limit }()
				if err := c.handle(dir, conn); err != nil {
					log.Println(err)
				}
			}()
		default:
			conn.Close()
		}
	}
}

func (c Config) dial(dir, alias string, args []string) error {
	parent := os.Getppid()
	p, ok := c.Peers[alias]
	ip, err := netip.ParseAddr(p.IP)
	if !ok || err != nil || !tailnet.Contains(ip) {
		return errors.New("unknown Tailscale destination")
	}
	local, err := netip.ParseAddrPort(c.Address)
	if err != nil || !tailnet.Contains(local.Addr()) || local.Port() == 0 {
		return errors.New("invalid local Tailscale address")
	}
	d := net.Dialer{Timeout: 8 * time.Second, LocalAddr: net.TCPAddrFromAddrPort(netip.AddrPortFrom(local.Addr(), 0))}
	conn, err := d.Dial("tcp4", netip.AddrPortFrom(ip, local.Port()).String())
	if err != nil {
		return err
	}
	defer conn.Close()
	// A blocked stdin copy or inherited pipe can outlive the spawning worker.
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if os.Getppid() != parent {
					conn.Close()
					return
				}
			}
		}
	}()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	t, err := c.authenticate(dir, conn.(*net.TCPConn), p, false)
	if err != nil {
		return err
	}
	defer t.Close()
	return c.client(t, args, os.Stdin, os.Stdout, os.Stderr)
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".config", "stargate")
	args := os.Args[1:]
	if len(args) >= 2 && args[0] == "--dir" {
		dir = args[1]
		args = args[2:]
	}
	if len(args) == 1 && args[0] == "init" {
		return generate(dir)
	}
	if len(args) == 3 && args[0] == "request" {
		if err := prepareClient(dir); err != nil {
			return err
		}
	}
	c, err := loadConfig(dir)
	if err != nil {
		return err
	}
	if len(args) > 0 && (args[0] == "request" || args[0] == "approve" || args[0] == "accept") {
		return c.pairing(dir, args)
	}
	if len(args) == 1 && args[0] == "serve" {
		return c.listen(dir)
	}
	if len(args) >= 3 && args[0] == "connect" {
		return c.dial(dir, args[1], args[2:])
	}
	return errors.New("usage: stargate-link [--dir DIR] init | serve | connect PEER OPERATION ... | request IP ID | approve REQUEST | accept ALIAS IP ID REPLY")
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
