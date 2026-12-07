package cfapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
)

// PlanRequest defines what the administrator wants to inspect and optionally apply.
type PlanRequest struct {
	Domain              string
	Mode                string // "tunnel" or "proxy"
	OriginIP            string
	ApplyMode           bool
	ApplySSL            bool
	EnableHSTS          bool
	ApplyTurnstile      bool
	TurnstileWidgetMode string
	ApplyOriginCA       bool
	ApplyWAF            bool
}

// PlanItem describes a single proposed change in Cloudflare (dry-run diff).
type PlanItem struct {
	Key     string
	Title   string
	Current string
	Target  string
	Warning string
	Allowed bool
}

// IPLeakFinding represents a single origin-IP exposure check in zone DNS.
type IPLeakFinding struct {
	Status string // "OK" or "WARN"
	Target string
	Detail string
	Hint   string
}

// PlanResult contains the complete read-only Plan diff, capability summary, and IP leak checklist.
type PlanResult struct {
	Zone         *Zone
	AccountID    string
	Capabilities *Capabilities
	Items        []PlanItem
	IPLeaks      []IPLeakFinding
}

// BuildPlan performs a strictly read-only inspection of the Cloudflare zone and account,
// returning a dry-run diff and origin-IP leak checklist without making any changes.
func BuildPlan(ctx context.Context, client Client, req PlanRequest) (*PlanResult, error) {
	host := normalizeDomainHost(req.Domain)
	if host == "" {
		return nil, fmt.Errorf("site domain is required to build a plan")
	}

	if _, err := client.VerifyToken(ctx); err != nil {
		return nil, fmt.Errorf("token verification failed: %w", err)
	}

	zone, err := client.FindZoneByDomain(ctx, host)
	if err != nil {
		return nil, err
	}

	caps, err := client.ProbeCapabilities(ctx, zone.Account.ID, zone.ID)
	if err != nil {
		return nil, err
	}

	res := &PlanResult{
		Zone:         zone,
		AccountID:    zone.Account.ID,
		Capabilities: caps,
	}

	var dnsRecords []DNSRecord
	if caps.DNSRead {
		if recs, listErr := client.ListDNSRecords(ctx, zone.ID); listErr == nil {
			dnsRecords = recs
		}
	}

	// 1. Mode (Tunnel or Proxy)
	if req.ApplyMode {
		switch req.Mode {
		case "tunnel":
			cur := "no matching tunnel"
			if caps.TunnelRead {
				if tuns, tErr := client.ListTunnels(ctx, zone.Account.ID, tunnelNameForHost(host)); tErr == nil && len(tuns) > 0 {
					cur = fmt.Sprintf("tunnel %s (%s)", tuns[0].Name, tuns[0].Status)
				}
			}
			res.Items = append(res.Items, PlanItem{
				Key:     "tunnel",
				Title:   "Cloudflare Tunnel (cfd_tunnel) + Proxied CNAME",
				Current: cur,
				Target:  fmt.Sprintf("%s -> http://simplecms:8080 (fallback http_status:404) + CNAME %s -> <id>.cfargotunnel.com", host, host),
				Allowed: caps.TunnelRead && caps.DNSRead,
				Warning: missingMsg(caps.TunnelRead && caps.DNSRead, "Requires Account -> Cloudflare Tunnel: Edit and Zone -> DNS: Edit"),
			})
		case "proxy":
			recType := "A"
			ipVal := strings.TrimSpace(req.OriginIP)
			cur := "not set"
			if parsed, pErr := netip.ParseAddr(ipVal); pErr == nil && parsed.Is6() {
				recType = "AAAA"
			}
			for _, r := range dnsRecords {
				if strings.EqualFold(r.Name, host) && (r.Type == "A" || r.Type == "AAAA") {
					prox := r.Proxied != nil && *r.Proxied
					cur = fmt.Sprintf("%s %s (proxied=%v)", r.Type, r.Content, prox)
					break
				}
			}
			allowed := caps.DNSRead && ipVal != ""
			warn := missingMsg(caps.DNSRead, "Requires Zone -> DNS: Edit")
			if ipVal == "" {
				warn = "Origin server IP is required for Proxy mode (auto-detection is disabled)."
			}
			res.Items = append(res.Items, PlanItem{
				Key:     "proxy",
				Title:   "Proxied DNS Record",
				Current: cur,
				Target:  fmt.Sprintf("%s %s -> %s (proxied=true)", recType, host, ipVal),
				Allowed: allowed,
				Warning: warn,
			})
		}
	}

	// 2. SSL/TLS & Security Settings
	if req.ApplySSL {
		curSSL := readSettingString(ctx, client, zone.ID, "ssl", caps.SettingsRead)
		curHTTPS := readSettingString(ctx, client, zone.ID, "always_use_https", caps.SettingsRead)
		curTLS := readSettingString(ctx, client, zone.ID, "min_tls_version", caps.SettingsRead)
		targetSSL := "full"
		if req.ApplyOriginCA {
			targetSSL = "strict"
		}
		hstsNote := "HSTS disabled"
		if req.EnableHSTS {
			hstsNote = "HSTS ENABLED (max-age=31536000; difficult to roll back once cached by browsers)"
		}
		res.Items = append(res.Items, PlanItem{
			Key:     "ssl",
			Title:   "SSL/TLS & Zone Security Hardening",
			Current: fmt.Sprintf("ssl=%s, always_use_https=%s, min_tls=%s", curSSL, curHTTPS, curTLS),
			Target:  fmt.Sprintf("ssl=%s, always_use_https=on, min_tls=1.2, automatic_https_rewrites=on, %s", targetSSL, hstsNote),
			Allowed: caps.SettingsRead,
			Warning: missingMsg(caps.SettingsRead, "Requires Zone -> Zone Settings: Edit"),
		})
	}

	// 3. Turnstile Widget
	if req.ApplyTurnstile {
		curTS := "not provisioned"
		if caps.Turnstile {
			if widgets, wErr := client.ListTurnstileWidgets(ctx, zone.Account.ID); wErr == nil {
				for _, w := range widgets {
					for _, d := range w.Domains {
						if strings.EqualFold(d, host) || strings.EqualFold(d, zone.Name) {
							curTS = fmt.Sprintf("widget %q (%s)", w.Name, w.SiteKey)
							break
						}
					}
				}
			}
		}
		wm := req.TurnstileWidgetMode
		if wm == "" {
			wm = "managed"
		}
		res.Items = append(res.Items, PlanItem{
			Key:     "turnstile",
			Title:   "Cloudflare Turnstile Widget + Login Protection",
			Current: curTS,
			Target:  fmt.Sprintf("Create/reuse widget for %s (mode=%s) and enable SimpleCMS login Turnstile", host, wm),
			Allowed: caps.Turnstile,
			Warning: missingMsg(caps.Turnstile, "Requires Account -> Turnstile: Edit"),
		})
	}

	// 4. Origin CA Certificate
	if req.ApplyOriginCA {
		res.Items = append(res.Items, PlanItem{
			Key:     "origin_ca",
			Title:   "Origin CA Certificate (15y ECDSA P-256)",
			Current: "local CSR -> Cloudflare Origin CA",
			Target:  fmt.Sprintf("Issue certificate for %s, *.%s (downloaded once; key never stored on server)", zone.Name, zone.Name),
			Allowed: caps.OriginCA,
			Warning: missingMsg(caps.OriginCA, "Requires Zone -> SSL and Certificates: Edit (API Token Bearer auth)"),
		})
	}

	// 5. Optional WAF rule for /_sysadmin
	if req.ApplyWAF {
		curWAF := "not configured"
		if caps.WAF {
			if rs, wErr := client.GetWAFRuleset(ctx, zone.ID); wErr == nil {
				curWAF = fmt.Sprintf("%d custom rule(s)", len(rs.Rules))
			}
		}
		res.Items = append(res.Items, PlanItem{
			Key:     "waf",
			Title:   "WAF Managed Challenge on /_sysadmin*",
			Current: curWAF,
			Target:  `Add rule: starts_with(http.request.uri.path, "/_sysadmin") -> managed_challenge`,
			Allowed: caps.WAF,
			Warning: missingMsg(caps.WAF, "Requires Zone -> Zone WAF: Edit"),
		})
	}

	// 6. Read-only Origin IP Leak Checklist
	res.IPLeaks = CheckIPLeaks(dnsRecords, req.OriginIP)
	return res, nil
}

