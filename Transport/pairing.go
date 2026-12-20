package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"
)

// Cards travel through a user-controlled channel. Only the public leaf is exchanged.
// The peer must also pass the ordinary WhoIs and mutual TLS checks on every dial.
type card struct {
	Version      int
	From, To, IP string
	Leaf         []byte
	Root         string
}

func (a card) encode() string {
	data, _ := json.Marshal(a)
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeCard(code string) (card, error) {
	var a card
	if len(code) > 16384 {
		return a, errors.New("pairing code too long")
	}
	data, err := base64.RawURLEncoding.DecodeString(code)
	if err != nil || json.Unmarshal(data, &a) != nil || a.Version != 1 || a.From == "" || a.To == "" || a.From == a.To {
		return card{}, errors.New("invalid Stargate pairing code")
	}
	return a, nil
}

func (c Config) device(ip string) (string, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || !tailnet.Contains(addr) {
		return "", errors.New("invalid Tailscale IP")
	}
	port := netip.AddrPortFrom(addr, 7298)
	identity, err := whois(port.String())
	if err != nil {
		return "", err
	}
	p := Peer{IP: ip, ID: identity.Node.StableID}
	return p.ID, c.authorize(p, port, identity)
}

func (c Config) ownCard(dir, to string, lookup func(string) (string, error)) (card, error) {
	addr, err := netip.ParseAddrPort(c.Address)
	if err != nil {
		return card{}, err
	}
	ip := addr.Addr().String()
	id, err := lookup(ip)
	if err != nil {
		return card{}, err
	}
	pair, err := tls.LoadX509KeyPair(filepath.Join(dir, "node.crt"), filepath.Join(dir, "node.key"))
	if err != nil {
		return card{}, err
	}
	return card{Version: 1, From: id, To: to, IP: ip, Leaf: pair.Certificate[0]}, nil
}

var validAlias = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

func (a card) validate(self, expected, ip string) error {
	if a.Version != 1 || a.From != expected || a.To != self || self == expected || a.IP != ip {
		return errors.New("pairing code is for another device")
	}
	cert, err := x509.ParseCertificate(a.Leaf)
	if err != nil {
		return err
	}
	if cert.IsCA || time.Now().Before(cert.NotBefore) || time.Now().After(cert.NotAfter) || cert.VerifyHostname(name) != nil {
		return errors.New("invalid or expired Stargate certificate")
	}
	return nil
}

func loadConfig(dir string) (Config, error) {
	var c Config
	data, err := os.ReadFile(filepath.Join(dir, "transport.json"))
	if err != nil {
		return c, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(&c)
	return c, err
}

func writeConfig(dir string, c Config) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".transport-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, "transport.json"))
}

func enroll(dir, alias string, a card, c Config) error {
	if !validAlias.MatchString(alias) {
		return errors.New("use a simple peer alias")
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".pair.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	fresh, err := loadConfig(dir)
	if err != nil {
		return err
	}
	if fresh.Address != c.Address || fresh.Owner != c.Owner {
		return errors.New("device configuration changed")
	}
	for key, p := range fresh.Peers {
		if !strings.EqualFold(key, alias) && p.IP != a.IP && p.ID != a.From {
			continue
		}
		if key == alias && p.IP == a.IP && p.ID == a.From {
			data, err := os.ReadFile(filepath.Join(dir, p.Certificate))
			block, _ := pem.Decode(data)
			if err == nil && block != nil && bytes.Equal(block.Bytes, a.Leaf) {
				return nil
			}
		}
		return errors.New("alias, address or device already enrolled with a different pin or name")
	}
	f, err := os.CreateTemp(dir, "peer-*.crt")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	err = pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: a.Leaf})
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if fresh.Peers == nil {
		fresh.Peers = map[string]Peer{}
	}
	fresh.Peers[alias] = Peer{IP: a.IP, ID: a.From, Certificate: filepath.Base(f.Name())}
	err = writeConfig(dir, fresh)
	return err
}

func (c Config) pairing(dir string, args []string) error {
	return c.exchange(dir, args, c.device, os.Stdout)
}

func (c Config) exchange(dir string, args []string, lookup func(string) (string, error), out io.Writer) error {
	if len(args) == 3 && args[0] == "request" {
		id, err := lookup(args[1])
		if err != nil {
			return err
		}
		if id != args[2] {
			return errors.New("selected device changed")
		}
		request, err := c.ownCard(dir, id, lookup)
		if err != nil {
			return err
		}
		fmt.Fprintln(out, request.encode())
		return nil
	}
	approve := len(args) == 2 && args[0] == "approve"
	accept := len(args) == 5 && args[0] == "accept"
	if !approve && !accept {
		return errors.New("expected request IP ID, approve REQUEST or accept ALIAS IP ID REPLY")
	}
	other, err := decodeCard(args[len(args)-1])
	if err != nil {
		return err
	}
	if approve && (other.Root != "" || !filepath.IsAbs(c.Root) || !filepath.IsAbs(c.Daemon)) {
		return errors.New("approve requests on a configured Stargate receiver")
	}
	if accept && (!filepath.IsAbs(other.Root) || other.IP != args[2] || other.From != args[3]) {
		return errors.New("reply does not match this device selection")
	}
	id, err := lookup(other.IP)
	if err != nil {
		return err
	}
	own, err := c.ownCard(dir, id, lookup)
	if err != nil {
		return err
	}
	if err = other.validate(own.From, id, other.IP); err != nil {
		return err
	}
	alias := args[1]
	if approve {
		alias = id
	}
	if err = enroll(dir, alias, other, c); err != nil {
		return err
	}
	if approve {
		own.Root = c.Root
		fmt.Fprintln(out, own.encode())
	} else {
		fmt.Fprintln(out, other.Root)
	}
	return nil
}

// A fresh client can enroll without a listener or a pre-existing transport file.
func prepareClient(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".pair.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	if _, err = os.Lstat(filepath.Join(dir, "transport.json")); !os.IsNotExist(err) {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cli := "tailscale"
	if runtime.GOOS == "darwin" {
		cli = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	}
	cmd := exec.CommandContext(ctx, cli, "status", "--json")
	cmd.Env = append(os.Environ(), "TAILSCALE_BE_CLI=1")
	data, err := cmd.Output()
	if err != nil {
		return err
	}
	var status struct {
		Self struct {
			ID           string
			UserID       uint64
			TailscaleIPs []string
		}
	}
	if err = json.Unmarshal(data, &status); err != nil {
		return err
	}
	for _, ip := range status.Self.TailscaleIPs {
		addr, err := netip.ParseAddr(ip)
		if err != nil || !tailnet.Contains(addr) {
			continue
		}
		c := Config{Address: ip + ":7298", Owner: status.Self.UserID, Peers: map[string]Peer{}}
		if id, e := c.device(ip); e != nil || id != status.Self.ID {
			return errors.New("could not verify local Tailscale identity")
		}
		if _, e := os.Lstat(filepath.Join(dir, "node.key")); os.IsNotExist(e) {
			if err = generate(dir); err != nil {
				return err
			}
		}
		if _, err = c.ownCard(dir, "", c.device); err != nil {
			return err
		}
		return writeConfig(dir, c)
	}
	return errors.New("no local Tailscale IPv4 address")
}
