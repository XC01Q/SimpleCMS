package cfapi

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"strings"
)

const adminWAFRuleDesc = "SimpleCMS Admin Managed Challenge"

// OriginCAApplyResult holds the one-time issued Origin CA certificate and private key PEM.
// KeyPEM must never be persisted on the server.
type OriginCAApplyResult struct {
	CertID    string
	CertPEM   string
	KeyPEM    string
	ExpiresOn string
}

// ApplyOriginCA generates an ECDSA P-256 private key and CSR locally, then issues a 15-year
// Origin CA certificate via Cloudflare API v4 using Bearer token authentication.
func ApplyOriginCA(ctx context.Context, client Client, zoneName string) (*OriginCAApplyResult, error) {
	zoneName = normalizeDomainHost(zoneName)
	if zoneName == "" {
		return nil, fmt.Errorf("zone name is required for Origin CA certificate")
	}

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("generate ECDSA key: %w", err)
	}

	hostnames := []string{zoneName, "*." + zoneName}
	csrTemplate := &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: zoneName},
		DNSNames: hostnames,
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, csrTemplate, priv)
	if err != nil {
		return nil, fmt.Errorf("create CSR: %w", err)
	}

	var csrBuf bytes.Buffer
	if err := pem.Encode(&csrBuf, &pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}); err != nil {
		return nil, fmt.Errorf("encode CSR PEM: %w", err)
	}

	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, fmt.Errorf("marshal EC key: %w", err)
	}
	var keyBuf bytes.Buffer
	if err := pem.Encode(&keyBuf, &pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}); err != nil {
		return nil, fmt.Errorf("encode EC key PEM: %w", err)
	}

	resp, err := client.CreateOriginCertificate(ctx, OriginCertRequest{
		CSR:               csrBuf.String(),
		Hostnames:         hostnames,
		RequestType:       "origin-ecc",
		RequestedValidity: 5475,
	})
	if err != nil {
		return nil, fmt.Errorf("issue origin certificate: %w", err)
	}

	return &OriginCAApplyResult{
		CertID:    resp.ID,
		CertPEM:   resp.Certificate,
		KeyPEM:    keyBuf.String(),
		ExpiresOn: resp.ExpiresOn,
	}, nil
}

// ApplyAdminWAF idempotently adds a Managed Challenge rule for /_sysadmin*
// to the zone's http_request_firewall_custom ruleset.
func ApplyAdminWAF(ctx context.Context, client Client, zoneID string) (bool, error) {
	var existingRules []WAFRule
	rs, err := client.GetWAFRuleset(ctx, zoneID)
	if err != nil {
		if !isNotFoundAPIError(err) {
			return false, fmt.Errorf("read WAF ruleset: %w", err)
		}
	} else if rs != nil {
		existingRules = rs.Rules
	}

	for _, r := range existingRules {
		if r.Description == adminWAFRuleDesc || strings.Contains(r.Expression, `"/_sysadmin"`) {
			return false, nil
		}
	}

	updated := append(existingRules, WAFRule{
		Expression:  `starts_with(http.request.uri.path, "/_sysadmin")`,
		Action:      "managed_challenge",
		Description: adminWAFRuleDesc,
		Enabled:     true,
	})

	if _, err := client.PutWAFRuleset(ctx, zoneID, updated); err != nil {
		return false, fmt.Errorf("update WAF ruleset: %w", err)
	}
	return true, nil
}
