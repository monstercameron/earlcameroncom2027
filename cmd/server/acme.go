//go:build !js || !wasm

package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
)

// acmeConfig gets and renews certificates from Let's Encrypt for
// ACME_DOMAINS, so the container can face the internet on its own. The
// account key and certificates live in ACME_CACHE, which must be a writable
// volume (the root filesystem is read-only). Both challenge types work:
// TLS-ALPN-01 on the TLS port and HTTP-01 through the returned wrapper on
// the plain-HTTP port; either port 443 or port 80 reaching the container is
// enough.
func acmeConfig(ctx context.Context, c config, logger *slog.Logger) (*tls.Config, func(http.Handler) http.Handler, error) {
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(c.acmeDomains...),
		Cache:      autocert.DirCache(c.acmeCache),
		Email:      c.acmeEmail,
	}
	if c.acmeDirectory != "" {
		m.Client = &acme.Client{DirectoryURL: c.acmeDirectory}
		// A private ACME server (step-ca, or Pebble in tests) has its own root.
		if c.acmeCAFile != "" {
			pem, err := os.ReadFile(c.acmeCAFile)
			if err != nil {
				return nil, nil, fmt.Errorf("ACME_CA_FILE: %w", err)
			}
			roots := x509.NewCertPool()
			if !roots.AppendCertsFromPEM(pem) {
				return nil, nil, fmt.Errorf("ACME_CA_FILE: no certificates in %s", c.acmeCAFile)
			}
			m.Client.HTTPClient = &http.Client{Timeout: time.Minute, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}}
		}
	}
	// Ask for every name now rather than on the first visitor's handshake, so
	// a misconfigured DNS record or a blocked port shows up in the log at
	// start. The hello advertises ECDSA, the key browsers get.
	go func() {
		for _, d := range c.acmeDomains {
			hello := &tls.ClientHelloInfo{
				ServerName:       d,
				SignatureSchemes: []tls.SignatureScheme{tls.ECDSAWithP256AndSHA256},
				SupportedCurves:  []tls.CurveID{tls.CurveP256},
				CipherSuites:     []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256},
			}
			for attempt := 1; ; attempt++ {
				cert, err := m.GetCertificate(hello)
				if err == nil {
					logger.Info("acme certificate ready", "domain", d, "not_after", cert.Leaf.NotAfter)
					break
				}
				logger.Error("acme certificate failed", "domain", d, "attempt", attempt, "err", err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(min(time.Duration(attempt)*time.Minute, 30*time.Minute)):
				}
			}
		}
	}()
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: m.GetCertificate,
		NextProtos:     []string{acme.ALPNProto},
	}, func(next http.Handler) http.Handler {
		return m.HTTPHandler(next)
	}, nil
}
