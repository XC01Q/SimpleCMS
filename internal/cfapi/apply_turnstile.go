package cfapi

import (
	"context"
	"fmt"
	"strings"
)

// TurnstileApplyResult holds provisioned Turnstile widget credentials.
// Note: Cloudflare only returns Secret upon widget creation.
type TurnstileApplyResult struct {
	SiteKey string
	Secret  string
	Mode    string
	Reused  bool
}

// ApplyTurnstile idempotently finds an existing Turnstile widget for host/zone or creates a new one.
func ApplyTurnstile(ctx context.Context, client Client, accountID, zoneName, rawDomain, widgetMode string) (*TurnstileApplyResult, error) {
	host := normalizeDomainHost(rawDomain)
	if host == "" {
		host = normalizeDomainHost(zoneName)
	}
	if host == "" {
		return nil, fmt.Errorf("domain is required for Turnstile widget")
	}
	if widgetMode == "" {
		widgetMode = "managed"
	}

	widgets, err := client.ListTurnstileWidgets(ctx, accountID)
	if err != nil {
		return nil, fmt.Errorf("list turnstile widgets: %w", err)
	}

	for _, w := range widgets {
		for _, d := range w.Domains {
			if strings.EqualFold(d, host) || (zoneName != "" && strings.EqualFold(d, zoneName)) {
				return &TurnstileApplyResult{
					SiteKey: w.SiteKey,
					Mode:    w.Mode,
					Reused:  true,
				}, nil
			}
		}
	}

	domains := []string{host}
	if zoneName != "" && !strings.EqualFold(zoneName, host) {
		domains = append(domains, zoneName)
	}

	created, err := client.CreateTurnstileWidget(ctx, accountID, "SimpleCMS ("+host+")", domains, widgetMode)
	if err != nil {
		return nil, fmt.Errorf("create turnstile widget: %w", err)
	}

	return &TurnstileApplyResult{
		SiteKey: created.SiteKey,
		Secret:  created.Secret,
		Mode:    created.Mode,
		Reused:  false,
	}, nil
}
