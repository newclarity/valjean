package cloudflare

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/services"
)

const (
	// singlePhase holds a zone's Single Redirects, bulkPhase an account's
	// Bulk Redirect rules. Cloudflare runs singlePhase first.
	singlePhase = "http_request_dynamic_redirect"
	bulkPhase   = "http_request_redirect"

	redirectAction = "redirect"
	pathField      = "http.request.uri.path"
	fullURIField   = "http.request.full_uri"
	hostField      = "http.host"
)

// The settings of a rule that are compared.
const (
	fieldAction      = "action"
	fieldEnabled     = "enabled"
	fieldDescription = "description"
	fieldExpression  = "expression"
	fieldList        = "list"
	fieldListKey     = "list key"
	fieldStatus      = "status"
	fieldTarget      = "target"
	fieldTargetExpr  = "target expression"
	fieldKeepQuery   = "preserve query string"
)

type ruleset struct {
	ID    string `json:"id,omitempty"`
	Name  string `json:"name,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Phase string `json:"phase,omitempty"`
	Rules []rule `json:"rules"`
}

type rule struct {
	ID               string           `json:"id,omitempty"`
	Ref              string           `json:"ref,omitempty"`
	Description      string           `json:"description"`
	Expression       string           `json:"expression"`
	Action           string           `json:"action"`
	ActionParameters actionParameters `json:"action_parameters"`
	// Enabled is true when Cloudflare leaves it out.
	Enabled *bool `json:"enabled,omitempty"`
}

type actionParameters struct {
	FromList  *fromList  `json:"from_list,omitempty"`
	FromValue *fromValue `json:"from_value,omitempty"`
}

type fromList struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

type fromValue struct {
	StatusCode          int       `json:"status_code,omitempty"`
	TargetURL           targetURL `json:"target_url"`
	PreserveQueryString bool      `json:"preserve_query_string"`
}

// targetURL is a fixed URL or an expression that makes one.
type targetURL struct {
	Value      string `json:"value,omitempty"`
	Expression string `json:"expression,omitempty"`
}

func wantListRule(cfg *services.Config) services.Resource {
	return services.Resource{
		Kind:        services.RedirectListRule,
		Key:         cfg.BulkRedirects.Ref,
		Description: "Old URLs of " + cfg.Domain,
		// The description isn't in the config, so any will do.
		Fields: map[string]string{
			fieldAction:     redirectAction,
			fieldEnabled:    "true",
			fieldExpression: fullURIField + " in $" + cfg.BulkRedirects.List,
			fieldList:       cfg.BulkRedirects.List,
			fieldListKey:    fullURIField,
		},
	}
}

// wantSingle is a Single Redirect, for one host only unless host is "".
func wantSingle(cfg *services.Config, w services.WildcardRedirect, host string) services.Resource {
	var target, expr, match string

	target = cfg.URL(w.Target)
	if w.SameHost {
		target = ""
		expr = `concat("https://", http.host, "` + w.Target + `")`
	}
	match = matchExpression(w.Path, w.Except)
	if host != "" {
		match = hostPrefix + host + `" and ` + match + ")"
	}
	return services.Resource{
		Kind:        services.WildcardRule,
		Host:        host,
		Key:         w.Ref,
		Description: w.Description,
		Fields: map[string]string{
			fieldAction:      redirectAction,
			fieldEnabled:     "true",
			fieldDescription: w.Description,
			fieldExpression:  match,
			fieldStatus:      strconv.Itoa(http.StatusMovedPermanently),
			fieldTarget:      target,
			fieldTargetExpr:  expr,
			fieldKeepQuery:   "false",
		},
	}
}

// hostPrefix starts the expression of a rule for one host.
const hostPrefix = "(" + hostField + ` eq "`

// hostOf returns the one host a rule made by wantSingle is for, or "".
func hostOf(expression string) (host string) {
	var rest string
	var ok bool

	rest, ok = strings.CutPrefix(expression, hostPrefix)
	if ok {
		host, _, _ = strings.Cut(rest, `"`)
	}
	return host
}

// matchExpression matches any of the patterns except the given paths. Its
// form is what an existing site's rules have, so they compare as equal.
func matchExpression(patterns, except []string) (expr string) {
	var parts, quoted []string

	for _, p := range patterns {
		parts = append(parts, pathField+` wildcard r"`+p+`"`)
	}
	expr = strings.Join(parts, " or ")
	if len(parts) > 1 {
		expr = "(" + expr + ")"
	}
	if len(except) == 0 {
		goto end
	}
	for _, p := range except {
		quoted = append(quoted, `"`+p+`"`)
	}
	expr = "(" + expr + " and not " + pathField + " in {" + strings.Join(quoted, " ") + "})"
end:
	return expr
}

