package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const routingSchemaVersion = 2

const (
	RoutingModeGlobal = "global"
	RoutingModeRule   = "rule"
	RoutingModeDirect = "direct"

	RuleTypeDomain        = "domain"
	RuleTypeDomainSuffix  = "domain_suffix"
	RuleTypeDomainKeyword = "domain_keyword"
	RuleTypeCIDR          = "cidr"
	RuleTypeIP            = "ip"
	RuleTypeProcess       = "process"

	RuleActionDirect = "direct"
	RuleActionProxy  = "proxy"
	RuleActionBlock  = "block"

	RuleOrderBlockDirectProxy = "block_direct_proxy"
	RuleOrderBlockProxyDirect = "block_proxy_direct"

	PerAppModeDefault = "default"
	PerAppModeDirect  = "direct"
)

// RoutingRule represents a single structured routing rule.
type RoutingRule struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Value   string `json:"value"`
	Action  string `json:"action"`
	Enabled bool   `json:"enabled"`
	Comment string `json:"comment,omitempty"`
}

// RoutingPresetInfo describes a built-in opt-in routing preset for the UI.
type RoutingPresetInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	DomainCount int    `json:"domainCount"`
	CIDRCount   int    `json:"cidrCount"`
}

// RoutingConfig is the persisted v2 routing configuration stored in routing.json.
type RoutingConfig struct {
	Version      int           `json:"version"`
	Mode         string        `json:"mode"`
	RuleOrder    string        `json:"ruleOrder"`
	Presets      []string      `json:"presets"`
	Rules        []RoutingRule `json:"rules"`
	PerAppMode   string        `json:"perAppMode"`
	SelectedApps []AppItem     `json:"selectedApps"`
}

type routingPresetDef struct {
	Info             RoutingPresetInfo
	CIDRs            []string
	Domains          []string
	OverridePatterns []string
}

var domainLabelRe = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// builtinRoutingPresets defines clean, opt-in presets applied as direct routes
// when enabled in RoutingConfig.Presets. No app-specific hacks are injected implicitly.
var builtinRoutingPresets = []routingPresetDef{
	{
		Info: RoutingPresetInfo{
			ID:          "lan",
			Name:        "Local & Private Networks",
			Description: "Loopback, RFC1918 LAN, and link-local ranges",
		},
		CIDRs: []string{
			"10.0.0.0/8",
			"127.0.0.0/8",
			"169.254.0.0/16",
			"172.16.0.0/12",
			"192.168.0.0/16",
			"::1/128",
			"fe80::/10",
		},
		Domains: []string{
			"localhost",
		},
		OverridePatterns: []string{
			"<local>",
			"localhost",
			"10.*",
			"127.*",
			"169.254.*",
			"172.16.*",
			"192.168.*",
		},
	},
	{
		Info: RoutingPresetInfo{
			ID:          "ru_services",
			Name:        "Russian Services (Direct)",
			Description: "Major domestic RU subnets and service domains",
		},
		CIDRs: []string{
			"5.255.192.0/18",
			"37.9.64.0/18",
			"37.140.128.0/18",
			"51.250.0.0/16",
			"77.88.0.0/18",
			"84.201.128.0/18",
			"87.240.128.0/18",
			"87.250.224.0/19",
			"90.156.128.0/19",
			"93.158.128.0/18",
			"93.186.224.0/20",
			"95.108.128.0/17",
			"95.142.192.0/20",
			"95.213.0.0/18",
			"130.193.32.0/19",
			"141.8.128.0/18",
			"158.160.0.0/16",
			"178.154.128.0/18",
			"178.249.208.0/20",
			"185.32.187.0/24",
			"185.79.112.0/22",
			"185.195.24.0/22",
			"185.209.60.0/22",
			"194.58.0.0/16",
			"195.208.0.0/16",
			"195.209.0.0/16",
			"213.180.192.0/19",
		},
		Domains: []string{
			"yandex.ru",
			"ya.ru",
			"yastatic.net",
			"sberbank.ru",
			"gosuslugi.ru",
			"vk.com",
			"kinopoisk.ru",
			"tbank.ru",
			"mail.ru",
			"ozon.ru",
			"wildberries.ru",
			"avito.ru",
		},
		OverridePatterns: []string{
			"*.ru",
			"*.рф",
			"*.yandex.*",
			"*.yastatic.net",
			"*.sber*",
			"*.tinkoff*",
			"*.tbank*",
			"*.gosuslugi*",
			"*.vk.com",
			"*.kinopoisk*",
			"*.avito*",
			"*.ozon*",
			"*.wildberries*",
			"*.mail.ru",
		},
	},
	{
		Info: RoutingPresetInfo{
			ID:          "telegram",
			Name:        "Telegram (Direct)",
			Description: "Telegram desktop and media IP ranges",
		},
		CIDRs: []string{
			"91.108.4.0/22",
			"91.108.8.0/22",
			"91.108.12.0/22",
			"91.108.56.0/22",
			"149.154.160.0/20",
		},
		Domains: []string{
			"telegram.org",
			"t.me",
		},
		OverridePatterns: []string{
			"*.telegram.org",
			"*.t.me",
			"91.108.*",
			"149.154.*",
		},
	},
	{
		Info: RoutingPresetInfo{
			ID:          "vk",
			Name:        "VK (Direct)",
			Description: "VK web, API, and CDN subnets",
		},
		CIDRs: []string{
			"87.240.128.0/18",
			"93.186.224.0/20",
			"95.142.192.0/20",
			"95.213.0.0/18",
		},
		Domains: []string{
			"vk.com",
			"userapi.com",
		},
		OverridePatterns: []string{
			"*.vk.com",
			"*.userapi.com",
			"87.240.*",
			"93.186.*",
		},
	},
	{
		Info: RoutingPresetInfo{
			ID:          "gaming_valve",
			Name:        "Steam / Valve (Direct)",
			Description: "Steam, CS2, and Dota 2 game server subnets",
		},
		CIDRs: []string{
			"155.133.224.0/19",
			"162.254.192.0/21",
			"205.196.6.0/24",
			"208.78.164.0/22",
		},
		Domains: []string{
			"steampowered.com",
			"steamcommunity.com",
		},
		OverridePatterns: []string{
			"*.steampowered.com",
			"*.steamcommunity.com",
			"*.steamserver.net",
		},
	},
}

