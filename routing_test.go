package main

import (
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestMigrateLegacyRoutingConfig(t *testing.T) {
	legacyJSON := `{
		"globalProxy": false,
		"ruleOrder": "block_proxy_direct",
		"bypassRussia": true,
		"directRules": [
			"localhost",
			"geoip:private",
			"domain:example.ru",
			"10.0.0.0/8",
			"203.0.113.0/24",
			"bad/cidr/here",
			"# comment"
		],
		"proxyRules": ["*.blocked.example", "198.51.100.7"],
		"blockRules": ["ads.example.com"],
		"customDomains": ["custom.test"],
		"customIPs": ["192.0.2.5"],
		"bypassApps": ["C:\\Program Files\\MyApp\\app.exe"],
		"perAppMode": "direct",
		"selectedApps": [{"name": "Telegram", "path": "telegram.exe"}]
	}`

	cfg, migrated, err := migrateRoutingConfig([]byte(legacyJSON))
	if err != nil {
		t.Fatalf("unexpected migration error: %v", err)
	}
	if !migrated {
		t.Fatalf("expected migrated=true for legacy config")
	}
	if cfg.Version != routingSchemaVersion {
		t.Errorf("expected version %d, got %d", routingSchemaVersion, cfg.Version)
	}
	if cfg.Mode != RoutingModeRule {
		t.Errorf("expected mode %q, got %q", RoutingModeRule, cfg.Mode)
	}
	if cfg.RuleOrder != RuleOrderBlockProxyDirect {
		t.Errorf("expected ruleOrder %q, got %q", RuleOrderBlockProxyDirect, cfg.RuleOrder)
	}

	hasPreset := func(id string) bool {
		for _, p := range cfg.Presets {
			if p == id {
				return true
			}
		}
		return false
	}
	if !hasPreset("lan") || !hasPreset("ru_services") {
		t.Errorf("expected lan and ru_services presets, got %v", cfg.Presets)
	}

	// Ensure invalid CIDR, comments, geoip tags, and duplicate LAN entries were skipped.
	found := make(map[string]string)
	for _, r := range cfg.Rules {
		found[r.Type+":"+r.Value] = r.Action
	}
	checks := map[string]string{
		"domain_suffix:example.ru":      RuleActionDirect,
		"cidr:203.0.113.0/24":           RuleActionDirect,
		"domain_suffix:blocked.example": RuleActionProxy,
		"ip:198.51.100.7":               RuleActionProxy,
		"domain:ads.example.com":        RuleActionBlock,
		"domain:custom.test":            RuleActionDirect,
		"ip:192.0.2.5":                  RuleActionDirect,
		"process:app.exe":               RuleActionDirect,
	}
	for k, want := range checks {
		if got, ok := found[k]; !ok || got != want {
			t.Errorf("rule %s: got (%q, %v), want (%q, true)", k, got, ok, want)
		}
	}
}

func TestValidateRoutingRule(t *testing.T) {
	valid := []RoutingRule{
		{Type: RuleTypeDomain, Value: "Example.COM.", Action: RuleActionDirect, Enabled: true},
		{Type: RuleTypeDomainSuffix, Value: "*.Sub.Example.org", Action: RuleActionProxy, Enabled: true},
		{Type: RuleTypeDomainKeyword, Value: "tracker", Action: RuleActionBlock, Enabled: true},
		{Type: RuleTypeCIDR, Value: "198.51.100.5/24", Action: RuleActionDirect, Enabled: true},
		{Type: RuleTypeIP, Value: "2001:db8::1", Action: RuleActionProxy, Enabled: true},
		{Type: RuleTypeProcess, Value: "steam.exe", Action: RuleActionDirect, Enabled: true},
	}
	for i := range valid {
		if err := validateRoutingRule(&valid[i]); err != nil {
			t.Errorf("expected valid rule %+v, got error: %v", valid[i], err)
		}
	}
	if valid[0].Value != "example.com" {
		t.Errorf("expected normalized domain example.com, got %q", valid[0].Value)
	}
	if valid[1].Value != "sub.example.org" {
		t.Errorf("expected normalized suffix sub.example.org, got %q", valid[1].Value)
	}
	if valid[3].Value != "198.51.100.0/24" {
		t.Errorf("expected masked CIDR 198.51.100.0/24, got %q", valid[3].Value)
	}

	invalid := []RoutingRule{
		{Type: RuleTypeCIDR, Value: "999.0.0.1/24", Action: RuleActionDirect},
		{Type: RuleTypeIP, Value: "not-an-ip", Action: RuleActionDirect},
		{Type: RuleTypeDomain, Value: "bad host/path", Action: RuleActionDirect},
		{Type: RuleTypeDomain, Value: "a\nb.com", Action: RuleActionDirect},
		{Type: RuleTypeDomainKeyword, Value: "x", Action: RuleActionBlock},
		{Type: RuleTypeDomain, Value: "example.com", Action: "invalid"},
		{Type: "unknown", Value: "example.com", Action: RuleActionDirect},
	}
	for _, r := range invalid {
		if err := validateRoutingRule(&r); err == nil {
			t.Errorf("expected error for invalid rule %+v, got nil", r)
		}
	}
}

func TestExtractTargetExeNamesNoDirectoryScan(t *testing.T) {
	dir := t.TempDir()
	cfg := RoutingConfig{
		Version:    routingSchemaVersion,
		Mode:       RoutingModeGlobal,
		PerAppMode: PerAppModeDirect,
		SelectedApps: []AppItem{
			{Name: "My Tool", Path: filepath.Join(dir, "mytool.exe")},
			{Name: "Duplicate Tool", Path: filepath.Join(dir, "MYTOOL.EXE")},
		},
		Rules: []RoutingRule{
			{Type: RuleTypeProcess, Value: "discord.exe", Action: RuleActionDirect, Enabled: true},
			{Type: RuleTypeProcess, Value: "disabled.exe", Action: RuleActionDirect, Enabled: false},
			{Type: RuleTypeProcess, Value: "browser.exe", Action: RuleActionProxy, Enabled: true},
		},
	}

	names := extractTargetExeNames(cfg)
	if len(names) != 2 || names[0] != "discord.exe" || names[1] != "mytool.exe" {
		t.Errorf("expected [discord.exe mytool.exe], got %v", names)
	}
}

func TestBuildTunRouteConfigAndYAML(t *testing.T) {
	mockResolve := func(host string) []netip.Addr {
		switch host {
		case "vpn.example.com":
			return []netip.Addr{netip.MustParseAddr("203.0.113.10")}
		case "direct.test":
			return []netip.Addr{netip.MustParseAddr("198.51.100.20")}
		case "proxy.test":
			return []netip.Addr{netip.MustParseAddr("192.0.2.30")}
		default:
			return nil
		}
	}

	var logs []string
	logFn := func(_, msg string) { logs = append(logs, msg) }

	// Global mode
	globalCfg := RoutingConfig{
		Version: routingSchemaVersion,
		Mode:    RoutingModeGlobal,
		Presets: []string{"lan"},
		Rules: []RoutingRule{
			{Type: RuleTypeDomain, Value: "direct.test", Action: RuleActionDirect, Enabled: true},
			{Type: RuleTypeDomain, Value: "ads.test", Action: RuleActionBlock, Enabled: true},
		},
	}
	v4, v6, v4Ex, _ := buildTunRouteConfig("vpn.example.com", globalCfg, mockResolve, logFn)
	if len(v4) != 1 || v4[0] != "0.0.0.0/0" {
		t.Errorf("global v4 routes = %v, want [0.0.0.0/0]", v4)
	}
	if len(v6) != 1 || v6[0] != "fc00::/7" {
		t.Errorf("global v6 routes = %v, want [fc00::/7]", v6)
	}
	joinedEx := strings.Join(v4Ex, ",")
	if !strings.Contains(joinedEx, "203.0.113.10/32") || !strings.Contains(joinedEx, "198.51.100.20/32") {
		t.Errorf("expected server & direct IPs in v4Exclude, got %v", v4Ex)
	}
	if len(logs) == 0 {
		t.Errorf("expected debug notice for block rule")
	}

	// Rule (split-tunnel) mode
	ruleCfg := RoutingConfig{
		Version: routingSchemaVersion,
		Mode:    RoutingModeRule,
		Rules: []RoutingRule{
			{Type: RuleTypeDomain, Value: "proxy.test", Action: RuleActionProxy, Enabled: true},
		},
	}
	rv4, _, _, _ := buildTunRouteConfig("vpn.example.com", ruleCfg, mockResolve, nil)
	if len(rv4) != 1 || rv4[0] != "192.0.2.30/32" {
		t.Errorf("rule mode v4 routes = %v, want [192.0.2.30/32]", rv4)
	}

	// Ensure YAML quotes special characters and emits no unsupported acl: block.
	prof := &Profile{
		Server: "vpn.example.com:443",
		Auth:   "user:pass#123",
		Obfs:   "webrtc",
		SNI:    "cdn.example.com",
	}
	yamlOut := generateRuntimeYAML(prof, "tun", globalCfg, mockResolve, nil)
	if strings.Contains(yamlOut, "\nacl:") {
		t.Errorf("generated YAML must not contain unsupported acl section")
	}
	if !strings.Contains(yamlOut, `auth: "user:pass#123"`) {
		t.Errorf("expected safely quoted auth in YAML, got:\n%s", yamlOut)
	}
}

func TestBuildProxyOverride(t *testing.T) {
	cfg := RoutingConfig{
		Version: routingSchemaVersion,
		Mode:    RoutingModeGlobal,
		Presets: []string{"lan", "telegram"},
		Rules: []RoutingRule{
			{Type: RuleTypeDomainSuffix, Value: "example.local", Action: RuleActionDirect, Enabled: true},
			{Type: RuleTypeDomainKeyword, Value: "intranet", Action: RuleActionDirect, Enabled: true},
			{Type: RuleTypeCIDR, Value: "203.0.113.0/24", Action: RuleActionDirect, Enabled: true},
		},
	}
	override := buildProxyOverride(cfg)
	for _, want := range []string{"<local>", "*.telegram.org", "*.example.local", "*intranet*", "203.0.113.*"} {
		if !strings.Contains(override, want) {
			t.Errorf("expected %q in ProxyOverride %q", want, override)
		}
	}

	directCfg := RoutingConfig{Mode: RoutingModeDirect}
	if got := buildProxyOverride(directCfg); got != "*" {
		t.Errorf("expected * in direct mode, got %q", got)
	}
}

func TestSafeUTF8Slicing(t *testing.T) {
	text := "Привет мир — Aetheria Тест 🚀"
	data := []byte(text)
	for max := 1; max < len(data); max++ {
		if p := safeUTF8Prefix(data, max); !utf8.ValidString(p) {
			t.Fatalf("safeUTF8Prefix(%d) produced invalid UTF-8: %q", max, p)
		}
		if s := safeUTF8Suffix(data, max); !utf8.ValidString(s) {
			t.Fatalf("safeUTF8Suffix(%d) produced invalid UTF-8: %q", max, s)
		}
	}
}
