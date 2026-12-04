package llm

import (
	"log"
	"os"
	"strings"
)

// Defaults of the model layer (docs/LLM_LAYER.md).
const (
	DefaultPrimary  = "openai:gpt-5.4-mini"
	DefaultFallback = "anthropic:claude-haiku-5-5"
)

// Env reads a setting; an empty string is "unset".
type Env func(key string) string

// OSEnv reads the process environment.
func OSEnv(key string) string { return strings.TrimSpace(os.Getenv(key)) }

func trim(env Env, key string) string { return strings.TrimSpace(env(key)) }

// ParseSpec splits "provider:model". A bare model name is an OpenAI model (the legacy OPENAI_MODEL form).
func ParseSpec(spec string) (provider, model string) {
	spec = strings.TrimSpace(spec)
	if p, m, ok := strings.Cut(spec, ":"); ok {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "openai", "anthropic":
			return strings.ToLower(strings.TrimSpace(p)), strings.TrimSpace(m)
		}
	}
	return "openai", spec
}

// Specs resolves the primary and fallback specs of a role from the settings. override, when set, replaces the
// role's primary (a feature-specific model such as FEEDS_AI_MODEL). The fallback is "" when disabled.
func Specs(env Env, role Role, override string) (primary, fallback string) {
	if role == RoleExpert {
		return expertSpecs(env, override)
	}
	primary = trim(env, "LLM_PRIMARY")
	if primary == "" {
		if m := trim(env, "OPENAI_MODEL"); m != "" {
			primary = "openai:" + m // legacy
		} else {
			primary = DefaultPrimary
		}
	}
	switch role {
	case RolePlanner:
		if v := trim(env, "LLM_PLANNER"); v != "" {
			primary = v
		}
	case RoleSummary:
		if v := trim(env, "LLM_SUMMARY"); v != "" {
			primary = v
		}
	case RoleVision:
		if v := trim(env, "LLM_VISION"); v != "" {
			primary = v
		} else if m := trim(env, "OPENAI_VISION_MODEL"); m != "" {
			primary = "openai:" + m // legacy
		}
	}
	if override != "" {
		primary = override
	}
	fallback = trim(env, "LLM_FALLBACK")
	// a role may have its own backup: LLM_PLANNER_FALLBACK, LLM_SUMMARY_FALLBACK, LLM_VISION_FALLBACK (a planner on the
	// provider the global backup uses would otherwise lose its backup)
	if v := trim(env, "LLM_"+strings.ToUpper(string(role))+"_FALLBACK"); v != "" && role != RoleDefault {
		fallback = v
	}
	switch strings.ToLower(fallback) {
	case "":
		fallback = DefaultFallback
	case "off", "none", "-", "false", "0":
		fallback = ""
	}
	return primary, fallback
}

// expertSpecs: the expert is a paid opt-in. No LLM_EXPERT means no target at all (never LLM_PRIMARY, OPENAI_MODEL or the
// defaults), and the only backup is LLM_EXPERT_FALLBACK: a failing expert hands the turn back to the cheap agent
// instead of silently running on some other paid model.
func expertSpecs(env Env, override string) (primary, fallback string) {
	off := func(v string) string {
		switch strings.ToLower(v) {
		case "off", "none", "-", "false", "0":
			return ""
		}
		return v
	}
	primary = off(trim(env, "LLM_EXPERT"))
	if override != "" {
		primary = override
	}
	if primary == "" {
		return "", ""
	}
	return primary, off(trim(env, "LLM_EXPERT_FALLBACK"))
}

func newProvider(env Env, name string, httpc Doer) Provider {
	switch name {
	case "anthropic":
		return &Anthropic{Key: trim(env, "ANTHROPIC_API_KEY"), BaseURL: trim(env, "ANTHROPIC_BASE_URL"), HTTP: httpc}
	case "openai":
		return &OpenAI{Key: trim(env, "OPENAI_API_KEY"), BaseURL: trim(env, "OPENAI_BASE_URL"), HTTP: httpc}
	}
	return nil
}

// New builds the router of a role from the settings. Targets without a key are dropped (no ANTHROPIC_API_KEY means
// no fallback; no OPENAI_API_KEY with an Anthropic backup means the backup serves alone), as is a fallback equal to
// the primary. httpc nil uses http.DefaultClient.
func New(env Env, role Role, override string, httpc Doer) *Router {
	if env == nil {
		env = OSEnv
	}
	if httpc == nil {
		httpc = defaultHTTP
	}
	primary, fallback := Specs(env, role, override)
	r := &Router{Role: role, Env: env}
	seen := map[string]bool{}
	for _, spec := range []string{primary, fallback} {
		if spec == "" {
			continue
		}
		pn, model := ParseSpec(spec)
		if model == "" {
			log.Printf("llm: ignoring spec %q: no model", spec)
			continue
		}
		p := newProvider(env, pn, httpc)
		if p == nil || !p.Configured() || seen[pn+":"+model] {
			continue
		}
		seen[pn+":"+model] = true
		r.Targets = append(r.Targets, Target{Provider: p, Model: model})
	}
	return r
}
