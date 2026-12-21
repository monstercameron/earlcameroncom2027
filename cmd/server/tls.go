//go:build !js || !wasm

package main

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// tlsConfig is shared by the TCP listener (HTTP/1.1 and HTTP/2 by ALPN) and
// the QUIC listener (HTTP/3); each clones it and sets its own NextProtos.
// The certificate comes from a certStore, which swaps in renewals without a
// restart.
func tlsConfig(c config, logger *slog.Logger) (*tls.Config, *certStore, error) {
	var s *certStore
	switch {
	case c.certFile != "" && c.keyFile != "":
		s = fileCerts(c.certFile, c.keyFile, logger)
	case c.selfSigned:
		s = selfSignedCerts(c.hosts, logger)
	default:
		return nil, nil, errors.New("TLS needs TLS_CERT_FILE and TLS_KEY_FILE, or TLS_SELF_SIGNED=1")
	}
	// A certificate that cannot be loaded at start is fatal: the process
	// exits and the orchestrator restarts it with backoff. Later failures
	// only log and keep the certificate already in use.
	if err := s.Reload("start"); err != nil {
		return nil, nil, err
	}
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: s.get,
	}, s, nil
}

// certStore holds the serving certificate. Reload replaces it atomically
// and keeps the old one if the new one does not load; Watch reloads it when
// it changes on disk (cert-manager, certbot, a mounted secret) and warns as
// expiry nears; SIGHUP forces a Reload.
type certStore struct {
	name   string
	load   func() (*tls.Certificate, error)
	stale  func(leaf *x509.Certificate, loaded time.Time) bool
	logger *slog.Logger
	warnIn time.Duration // warn when the certificate expires sooner than this

	cert   atomic.Pointer[tls.Certificate]
	mu     sync.Mutex
	loaded time.Time
	warned time.Time
}

func fileCerts(certFile, keyFile string, logger *slog.Logger) *certStore {
	return &certStore{
		name:   certFile,
		logger: logger,
		warnIn: 14 * 24 * time.Hour,
		load: func() (*tls.Certificate, error) {
			cert, err := tls.LoadX509KeyPair(certFile, keyFile)
			return &cert, err
		},
		stale: func(_ *x509.Certificate, loaded time.Time) bool {
			for _, f := range []string{certFile, keyFile} {
				if fi, err := os.Stat(f); err == nil && fi.ModTime().After(loaded) {
					return true
				}
			}
			return false
		},
	}
}

func selfSignedCerts(hosts []string, logger *slog.Logger) *certStore {
	return &certStore{
		name:   "self-signed",
		logger: logger,
		load:   func() (*tls.Certificate, error) { return selfSigned(hosts) },
		// A throwaway certificate is simply made again before it runs out.
		stale: func(leaf *x509.Certificate, _ time.Time) bool {
			return leaf == nil || time.Until(leaf.NotAfter) < 7*24*time.Hour
		},
	}
}

func (s *certStore) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	if c := s.cert.Load(); c != nil {
		return c, nil
	}
	return nil, errors.New("no certificate loaded")
}

// Reload loads the certificate again; on failure the current one stays.
func (s *certStore) Reload(reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cert, err := s.load()
	if err == nil && cert.Leaf == nil && len(cert.Certificate) > 0 {
		cert.Leaf, err = x509.ParseCertificate(cert.Certificate[0])
	}
	if err == nil && time.Now().After(cert.Leaf.NotAfter) {
		err = fmt.Errorf("certificate expired at %s", cert.Leaf.NotAfter.Format(time.RFC3339))
	}
	if err != nil {
		keep := s.cert.Load() != nil
		s.logger.Error("certificate reload failed", "cert", s.name, "reason", reason, "err", err, "kept_previous", keep)
		return err
	}
	s.cert.Store(cert)
	s.loaded = time.Now()
	s.logger.Info("certificate loaded", "cert", s.name, "reason", reason,
		"subject", cert.Leaf.Subject.CommonName, "dns", cert.Leaf.DNSNames,
		"not_after", cert.Leaf.NotAfter.Format(time.RFC3339))
	return nil
}

// check reloads a changed certificate and warns, at most daily, when the one
// in use is close to expiry.
func (s *certStore) check() {
	s.mu.Lock()
	cur := s.cert.Load()
	var leaf *x509.Certificate
	if cur != nil {
		leaf = cur.Leaf
	}
	stale := s.stale(leaf, s.loaded)
	s.mu.Unlock()
	if stale {
		_ = s.Reload("changed")
		if cur = s.cert.Load(); cur != nil {
			leaf = cur.Leaf
		}
	}
	if leaf == nil || s.warnIn == 0 {
		return
	}
	if left := time.Until(leaf.NotAfter); left < s.warnIn && time.Since(s.warned) > 24*time.Hour {
		s.warned = time.Now()
		s.logger.Warn("certificate expires soon", "cert", s.name,
			"not_after", leaf.NotAfter.Format(time.RFC3339), "hours_left", int(left.Hours()))
	}
}

// Watch checks the certificate every interval until ctx ends.
func (s *certStore) Watch(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.check()
		}
	}
}

// selfSigned makes a short-lived certificate for local and container testing,
// valid for hosts (names and IP addresses). Browsers will warn; never use it
// in front of real visitors.
func selfSigned(hosts []string) (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: hosts[0]},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(30 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, h := range hosts {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
