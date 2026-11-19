package agentloop

import (
	"context"
	"encoding/json"
	"regexp"
	"sort"
	"sync"
	"time"

	llm "github.com/archer-developer/miranda-llm"
)

// haLiveContextTool is Home Assistant's own (unprefixed) MCP tool name for
// the live device overview. A server offering it is treated as HA's MCP
// server — no config flag needed, the tool name itself is HA-specific.
const haLiveContextTool = "GetLiveContext"

// haDomainsTTL is how long the exposed-domain list is reused before
// GetLiveContext is asked again. Exposing a new kind of device in HA is
// rare, and the list ends up in every turn's tool schemas, so it should stay
// byte-identical between turns (prompt caching) rather than be re-fetched.
const haDomainsTTL = 10 * time.Minute

// haDomainsRetry is how soon a failed fetch is retried — shorter than the
// TTL so a temporarily unreachable HA doesn't leave the enum off for long.
const haDomainsRetry = time.Minute

// haDomainsFetchTimeout bounds the GetLiveContext call made while composing
// a turn's tools, so a slow HA can't stall the turn itself.
const haDomainsFetchTimeout = 5 * time.Second

// haDomainLine matches one entity's domain in GetLiveContext's YAML-ish
// overview ("  domain: light"). Attributes are indented deeper, so a
// "domain" attribute can't be mistaken for one.
var haDomainLine = regexp.MustCompile(`(?m)^  domain: ([a-z0-9_]+)\s*$`)

// haDomainCache holds the domains of the entities HA exposes to Assist.
type haDomainCache struct {
	mu        sync.Mutex
	domains   []string // sorted; nil until the first successful fetch
	fetchedAt time.Time
}

// typeHADomainArgs rewrites the "domain" argument of every tool on HA's MCP
// server (the server offering GetLiveContext) into an explicit list of
// strings enumerating the domains HA actually exposes.
//
// HA declares GetLiveContext's domain as anyOf [{}, array of strings] — the
// first branch is an untyped schema (HA's "single string" validator has no
// OpenAPI form). Under the claude_code orchestrator Sonnet took that branch
// and wrote the value as a bare token — {"domain": light} — which isn't JSON,
// so the CLI rejected the call before it ever reached Miranda, and the model
// repeated it until the iteration cap (2026-11-18: "включи подсветку в
// кабинете", "включи свет в зале"). A typed list with an enum both rules out
// the bare token and tells the model which domains exist at all; HA accepts a
// list for every tool's domain argument.
//
// When the domain list can't be fetched the argument is still typed as a
// list of strings, just without the enum. The cached schemas are never
// mutated — affected tools get a copy with fresh properties.
func (o *Orchestrator) typeHADomainArgs(ctx context.Context, tools []llm.ToolDef) []llm.ToolDef {
	haServer, liveContext := "", ""
	for _, t := range tools {
		if server, tool, ok := o.tools.ServerAndTool(t.Name); ok && tool == haLiveContextTool {
			haServer, liveContext = server, t.Name
			break
		}
	}
	if haServer == "" {
		return tools
	}

	domains := o.haExposedDomains(ctx, liveContext)
	items := map[string]any{"type": "string"}
	if len(domains) > 0 {
		items["enum"] = domains
	}
	domainSchema := map[string]any{
		"type":  "array",
		"items": items,
		"description": "Filter by entity domain: a JSON list of domain strings, e.g. [\"light\"] or " +
			"[\"light\", \"media_player\"]. Always a list, even for a single domain.",
	}

	for i, t := range tools {
		props, _ := t.Parameters["properties"].(map[string]any)
		if _, ok := props["domain"]; !ok {
			continue
		}
		if server, _, ok := o.tools.ServerAndTool(t.Name); !ok || server != haServer {
			continue
		}
		newProps := make(map[string]any, len(props))
		for k, v := range props {
			newProps[k] = v
		}
		newProps["domain"] = domainSchema
		params := make(map[string]any, len(t.Parameters))
		for k, v := range t.Parameters {
			params[k] = v
		}
		params["properties"] = newProps
		t.Parameters = params
		tools[i] = t
	}
	return tools
}

// haExposedDomains returns the sorted domains of the entities HA exposes,
// from an unfiltered GetLiveContext call cached for haDomainsTTL. On a failed
// fetch it keeps whatever it had before (nil if nothing yet) and retries
// after haDomainsRetry.
func (o *Orchestrator) haExposedDomains(ctx context.Context, liveContextTool string) []string {
	c := &o.haDomains
	c.mu.Lock()
	defer c.mu.Unlock()

	ttl := haDomainsTTL
	if c.domains == nil {
		ttl = haDomainsRetry
	}
	if !c.fetchedAt.IsZero() && time.Since(c.fetchedAt) < ttl {
		return c.domains
	}
	c.fetchedAt = time.Now()

	callCtx, cancel := context.WithTimeout(ctx, haDomainsFetchTimeout)
	defer cancel()
	raw, err := o.tools.Call(callCtx, liveContextTool, "{}")
	if err != nil {
		if o.logger != nil {
			o.logger.Warn("ha: failed to fetch exposed domains, domain argument offered without an enum", "error", err)
		}
		return c.domains
	}
	domains := parseHADomains(raw)
	if len(domains) == 0 {
		if o.logger != nil {
			o.logger.Warn("ha: GetLiveContext listed no domains, domain argument offered without an enum")
		}
		return c.domains
	}
	c.domains = domains
	return c.domains
}

// parseHADomains extracts the distinct entity domains, sorted, from a
// GetLiveContext result — {"success": true, "result": "<overview text>"}.
// Anything else (a failure result, unexpected shape) yields nil.
func parseHADomains(raw string) []string {
	var res struct {
		Success bool   `json:"success"`
		Result  string `json:"result"`
	}
	if err := json.Unmarshal([]byte(raw), &res); err != nil || !res.Success {
		return nil
	}
	seen := map[string]bool{}
	var domains []string
	for _, m := range haDomainLine.FindAllStringSubmatch(res.Result, -1) {
		if !seen[m[1]] {
			seen[m[1]] = true
			domains = append(domains, m[1])
		}
	}
	sort.Strings(domains)
	return domains
}