// liveRules reads every rule in the phase for a kind. A phase without rules
// yet has no ruleset, which Cloudflare reports as not found.
func (p *Provider) liveRules(ctx context.Context, kind services.Kind) (live []services.Resource, err error) {
	var rs ruleset
	var scope, phase string

	scope, phase = p.phase(kind)
	_, err = p.api.Call(ctx, http.MethodGet, scope+"/rulesets/phases/"+phase+"/entrypoint", nil, &rs)
	if errors.Is(err, ErrNotFound) {
		err = nil
	}
	if err != nil {
		goto end
	}
	p.rulesets[phase] = rs.ID
	for _, r := range rs.Rules {
		live = append(live, r.resource(kind))
	}
end:
	return live, err
}

// phase is the API path a kind's rules live under, and their phase.
func (p *Provider) phase(kind services.Kind) (scope, phase string) {
	scope = "/zones/" + p.zone.ID
	phase = singlePhase
	if kind == services.RedirectListRule {
		scope = "/accounts/" + p.zone.Account.ID
		phase = bulkPhase
	}
	return scope, phase
}

// resource turns a live rule into plain data.
func (r rule) resource(kind services.Kind) (res services.Resource) {
	var status int

	res = services.Resource{
		Kind:        kind,
		Key:         r.Ref,
		Description: r.Description,
		ID:          r.ID,
		Host:        hostOf(r.Expression),
		Fields: map[string]string{
			fieldAction:      r.Action,
			fieldEnabled:     strconv.FormatBool(r.Enabled == nil || *r.Enabled),
			fieldDescription: r.Description,
			fieldExpression:  r.Expression,
		},
	}
	if res.Key == "" {
		// A rule made without a ref goes by its ID.
		res.Key = r.ID
	}
	if r.ActionParameters.FromList != nil {
		res.Fields[fieldList] = r.ActionParameters.FromList.Name
		res.Fields[fieldListKey] = r.ActionParameters.FromList.Key
	}
	if r.ActionParameters.FromValue != nil {
		status = r.ActionParameters.FromValue.StatusCode
		if status == 0 {
			status = http.StatusMovedPermanently
		}
		res.Fields[fieldStatus] = strconv.Itoa(status)
		res.Fields[fieldTarget] = r.ActionParameters.FromValue.TargetURL.Value
		res.Fields[fieldTargetExpr] = r.ActionParameters.FromValue.TargetURL.Expression
		res.Fields[fieldKeepQuery] = strconv.FormatBool(r.ActionParameters.FromValue.PreserveQueryString)
	}
	return res
}

// newRule turns a wanted resource back into a rule.
func newRule(want services.Resource) (r rule) {
	var enabled bool

	enabled = true
	r = rule{
		Ref:         want.Key,
		Description: want.Description,
		Expression:  want.Fields[fieldExpression],
		Action:      redirectAction,
		Enabled:     &enabled,
	}
	if want.Kind == services.RedirectListRule {
		r.ActionParameters.FromList = &fromList{Name: want.Fields[fieldList], Key: want.Fields[fieldListKey]}
		goto end
	}
	r.ActionParameters.FromValue = &fromValue{
		StatusCode: http.StatusMovedPermanently,
		TargetURL:  targetURL{Value: want.Fields[fieldTarget], Expression: want.Fields[fieldTargetExpr]},
	}
end:
	return r
}

// applyRule adds, changes or removes one rule and touches no other. It never
// uses PUT, which replaces every rule in the phase.
func (p *Provider) applyRule(ctx context.Context, change services.Change) (err error) {
	var scope, phase, rules string
	var r rule
	var created ruleset

	scope, phase = p.phase(change.Want.Kind)
	if change.Action == services.Remove {
		scope, phase = p.phase(change.Live.Kind)
	}
	rules = scope + "/rulesets/" + p.rulesets[phase] + "/rules"
	r = newRule(change.Want)
	switch {
	case change.Action == services.Remove:
		_, err = p.api.Call(ctx, http.MethodDelete, rules+"/"+change.Live.ID, nil, nil)
	case change.Action == services.Update:
		if change.Want.Kind == services.RedirectListRule {
			r.Description = change.Live.Description
		}
		_, err = p.api.Call(ctx, http.MethodPatch, rules+"/"+change.Live.ID, r, nil)
	case p.rulesets[phase] != "":
		_, err = p.api.Call(ctx, http.MethodPost, rules, r, nil)
	default:
		// The first rule makes the phase's ruleset. If one has appeared since
		// it was read, Cloudflare refuses this instead of replacing it.
		_, err = p.api.Call(ctx, http.MethodPost, scope+"/rulesets", ruleset{
			Name: "default", Kind: rulesetKind(change.Want.Kind), Phase: phase, Rules: []rule{r},
		}, &created)
		p.rulesets[phase] = created.ID
	}
	return err
}

func rulesetKind(kind services.Kind) (name string) {
	name = "zone"
	if kind == services.RedirectListRule {
		name = "root"
	}
	return name
}
