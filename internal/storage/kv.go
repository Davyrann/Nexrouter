package storage

import (
	"database/sql"
	"encoding/json"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// GetKV retrieves a raw JSON string value from the kv table.
func (d *DB) GetKV(scope, key string) (string, bool, error) {
	var val string
	err := d.sqlDB.QueryRow(`SELECT value FROM kv WHERE scope = ? AND key = ?`, scope, key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return val, true, nil
}

func notifyKVScope(d *DB, scope string) {
	switch scope {
	case ScopeModelAliases, ScopeCustomModels, ScopeDisabledModels, ScopeStudioModels, ScopeModelOverrides:
		d.NotifyChange("models")
	case ScopePricing:
		d.NotifyChange("pricing")
	}
}

// SetKV upserts a value in the kv table.
func (d *DB) SetKV(scope, key, value string) error {
	_, err := d.sqlDB.Exec(
		`INSERT INTO kv(scope, key, value) VALUES(?, ?, ?) ON CONFLICT(scope, key) DO UPDATE SET value = excluded.value`,
		scope, key, value,
	)
	if err == nil {
		notifyKVScope(d, scope)
	}
	return err
}

// DeleteKV removes a key from the kv table.
func (d *DB) DeleteKV(scope, key string) error {
	_, err := d.sqlDB.Exec(`DELETE FROM kv WHERE scope = ? AND key = ?`, scope, key)
	if err == nil {
		notifyKVScope(d, scope)
	}
	return err
}

// ListKVScope returns all key -> raw value pairs within a scope.
func (d *DB) ListKVScope(scope string) (map[string]string, error) {
	rows, err := d.sqlDB.Query(`SELECT key, value FROM kv WHERE scope = ? ORDER BY key ASC`, scope)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// --- Model Aliases (scope: modelAliases) ---

func (d *DB) GetModelAliases() (map[string]string, error) {
	raw, err := d.ListKVScope(ScopeModelAliases)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		var s string
		if err := json.Unmarshal([]byte(v), &s); err == nil {
			out[k] = s
		} else {
			out[k] = v
		}
	}
	return out, nil
}

func (d *DB) SetModelAlias(alias, target string) error {
	b, _ := json.Marshal(strings.TrimSpace(target))
	return d.SetKV(ScopeModelAliases, strings.TrimSpace(alias), string(b))
}

func (d *DB) DeleteModelAlias(alias string) error {
	return d.DeleteKV(ScopeModelAliases, strings.TrimSpace(alias))
}

// --- Custom Models (scope: customModels) ---

func (d *DB) GetCustomModels() (map[string][]string, error) {
	raw, err := d.ListKVScope(ScopeCustomModels)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(raw))
	for k, v := range raw {
		var list []string
		if err := json.Unmarshal([]byte(v), &list); err == nil {
			out[k] = list
		}
	}
	return out, nil
}

func (d *DB) SetCustomModels(provider string, models []string) error {
	if models == nil {
		models = []string{}
	}
	b, _ := json.Marshal(models)
	return d.SetKV(ScopeCustomModels, provider, string(b))
}

// --- Disabled Models (scope: disabledModels) ---

func (d *DB) GetDisabledModels() (map[string][]string, error) {
	raw, err := d.ListKVScope(ScopeDisabledModels)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(raw))
	for k, v := range raw {
		var list []string
		if err := json.Unmarshal([]byte(v), &list); err == nil && len(list) > 0 {
			out[k] = list
		}
	}
	return out, nil
}

func (d *DB) SetModelDisabled(provider, model string, disabled bool) (map[string][]string, error) {
	all, err := d.GetDisabledModels()
	if err != nil {
		return nil, err
	}
	cur := all[provider]
	set := make(map[string]struct{}, len(cur)+1)
	for _, m := range cur {
		set[m] = struct{}{}
	}
	if disabled {
		set[model] = struct{}{}
	} else {
		delete(set, model)
	}
	next := make([]string, 0, len(set))
	for m := range set {
		next = append(next, m)
	}
	sort.Strings(next)
	if len(next) == 0 {
		if err := d.DeleteKV(ScopeDisabledModels, provider); err != nil {
			return nil, err
		}
		delete(all, provider)
	} else {
		b, _ := json.Marshal(next)
		if err := d.SetKV(ScopeDisabledModels, provider, string(b)); err != nil {
			return nil, err
		}
		all[provider] = next
	}
	return all, nil
}

// --- Studio Models (scope: studioModels) ---