func getRoutingPresetMap() map[string]routingPresetDef {
	m := make(map[string]routingPresetDef, len(builtinRoutingPresets))
	for _, p := range builtinRoutingPresets {
		info := p.Info
		info.DomainCount = len(p.Domains)
		info.CIDRCount = len(p.CIDRs)
		p.Info = info
		m[p.Info.ID] = p
	}
	return m
}

// GetRoutingPresets returns the built-in opt-in routing presets catalog.
func (a *App) GetRoutingPresets() []RoutingPresetInfo {
	out := make([]RoutingPresetInfo, 0, len(builtinRoutingPresets))
	for _, p := range builtinRoutingPresets {
		info := p.Info
		info.DomainCount = len(p.Domains)
		info.CIDRCount = len(p.CIDRs)
		out = append(out, info)
	}
	return out
}

func defaultRoutingConfig() RoutingConfig {
	return RoutingConfig{
		Version:      routingSchemaVersion,
		Mode:         RoutingModeGlobal,
		RuleOrder:    RuleOrderBlockDirectProxy,
		Presets:      []string{"lan"},
		Rules:        []RoutingRule{},
		PerAppMode:   PerAppModeDefault,
		SelectedApps: []AppItem{},
	}
}

// legacyRoutingConfig matches the pre-v2 routing.json schema for seamless migration.
type legacyRoutingConfig struct {
	Version       int           `json:"version"`
	Mode          string        `json:"mode"`
	GlobalProxy   *bool         `json:"globalProxy"`
	RuleOrder     string        `json:"ruleOrder"`
	Presets       []string      `json:"presets"`
	Rules         []RoutingRule `json:"rules"`
	ProxyRules    []string      `json:"proxyRules"`
	DirectRules   []string      `json:"directRules"`
	BlockRules    []string      `json:"blockRules"`
	PerAppMode    string        `json:"perAppMode"`
	SelectedApps  []AppItem     `json:"selectedApps"`
	BypassRussia  bool          `json:"bypassRussia"`
	CustomDomains []string      `json:"customDomains"`
	CustomIPs     []string      `json:"customIPs"`
	BypassApps    []string      `json:"bypassApps"`
}

