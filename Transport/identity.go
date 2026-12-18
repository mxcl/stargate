package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const protocol = "stargate/1"
const name = "stargate.invalid"

var tailnet = netip.MustParsePrefix("100.64.0.0/10")

type Peer struct {
	IP          string
	ID          string
	Certificate string
}
type Config struct {
	Address string
	Owner   uint64
	Peers   map[string]Peer
	Daemon  string
	Root    string
	Backup  bool
	// Used only for a dedicated deployment with a separate state store.
	State string
}

func generate(dir string) error {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	now := time.Now()
	t := &x509.Certificate{SerialNumber: new(big.Int).SetBytes(pub[:16]), DNSNames: []string{name},
		NotBefore: now.Add(-time.Hour), NotAfter: now.AddDate(2, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, t, t, pub, priv)
	if err != nil {
		return err
	}
	key, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	for _, item := range []struct {
		file, kind string
		data       []byte
	}{{"node.key", "PRIVATE KEY", key}, {"node.crt", "CERTIFICATE", cert}} {
		f, err := os.OpenFile(filepath.Join(dir, item.file), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		err = pem.Encode(f, &pem.Block{Type: item.kind, Bytes: item.data})
		cerr := f.Close()
		if err != nil {
			return err
		}
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

func credentials(dir string, p Peer, server bool) (*tls.Config, error) {
	if p.Certificate == "" || filepath.Base(p.Certificate) != p.Certificate {
		return nil, errors.New("missing peer certificate")
	}
	own, err := tls.LoadX509KeyPair(filepath.Join(dir, "node.crt"), filepath.Join(dir, "node.key"))
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(dir, p.Certificate))
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("invalid enrolled certificate")
	}
	pin, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(pin)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{own}, NextProtos: []string{protocol},
		VerifyConnection: func(s tls.ConnectionState) error {
			if s.NegotiatedProtocol != protocol || len(s.PeerCertificates) != 1 || !bytes.Equal(s.PeerCertificates[0].Raw, pin.Raw) {
				return errors.New("wrong Stargate identity or protocol")
			}
			return nil
		}}
	if server {
		cfg.ClientAuth = tls.RequireAndVerifyClientCert
		cfg.ClientCAs = pool
	} else {
		cfg.RootCAs = pool
		cfg.ServerName = name
	}
	return cfg, nil
}

type Identity struct {
	Node struct {
		StableID string
		User     uint64
		Tags     []string
	}
	UserProfile struct{ ID uint64 }
}

func whois(addr string) (Identity, error) {
	var id Identity
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if runtime.GOOS == "darwin" {
		// The Mac app exposes LocalAPI through its bundled CLI.
		cmd := exec.CommandContext(ctx, "/Applications/Tailscale.app/Contents/MacOS/Tailscale", "whois", "--json", "--proto=tcp", addr)
		cmd.Env = append(os.Environ(), "TAILSCALE_BE_CLI=1")
		data, err := cmd.Output()
		if err != nil {
			return id, fmt.Errorf("tailscale whois: %w", err)
		}
		err = json.Unmarshal(data, &id)
		return id, err
	}
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "/var/run/tailscale/tailscaled.sock")
	}}
	req, err := http.NewRequestWithContext(ctx, "GET", "http://local-tailscaled.sock/localapi/v0/whois?proto=tcp&addr="+url.QueryEscape(addr), nil)
	if err != nil {
		return id, err
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return id, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return id, fmt.Errorf("tailscale whois: HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&id)
	return id, err
}

func (c Config) authorize(p Peer, addr netip.AddrPort, id Identity) error {
	if !tailnet.Contains(addr.Addr()) || p.IP != addr.Addr().String() || p.ID == "" || p.ID != id.Node.StableID ||
		c.Owner == 0 || id.UserProfile.ID != c.Owner || id.Node.User != c.Owner || len(id.Node.Tags) != 0 {
		return errors.New("Tailscale peer not enrolled or wrong owner")
	}
	return nil
}

func (c Config) authenticate(dir string, conn *net.TCPConn, p Peer, server bool) (*tls.Conn, error) {
	addr := conn.RemoteAddr().(*net.TCPAddr).AddrPort()
	if p.IP != addr.Addr().String() {
		return nil, errors.New("unrecognized peer IP")
	}
	id, err := whois(addr.String())
	if err != nil {
		return nil, err
	}
	if err = c.authorize(p, addr, id); err != nil {
		return nil, err
	}
	cfg, err := credentials(dir, p, server)
	if err != nil {
		return nil, err
	}
	var t *tls.Conn
	if server {
		t = tls.Server(conn, cfg)
	} else {
		t = tls.Client(conn, cfg)
	}
	if err = t.Handshake(); err != nil {
		return nil, err
	}
	return t, nil
}