// CheckIPLeaks inspects DNS records for unproxied A/AAAA records, risky subdomains,
// and SPF/MX records that expose origin IP addresses.
func CheckIPLeaks(records []DNSRecord, knownOriginIP string) []IPLeakFinding {
	var findings []IPLeakFinding
	knownOriginIP = strings.TrimSpace(knownOriginIP)

	for _, rec := range records {
		typ := strings.ToUpper(rec.Type)
		name := strings.ToLower(rec.Name)
		proxied := rec.Proxied != nil && *rec.Proxied

		if (typ == "A" || typ == "AAAA") && !proxied {
			detail := fmt.Sprintf("Unproxied %s record %s -> %s", typ, rec.Name, rec.Content)
			if strings.HasPrefix(name, "mail.") || strings.HasPrefix(name, "dev.") || strings.HasPrefix(name, "direct.") || strings.HasPrefix(name, "ssh.") {
				detail += " (sensitive subdomain exposes origin IP)"
			}
			findings = append(findings, IPLeakFinding{
				Status: "WARN",
				Target: rec.Name,
				Detail: detail,
				Hint:   "Enable Cloudflare Proxy (orange cloud), move mail/dev to a separate host IP, or delete unused direct DNS records.",
			})
		}

		if typ == "MX" {
			findings = append(findings, IPLeakFinding{
				Status: "WARN",
				Target: rec.Name,
				Detail: fmt.Sprintf("MX record points to %s — verify mail server is NOT hosted on the same origin IP", rec.Content),
				Hint:   "Use a dedicated mail relay/provider or separate server IP so MX lookups do not reveal SimpleCMS origin IP.",
			})
		}

		if typ == "TXT" && strings.Contains(strings.ToLower(rec.Content), "v=spf1") {
			lower := strings.ToLower(rec.Content)
			if strings.Contains(lower, "ip4:") || strings.Contains(lower, "ip6:") || (knownOriginIP != "" && strings.Contains(rec.Content, knownOriginIP)) {
				findings = append(findings, IPLeakFinding{
					Status: "WARN",
					Target: rec.Name,
					Detail: "SPF TXT record contains explicit ip4:/ip6: ranges that may disclose origin server IP",
					Hint:   "Use include:<mail-provider> in SPF instead of listing the web server's raw IP.",
				})
			}
		}
	}

	if len(findings) == 0 {
		findings = append(findings, IPLeakFinding{
			Status: "OK",
			Target: "DNS Zone",
			Detail: "No unproxied A/AAAA or IP-leaking SPF records detected in active DNS.",
			Hint:   "Note: historical DNS records in public passive-DNS databases cannot be retroactively erased; rotate origin IP if it was ever exposed.",
		})
	} else {
		findings = append(findings, IPLeakFinding{
			Status: "WARN",
			Target: "DNS History",
			Detail: "Public passive-DNS archives retain historical A/AAAA records even after enabling Proxy or Tunnel.",
			Hint:   "If the origin IP was previously public, consider migrating to a fresh server IP and enabling Origin Lock / Tunnel.",
		})
	}

	return findings
}

func readSettingString(ctx context.Context, client Client, zoneID, id string, allowed bool) string {
	if !allowed {
		return "unknown (missing Zone Settings permission)"
	}
	s, err := client.GetZoneSetting(ctx, zoneID, id)
	if err != nil || s == nil {
		return "unknown"
	}
	var str string
	if err := json.Unmarshal(s.Value, &str); err == nil {
		return str
	}
	return string(s.Value)
}

func missingMsg(ok bool, msg string) string {
	if ok {
		return ""
	}
	return msg
}

func tunnelNameForHost(host string) string {
	clean := strings.NewReplacer(".", "-", "_", "-").Replace(strings.ToLower(host))
	if clean == "" {
		return "simplecms-tunnel"
	}
	return "simplecms-" + clean
}