func migrateRoutingConfig(raw []byte) (RoutingConfig, bool, error) {
	var leg legacyRoutingConfig
	if err := json.Unmarshal(raw, &leg); err != nil {
		return RoutingConfig{}, false, err
	}

	isLegacy := leg.Version < routingSchemaVersion
	cfg := RoutingConfig{
		Version:      routingSchemaVersion,
		Mode:         strings.ToLower(strings.TrimSpace(leg.Mode)),
		RuleOrder:    strings.ToLower(strings.TrimSpace(leg.RuleOrder)),
		Presets:      append([]string(nil), leg.Presets...),
		Rules:        append([]RoutingRule(nil), leg.Rules...),
		PerAppMode:   strings.ToLower(strings.TrimSpace(leg.PerAppMode)),
		SelectedApps: append([]AppItem(nil), leg.SelectedApps...),
	}

	if cfg.Mode == "" {
		if leg.GlobalProxy != nil && !*leg.GlobalProxy {
			cfg.Mode = RoutingModeRule
		} else {
			cfg.Mode = RoutingModeGlobal
		}
	}

	if isLegacy {
		hasPreset := func(id string) bool {
			for _, p := range cfg.Presets {
				if p == id {
					return true
				}
			}
			return false
		}
		if !hasPreset("lan") {
			cfg.Presets = append(cfg.Presets, "lan")
		}
		if leg.BypassRussia && !hasPreset("ru_services") {
			cfg.Presets = append(cfg.Presets, "ru_services")
		}

		addLegacyRule := func(rawVal, action string) {
			r, ok := classifyLegacyRule(rawVal, action)
			if ok {
				cfg.Rules = append(cfg.Rules, r)
			}
		}
		for _, v := range leg.DirectRules {
			addLegacyRule(v, RuleActionDirect)
		}
		for _, v := range leg.ProxyRules {
			addLegacyRule(v, RuleActionProxy)
		}
		for _, v := range leg.BlockRules {
			addLegacyRule(v, RuleActionBlock)
		}
		for _, v := range leg.CustomDomains {
			addLegacyRule(v, RuleActionDirect)
		}
		for _, v := range leg.CustomIPs {
			addLegacyRule(v, RuleActionDirect)
		}
		for _, v := range leg.BypassApps {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			cfg.Rules = append(cfg.Rules, RoutingRule{
				Type:    RuleTypeProcess,
				Value:   v,
				Action:  RuleActionDirect,
				Enabled: true,
				Comment: "Migrated from legacy bypassApps",
			})
		}
	}

	normalized, err := normalizeRoutingConfig(cfg, true)
	if err != nil {
		return RoutingConfig{}, false, err
	}
	return normalized, isLegacy, nil
}

func classifyLegacyRule(rawVal, action string) (RoutingRule, bool) {
	v := strings.TrimSpace(rawVal)
	if v == "" || strings.HasPrefix(v, "#") {
		return RoutingRule{}, false
	}
	// Skip legacy pseudo-tags and built-in LAN entries already covered by the "lan" preset.
	lower := strings.ToLower(v)
	if strings.HasPrefix(lower, "geoip:") || strings.HasPrefix(lower, "geosite:") {
		return RoutingRule{}, false
	}
	switch lower {
	case "localhost", "domain:localhost", "10.0.0.0/8", "172.16.0.0/12",
		"169.254.0.0/16", "192.168.0.0/16", "127.0.0.0/8", "::1", "::1/128":
		return RoutingRule{}, false
	}

	ruleType := RuleTypeDomain
	switch {
	case strings.HasPrefix(lower, "domain:"):
		v = strings.TrimSpace(v[len("domain:"):])
		ruleType = RuleTypeDomainSuffix
	case strings.HasPrefix(lower, "full:"):
		v = strings.TrimSpace(v[len("full:"):])
		ruleType = RuleTypeDomain
	case strings.HasPrefix(lower, "keyword:"):
		v = strings.TrimSpace(v[len("keyword:"):])
		ruleType = RuleTypeDomainKeyword
	case strings.HasPrefix(v, "*."):
		v = strings.TrimPrefix(v, "*.")
		ruleType = RuleTypeDomainSuffix
	case strings.Contains(v, "/"):
		if _, err := netip.ParsePrefix(v); err == nil {
			ruleType = RuleTypeCIDR
		} else {
			return RoutingRule{}, false
		}
	default:
		if _, err := netip.ParseAddr(v); err == nil {
			ruleType = RuleTypeIP
		} else if strings.HasSuffix(lower, ".exe") {
			ruleType = RuleTypeProcess
		} else {
			ruleType = RuleTypeDomain
		}
	}

	rule := RoutingRule{
		Type:    ruleType,
		Value:   v,
		Action:  action,
		Enabled: true,
	}
	if err := validateRoutingRule(&rule); err != nil {
		return RoutingRule{}, false
	}
	return rule, true
}