func (d *DB) ListStudioModels() ([]StudioModel, error) {
	raw, err := d.ListKVScope(ScopeStudioModels)
	if err != nil {
		return nil, err
	}
	out := make([]StudioModel, 0, len(raw))
	for _, v := range raw {
		var m StudioModel
		if err := json.Unmarshal([]byte(v), &m); err == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (d *DB) GetStudioModelByName(name string) (*StudioModel, error) {
	list, err := d.ListStudioModels()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Name == name && list[i].IsActive {
			return &list[i], nil
		}
	}
	return nil, nil
}

func (d *DB) UpsertStudioModel(m StudioModel) (StudioModel, error) {
	now := nowISO()
	if m.ID == "" {
		m.ID = uuid.NewString()
		m.CreatedAt = now
	}
	m.UpdatedAt = now
	b, err := json.Marshal(m)
	if err != nil {
		return StudioModel{}, err
	}
	if err := d.SetKV(ScopeStudioModels, m.ID, string(b)); err != nil {
		return StudioModel{}, err
	}
	return m, nil
}

func (d *DB) DeleteStudioModel(id string) error {
	return d.DeleteKV(ScopeStudioModels, id)
}

// --- Model Overrides (scope: modelOverrides, key: "provider|model") ---

func (d *DB) GetModelOverrides() (map[string]ModelOverride, error) {
	raw, err := d.ListKVScope(ScopeModelOverrides)
	if err != nil {
		return nil, err
	}
	out := make(map[string]ModelOverride, len(raw))
	for k, v := range raw {
		var o ModelOverride
		if err := json.Unmarshal([]byte(v), &o); err == nil {
			out[k] = o
		}
	}
	return out, nil
}

func (d *DB) SetModelOverride(key string, override ModelOverride) error {
	b, err := json.Marshal(override)
	if err != nil {
		return err
	}
	return d.SetKV(ScopeModelOverrides, key, string(b))
}

func (d *DB) DeleteModelOverride(key string) error {
	return d.DeleteKV(ScopeModelOverrides, key)
}

// --- Pricing Overrides (scope: pricing) ---

func (d *DB) GetPricingOverrides() (map[string]PriceEntry, error) {
	raw, err := d.ListKVScope(ScopePricing)
	if err != nil {
		return nil, err
	}
	out := make(map[string]PriceEntry, len(raw))
	for k, v := range raw {
		var p PriceEntry
		if err := json.Unmarshal([]byte(v), &p); err == nil {
			out[k] = p
		}
	}
	return out, nil
}

func (d *DB) SetPricingOverride(key string, entry PriceEntry) error {
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return d.SetKV(ScopePricing, key, string(b))
}

func (d *DB) DeletePricingOverride(key string) error {
	return d.DeleteKV(ScopePricing, key)
}

// --- Prompt Injection Rules (scope: promptInjections) ---

func (d *DB) ListPromptInjections() ([]PromptInjectionRule, error) {
	raw, err := d.ListKVScope(ScopePromptInjections)
	if err != nil {
		return nil, err
	}
	out := make([]PromptInjectionRule, 0, len(raw))
	for _, v := range raw {
		var r PromptInjectionRule
		if err := json.Unmarshal([]byte(v), &r); err == nil {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out, nil
}

func (d *DB) UpsertPromptInjection(r PromptInjectionRule) (PromptInjectionRule, error) {
	now := nowISO()
	if r.ID == "" {
		r.ID = uuid.NewString()
		r.CreatedAt = now
	}
	if r.Role == "" {
		r.Role = "system"
	}
	r.UpdatedAt = now
	b, err := json.Marshal(r)
	if err != nil {
		return PromptInjectionRule{}, err
	}
	if err := d.SetKV(ScopePromptInjections, r.ID, string(b)); err != nil {
		return PromptInjectionRule{}, err
	}
	return r, nil
}

func (d *DB) DeletePromptInjection(id string) error {
	return d.DeleteKV(ScopePromptInjections, id)
}

// --- Model Bypass Rules (scope: modelBypass) ---

func (d *DB) ListModelBypassRules() ([]ModelBypassRule, error) {
	raw, err := d.ListKVScope(ScopeModelBypass)
	if err != nil {
		return nil, err
	}
	out := make([]ModelBypassRule, 0, len(raw))
	for _, v := range raw {
		var r ModelBypassRule
		if err := json.Unmarshal([]byte(v), &r); err == nil {
			if r.TargetModels == nil {
				r.TargetModels = []string{}
			}
			if r.TargetKeys == nil {
				r.TargetKeys = []string{}
			}
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].CreatedAt < out[j].CreatedAt
	})
	return out, nil
}

func (d *DB) GetModelBypassRule(id string) (*ModelBypassRule, error) {
	raw, ok, err := d.GetKV(ScopeModelBypass, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	var r ModelBypassRule
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		return nil, err
	}
	if r.TargetModels == nil {
		r.TargetModels = []string{}
	}
	if r.TargetKeys == nil {
		r.TargetKeys = []string{}
	}
	return &r, nil
}

func (d *DB) UpsertModelBypassRule(r ModelBypassRule) (ModelBypassRule, error) {
	now := nowISO()
	if r.ID == "" {
		r.ID = uuid.NewString()
		r.CreatedAt = now
	}
	if r.TargetType == "" {
		r.TargetType = "all"
	}
	if r.Position == "" {
		r.Position = "system_dual"
	}
	if r.TargetModels == nil {
		r.TargetModels = []string{}
	}
	if r.TargetKeys == nil {
		r.TargetKeys = []string{}
	}
	r.UpdatedAt = now
	b, err := json.Marshal(r)
	if err != nil {
		return ModelBypassRule{}, err
	}
	if err := d.SetKV(ScopeModelBypass, r.ID, string(b)); err != nil {
		return ModelBypassRule{}, err
	}
	return r, nil
}

func (d *DB) DeleteModelBypassRule(id string) error {
	return d.DeleteKV(ScopeModelBypass, id)
}

// --- Guardrail Policies (scope: guardrails) ---

func (d *DB) ListGuardrails() ([]GuardrailPolicy, error) {
	raw, err := d.ListKVScope(ScopeGuardrails)
	if err != nil {
		return nil, err
	}
	out := make([]GuardrailPolicy, 0, len(raw))
	for _, v := range raw {
		var g GuardrailPolicy
		if err := json.Unmarshal([]byte(v), &g); err == nil {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (d *DB) UpsertGuardrail(g GuardrailPolicy) (GuardrailPolicy, error) {
	if g.ID == "" {
		g.ID = uuid.NewString()
	}
	if g.Action == "" {
		g.Action = "warn"
	}
	b, err := json.Marshal(g)
	if err != nil {
		return GuardrailPolicy{}, err
	}
	if err := d.SetKV(ScopeGuardrails, g.ID, string(b)); err != nil {
		return GuardrailPolicy{}, err
	}
	return g, nil
}

func (d *DB) DeleteGuardrail(id string) error {
	return d.DeleteKV(ScopeGuardrails, id)
}

// --- Conversation Affinity (scope: conversationAffinity) ---

func (d *DB) ListAffinityEntries() (map[string]AffinityEntry, error) {
	raw, err := d.ListKVScope(ScopeConversationAffinity)
	if err != nil {
		return nil, err
	}
	out := make(map[string]AffinityEntry, len(raw))
	for k, v := range raw {
		var e AffinityEntry
		if err := json.Unmarshal([]byte(v), &e); err == nil && e.ConnectionID != "" {
			out[k] = e
		}
	}
	return out, nil
}

func (d *DB) SetAffinityEntry(key string, entry AffinityEntry) error {
	b, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return d.SetKV(ScopeConversationAffinity, key, string(b))
}

func (d *DB) DeleteAffinityEntry(key string) error {
	return d.DeleteKV(ScopeConversationAffinity, key)
}

// --- Token Saver Stats (scope: tokenSaverStats) ---

func (d *DB) GetTokenSaverStats() (TokenSaverStats, error) {
	val, ok, err := d.GetKV(ScopeTokenSaverStats, "totals")
	if err != nil || !ok {
		return TokenSaverStats{}, err
	}
	var st TokenSaverStats
	if err := json.Unmarshal([]byte(val), &st); err != nil {
		return TokenSaverStats{}, nil
	}
	return st, nil
}

func (d *DB) AddTokenSaverStats(delta TokenSaverStats) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	cur, _ := d.GetTokenSaverStats()
	cur.SavedPromptTokens += delta.SavedPromptTokens
	cur.RTKSavedTokens += delta.RTKSavedTokens
	cur.PruningSavedTokens += delta.PruningSavedTokens
	cur.CacheHits += delta.CacheHits
	cur.CacheMisses += delta.CacheMisses
	b, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	return d.SetKV(ScopeTokenSaverStats, "totals", string(b))
}