func isValidDomainHost(s string) bool {
	s = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
	if s == "" || len(s) > 253 {
		return false
	}
	if s == "localhost" {
		return true
	}
	if strings.ContainsAny(s, " \t\r\n/:*?#@") {
		return false
	}
	labels := strings.Split(s, ".")
	if len(labels) < 2 {
		return false
	}
	for _, lbl := range labels {
		if !domainLabelRe.MatchString(lbl) {
			return false
		}
	}
	return true
}

func validateRoutingRule(r *RoutingRule) error {
	r.Type = strings.ToLower(strings.TrimSpace(r.Type))
	r.Action = strings.ToLower(strings.TrimSpace(r.Action))
	r.Value = strings.TrimSpace(r.Value)
	r.Comment = strings.TrimSpace(r.Comment)

	switch r.Action {
	case RuleActionDirect, RuleActionProxy, RuleActionBlock:
	default:
		return fmt.Errorf("invalid rule action %q (expected direct, proxy, or block)", r.Action)
	}

	if r.Value == "" {
		return fmt.Errorf("rule value cannot be empty")
	}
	if strings.ContainsAny(r.Value, "\r\n") {
		return fmt.Errorf("rule value must not contain newlines")
	}

	switch r.Type {
	case RuleTypeDomain:
		v := strings.ToLower(strings.TrimSuffix(r.Value, "."))
		if !isValidDomainHost(v) {
			return fmt.Errorf("invalid domain %q", r.Value)
		}
		r.Value = v
	case RuleTypeDomainSuffix:
		v := strings.ToLower(strings.TrimPrefix(strings.TrimSuffix(r.Value, "."), "*."))
		v = strings.TrimPrefix(v, ".")
		if !isValidDomainHost(v) {
			return fmt.Errorf("invalid domain suffix %q", r.Value)
		}
		r.Value = v
	case RuleTypeDomainKeyword:
		v := strings.ToLower(r.Value)
		if len(v) < 2 || len(v) > 128 || strings.ContainsAny(v, " \t;\"'") {
			return fmt.Errorf("invalid domain keyword %q", r.Value)
		}
		r.Value = v
	case RuleTypeCIDR:
		p, err := netip.ParsePrefix(r.Value)
		if err != nil {
			return fmt.Errorf("invalid CIDR %q: %w", r.Value, err)
		}
		r.Value = p.Masked().String()
	case RuleTypeIP:
		addr, err := netip.ParseAddr(r.Value)
		if err != nil {
			return fmt.Errorf("invalid IP address %q: %w", r.Value, err)
		}
		r.Value = addr.Unmap().String()
	case RuleTypeProcess:
		base := strings.TrimSpace(filepath.Base(r.Value))
		if base == "" || base == "." || base == string(filepath.Separator) {
			return fmt.Errorf("invalid process name %q", r.Value)
		}
		if strings.ContainsAny(base, "<>:\"|?*") {
			return fmt.Errorf("invalid characters in process name %q", r.Value)
		}
		r.Value = base
	default:
		return fmt.Errorf("invalid rule type %q", r.Type)
	}

	return nil
}

// ValidateRoutingRule validates a single routing rule for the frontend.
func (a *App) ValidateRoutingRule(rule RoutingRule) error {
	return validateRoutingRule(&rule)
}

func normalizeRoutingConfig(cfg RoutingConfig, skipInvalid bool) (RoutingConfig, error) {
	out := RoutingConfig{
		Version:      routingSchemaVersion,
		Mode:         strings.ToLower(strings.TrimSpace(cfg.Mode)),
		RuleOrder:    strings.ToLower(strings.TrimSpace(cfg.RuleOrder)),
		Presets:      []string{},
		Rules:        []RoutingRule{},
		PerAppMode:   strings.ToLower(strings.TrimSpace(cfg.PerAppMode)),
		SelectedApps: []AppItem{},
	}

	switch out.Mode {
	case "", RoutingModeGlobal:
		out.Mode = RoutingModeGlobal
	case RoutingModeRule, RoutingModeDirect:
	default:
		if skipInvalid {
			out.Mode = RoutingModeGlobal
		} else {
			return RoutingConfig{}, fmt.Errorf("invalid routing mode %q", out.Mode)
		}
	}

	switch out.RuleOrder {
	case "", RuleOrderBlockDirectProxy:
		out.RuleOrder = RuleOrderBlockDirectProxy
	case RuleOrderBlockProxyDirect:
	default:
		if skipInvalid {
			out.RuleOrder = RuleOrderBlockDirectProxy
		} else {
			return RoutingConfig{}, fmt.Errorf("invalid ruleOrder %q", out.RuleOrder)
		}
	}

	switch out.PerAppMode {
	case "", PerAppModeDefault:
		out.PerAppMode = PerAppModeDefault
	case PerAppModeDirect:
	default:
		if skipInvalid {
			out.PerAppMode = PerAppModeDefault
		} else {
			return RoutingConfig{}, fmt.Errorf("invalid perAppMode %q", out.PerAppMode)
		}
	}

	presetCatalog := getRoutingPresetMap()
	seenPreset := make(map[string]bool)
	for _, id := range cfg.Presets {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || seenPreset[id] {
			continue
		}
		if _, ok := presetCatalog[id]; !ok {
			if skipInvalid {
				continue
			}
			return RoutingConfig{}, fmt.Errorf("unknown preset %q", id)
		}
		seenPreset[id] = true
		out.Presets = append(out.Presets, id)
	}

	seenRule := make(map[string]bool)
	seenID := make(map[string]bool)
	nowNano := time.Now().UnixNano()
	for i, r := range cfg.Rules {
		if err := validateRoutingRule(&r); err != nil {
			if skipInvalid {
				continue
			}
			return RoutingConfig{}, fmt.Errorf("rule #%d: %w", i+1, err)
		}
		dedupKey := r.Type + "\x00" + strings.ToLower(r.Value) + "\x00" + r.Action
		if seenRule[dedupKey] {
			continue
		}
		seenRule[dedupKey] = true
		if r.ID == "" || seenID[r.ID] {
			r.ID = fmt.Sprintf("rule-%d-%d", nowNano, i+1)
		}
		seenID[r.ID] = true
		out.Rules = append(out.Rules, r)
	}

	seenApp := make(map[string]bool)
	for _, item := range cfg.SelectedApps {
		name := strings.TrimSpace(item.Name)
		path := strings.TrimSpace(item.Path)
		if name == "" && path == "" {
			continue
		}
		if name == "" {
			name = filepath.Base(path)
		}
		key := strings.ToLower(path)
		if key == "" {
			key = strings.ToLower(name)
		}
		if seenApp[key] {
			continue
		}
		seenApp[key] = true
		out.SelectedApps = append(out.SelectedApps, AppItem{Name: name, Path: path})
	}

	return out, nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	success := false
	defer func() {
		if !success {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	success = true
	return nil
}

func loadRoutingConfig() RoutingConfig {
	path := filepath.Join(getClientDir(), "routing.json")
	data, err := os.ReadFile(path)
	if err == nil {
		cfg, migrated, mErr := migrateRoutingConfig(data)
		if mErr == nil {
			if migrated {
				_ = saveRoutingConfig(cfg)
			}
			return cfg
		}
	}
	def := defaultRoutingConfig()
	_ = saveRoutingConfig(def)
	return def
}

func saveRoutingConfig(cfg RoutingConfig) error {
	normalized, err := normalizeRoutingConfig(cfg, false)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(getClientDir(), "routing.json")
	return writeFileAtomic(path, data, 0644)
}

func (a *App) GetRoutingConfig() (RoutingConfig, error) {
	return loadRoutingConfig(), nil
}

func (a *App) SaveRoutingConfig(cfg RoutingConfig) error {
	normalized, err := normalizeRoutingConfig(cfg, false)
	if err != nil {
		return err
	}
	if err := saveRoutingConfig(normalized); err != nil {
		return err
	}

	a.mu.Lock()
	connected := !a.connectedSince.IsZero() && a.mode == "tun"
	a.mu.Unlock()

	if connected {
		// Clean up any legacy dynamic routes; process bypass now runs natively inside aetheria.exe.
		a.stopWatcherAndRollbackRoutes()
	}
	return nil
}

// extractTargetExeNames returns a deduplicated list of exact executable names
// to bypass directly. It never scans the parent directory of an executable.
func extractTargetExeNames(cfg RoutingConfig) []string {
	seen := make(map[string]bool)
	var out []string
	add := func(raw string) {
		name := strings.ToLower(strings.TrimSpace(filepath.Base(raw)))
		if name == "" || name == "." || name == string(filepath.Separator) {
			return
		}
		if !strings.HasSuffix(name, ".exe") {
			name += ".exe"
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}

	if cfg.PerAppMode == PerAppModeDirect {
		for _, app := range cfg.SelectedApps {
			if app.Path != "" {
				add(app.Path)
			} else if app.Name != "" {
				add(app.Name)
			}
		}
	}

	for _, r := range cfg.Rules {
		if r.Enabled && r.Type == RuleTypeProcess && r.Action == RuleActionDirect {
			add(r.Value)
		}
	}

	sort.Strings(out)
	return out
}

func lookupIPsWithTimeout(host string, timeout time.Duration) []netip.Addr {
	host = strings.TrimSpace(host)
	if host == "" {
		return nil
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{addr.Unmap()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil
	}
	var out []netip.Addr
	for _, ip := range ips {
		if addr, ok := netip.AddrFromSlice(ip.IP); ok {
			out = append(out, addr.Unmap())
		}
	}
	return out
}

type prefixSet struct {
	v4     []string
	v6     []string
	seenV4 map[string]bool
	seenV6 map[string]bool
}

func newPrefixSet() *prefixSet {
	return &prefixSet{
		seenV4: make(map[string]bool),
		seenV6: make(map[string]bool),
	}
}

func (ps *prefixSet) addPrefixString(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return false
	}
	var p netip.Prefix
	if strings.Contains(raw, "/") {
		parsed, err := netip.ParsePrefix(raw)
		if err != nil {
			return false
		}
		p = parsed.Masked()
	} else {
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return false
		}
		addr = addr.Unmap()
		p = netip.PrefixFrom(addr, addr.BitLen())
	}
	return ps.addPrefix(p)
}

func (ps *prefixSet) addAddr(addr netip.Addr) {
	addr = addr.Unmap()
	ps.addPrefix(netip.PrefixFrom(addr, addr.BitLen()))
}

func (ps *prefixSet) addPrefix(p netip.Prefix) bool {
	s := p.String()
	if p.Addr().Is4() {
		if ps.seenV4[s] {
			return false
		}
		ps.seenV4[s] = true
		ps.v4 = append(ps.v4, s)
		return true
	}
	if p.Addr().Is6() {
		if ps.seenV6[s] {
			return false
		}
		ps.seenV6[s] = true
		ps.v6 = append(ps.v6, s)
		return true
	}
	return false
}

// buildTunRouteConfig computes validated, deduplicated IPv4/IPv6 route and exclude lists
// compatible with aetheria.exe's tun.route configuration (strictly netip.ParsePrefix / ParseAddr).
func buildTunRouteConfig(serverHost string, cfg RoutingConfig, resolveFn func(string) []netip.Addr, logFn func(level, msg string)) (ipv4, ipv6, ipv4Exclude, ipv6Exclude []string) {
	if resolveFn == nil {
		resolveFn = func(h string) []netip.Addr {
			return lookupIPsWithTimeout(h, 1500*time.Millisecond)
		}
	}

	routes := newPrefixSet()
	excludes := newPrefixSet()

	// Always exclude the proxy server endpoint itself so tunnel traffic never loops.
	for _, addr := range resolveFn(serverHost) {
		excludes.addAddr(addr)
	}

	// Always exclude private/LAN ranges so local devices keep working regardless of presets.
	for _, p := range []string{"10.0.0.0/8", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "::1/128", "fe80::/10"} {
		excludes.addPrefixString(p)
	}

	presetCatalog := getRoutingPresetMap()
	for _, id := range cfg.Presets {
		def, ok := presetCatalog[id]
		if !ok {
			continue
		}
		for _, c := range def.CIDRs {
			excludes.addPrefixString(c)
		}
		for _, d := range def.Domains {
			for _, addr := range resolveFn(d) {
				excludes.addAddr(addr)
			}
		}
	}

	var blockCount int
	for _, r := range cfg.Rules {
		if !r.Enabled {
			continue
		}
		if r.Action == RuleActionBlock {
			blockCount++
			continue
		}
		target := excludes
		if r.Action == RuleActionProxy {
			if cfg.Mode != RoutingModeRule {
				// In global mode, all non-excluded traffic is already proxied.
				continue
			}
			target = routes
		}
		switch r.Type {
		case RuleTypeCIDR, RuleTypeIP:
			target.addPrefixString(r.Value)
		case RuleTypeDomain, RuleTypeDomainSuffix:
			for _, addr := range resolveFn(r.Value) {
				target.addAddr(addr)
			}
		case RuleTypeDomainKeyword, RuleTypeProcess:
			// Domain keywords cannot be resolved to static IPs; processes are handled by the socket watcher.
		}
	}

	if blockCount > 0 && logFn != nil {
		logFn("debug", fmt.Sprintf("[i] %d block rule(s) stored in routing.json (aetheria.exe core does not expose an ACL blocker).", blockCount))
	}

	switch cfg.Mode {
	case RoutingModeDirect:
		// Do not hijack default routes in direct mode.
		return nil, nil, excludes.v4, excludes.v6
	case RoutingModeRule:
		// Split tunnel: only explicitly configured proxy rules enter the TUN interface.
		if len(routes.v4) == 0 && len(routes.v6) == 0 && logFn != nil {
			logFn("debug", "[i] Rule mode active with no resolvable proxy rules; no default routes added to TUN.")
		}
		return routes.v4, routes.v6, excludes.v4, excludes.v6
	default:
		// Global mode: route all traffic through TUN except exclusions.
		routes.addPrefixString("0.0.0.0/0")
		routes.addPrefixString("fc00::/7")
		return routes.v4, routes.v6, excludes.v4, excludes.v6
	}
}

func writeYAMLList(sb *strings.Builder, key string, items []string) {
	if len(items) == 0 {
		return
	}
	sb.WriteString(fmt.Sprintf("    %s:\n", key))
	for _, item := range items {
		sb.WriteString(fmt.Sprintf("      - %s\n", strconv.Quote(item)))
	}
}

// buildProxyOverride constructs a deduplicated Windows ProxyOverride string from v2 routing config.
func buildProxyOverride(cfg RoutingConfig) string {
	seen := make(map[string]bool)
	var items []string
	add := func(raw string) {
		v := strings.TrimSpace(raw)
		if v == "" || strings.ContainsAny(v, ";\r\n") {
			return
		}
		key := strings.ToLower(v)
		if !seen[key] {
			seen[key] = true
			items = append(items, v)
		}
	}

	if cfg.Mode == RoutingModeDirect {
		return "*"
	}

	add("<local>")
	add("10.*")
	add("127.*")
	add("169.254.*")
	add("172.16.*")
	add("192.168.*")

	presetCatalog := getRoutingPresetMap()
	for _, id := range cfg.Presets {
		def, ok := presetCatalog[id]
		if !ok {
			continue
		}
		for _, pat := range def.OverridePatterns {
			add(pat)
		}
	}

	for _, r := range cfg.Rules {
		if !r.Enabled || r.Action != RuleActionDirect {
			continue
		}
		switch r.Type {
		case RuleTypeDomain:
			add(r.Value)
		case RuleTypeDomainSuffix:
			add("*." + r.Value)
			add(r.Value)
		case RuleTypeDomainKeyword:
			add("*" + r.Value + "*")
		case RuleTypeIP:
			add(r.Value)
		case RuleTypeCIDR:
			if p, err := netip.ParsePrefix(r.Value); err == nil && p.Addr().Is4() {
				add(cidrToWildcard(p))
			}
		}
	}

	return strings.Join(items, ";")
}

func cidrToWildcard(p netip.Prefix) string {
	b := p.Addr().As4()
	bits := p.Bits()
	switch {
	case bits >= 32:
		return p.Addr().String()
	case bits >= 24:
		return fmt.Sprintf("%d.%d.%d.*", b[0], b[1], b[2])
	case bits >= 16:
		return fmt.Sprintf("%d.%d.*", b[0], b[1])
	case bits >= 8:
		return fmt.Sprintf("%d.*", b[0])
	default:
		return ""
	}
}

func generateRuntimeYAML(profile *Profile, mode string, cfg RoutingConfig, resolveFn func(string) []netip.Addr, logFn func(level, msg string)) string {
	var sb strings.Builder
	sb.WriteString("# Generated dynamically by Aetheria Desktop\n")
	sb.WriteString(fmt.Sprintf("server: %s\n", strconv.Quote(profile.Server)))
	if profile.Auth != "" {
		sb.WriteString(fmt.Sprintf("auth: %s\n", strconv.Quote(profile.Auth)))
	}
	if profile.Obfs != "" {
		sb.WriteString(fmt.Sprintf("obfs:\n  type: %s\n", strconv.Quote(profile.Obfs)))
		if strings.EqualFold(profile.Obfs, "webrtc") {
			sb.WriteString("  backupPortRange: \"20000-20999\"\n")
		}
	}
	sb.WriteString("tls:\n")
	if profile.SNI != "" {
		sb.WriteString(fmt.Sprintf("  sni: %s\n", strconv.Quote(profile.SNI)))
	}
	sb.WriteString(fmt.Sprintf("  insecure: %t\n", profile.Insecure))
	if profile.PinSHA256 != "" {
		sb.WriteString(fmt.Sprintf("  pinSHA256: %s\n", strconv.Quote(profile.PinSHA256)))
	}
	if profile.ECH != "" {
		sb.WriteString(fmt.Sprintf("  ech: %s\n", strconv.Quote(profile.ECH)))
	}

	if mode == "tun" {
		hostOnly, _, err := net.SplitHostPort(profile.Server)
		if err != nil || hostOnly == "" {
			hostOnly = profile.Server
		}
		v4, v6, v4Ex, v6Ex := buildTunRouteConfig(hostOnly, cfg, resolveFn, logFn)

		sb.WriteString("\ntun:\n")
		sb.WriteString("  name: \"aetheria-tun\"\n")
		sb.WriteString("  mtu: 1400\n")
		sb.WriteString("  timeout: 300s\n")
		sb.WriteString("  address:\n")
		sb.WriteString("    ipv4: \"172.19.0.1/30\"\n")
		sb.WriteString("  route:\n")
		sb.WriteString("    strict: false\n")
		writeYAMLList(&sb, "ipv4", v4)
		writeYAMLList(&sb, "ipv6", v6)
		writeYAMLList(&sb, "ipv4Exclude", v4Ex)
		writeYAMLList(&sb, "ipv6Exclude", v6Ex)
		if cfg.PerAppMode == PerAppModeDirect && len(cfg.SelectedApps) > 0 {
			seenProc := make(map[string]bool)
			var excludeProcs []string
			for _, app := range cfg.SelectedApps {
				for _, candidate := range []string{app.Name, app.Path} {
					v := strings.TrimSpace(candidate)
					if v == "" {
						continue
					}
					key := strings.ToLower(v)
					if !seenProc[key] {
						seenProc[key] = true
						excludeProcs = append(excludeProcs, v)
					}
				}
			}
			writeYAMLList(&sb, "excludeProcess", excludeProcs)
		}
	} else {
		sb.WriteString("\nhttp:\n  listen: \"127.0.0.1:8080\"\nsocks5:\n  listen: \"127.0.0.1:1080\"\n")
	}

	sb.WriteString("\nbandwidth:\n  up: \"50 mbps\"\n  down: \"100 mbps\"\n")
	sb.WriteString("\nquic:\n  disablePathMTUDiscovery: true\n")
	return sb.String()
}
