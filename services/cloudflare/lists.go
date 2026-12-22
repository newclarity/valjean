package cloudflare

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/services"
)

const (
	redirectKind = "redirect"
	itemsPerPage = "500"
	// maxPolls times the poll interval is how long to wait for a list update.
	maxPolls = 90
)

// list is a Cloudflare list, without its items.
type list struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	NumItems    int    `json:"num_items,omitempty"`
}

type listItem struct {
	Redirect redirectItem `json:"redirect"`
}

// redirectItem is one redirect in a list. A status of 0 is Cloudflare's
// default, 301.
type redirectItem struct {
	SourceURL           string `json:"source_url"`
	TargetURL           string `json:"target_url"`
	StatusCode          int    `json:"status_code"`
	IncludeSubdomains   bool   `json:"include_subdomains"`
	SubpathMatching     bool   `json:"subpath_matching"`
	PreserveQueryString bool   `json:"preserve_query_string"`
}

func wantList(cfg *services.Config) services.Resource {
	var items map[string]string

	items = make(map[string]string, len(cfg.BulkRedirects.Redirects))
	for _, r := range cfg.BulkRedirects.Redirects {
		// Without a scheme the redirect answers both http and https.
		items[cfg.Domain+r.Source] = cfg.URL(r.Target)
	}
	return services.Resource{
		Kind:        services.RedirectList,
		Key:         cfg.BulkRedirects.List,
		Description: "Old URLs of " + cfg.Domain,
		Items:       items,
	}
}

// liveLists reads the account's redirect lists, and the items of the named one.
func (p *Provider) liveLists(ctx context.Context, name string) (live []services.Resource, err error) {
	var lists []list
	var r services.Resource

	lists, err = getAll[list](ctx, p.api, p.listsPath(), url.Values{})
	if err != nil {
		goto end
	}
	for _, l := range lists {
		if l.Kind != redirectKind {
			if l.Name == name {
				err = NewErr(ErrWrongListKind, "list", name, "kind", l.Kind)
				goto end
			}
			continue
		}
		r = services.Resource{Kind: services.RedirectList, Key: l.Name, Description: l.Description, ID: l.ID, Count: l.NumItems}
		if l.Name == name {
			r.Items, err = p.liveItems(ctx, l.ID)
			if err != nil {
				goto end
			}
		}
		live = append(live, r)
	}
end:
	return live, err
}

func (p *Provider) liveItems(ctx context.Context, listID string) (items map[string]string, err error) {
	var all []listItem
	var source string
	var dup bool

	all, err = getAll[listItem](ctx, p.api, p.listsPath()+"/"+listID+"/items", url.Values{"per_page": {itemsPerPage}})
	if err != nil {
		goto end
	}
	items = make(map[string]string, len(all))
	for _, it := range all {
		source = strings.TrimPrefix(strings.TrimPrefix(it.Redirect.SourceURL, "https://"), "http://")
		_, dup = items[source]
		if dup {
			// Listed by scheme too. Kept apart, it shows as one to remove.
			source = it.Redirect.SourceURL
		}
		items[source] = it.Redirect.outcome()
	}
end:
	return items, err
}

// outcome is where a redirect goes, followed by any setting that isn't the
// one this package uses.
func (r redirectItem) outcome() (s string) {
	var odd []string

	if r.StatusCode != 0 && r.StatusCode != http.StatusMovedPermanently {
		odd = append(odd, "status "+strconv.Itoa(r.StatusCode))
	}
	if r.IncludeSubdomains {
		odd = append(odd, "include subdomains")
	}
	if r.SubpathMatching {
		odd = append(odd, "subpath matching")
	}
	if r.PreserveQueryString {
		odd = append(odd, "preserve query string")
	}
	s = r.TargetURL
	if len(odd) > 0 {
		s += " [" + strings.Join(odd, ", ") + "]"
	}
	return s
}

// applyList creates the list when it isn't there, and replaces its items.
// Cloudflare swaps them all at once.
func (p *Provider) applyList(ctx context.Context, change services.Change) (err error) {
	var id string
	var created list
	var items []listItem
	var op struct {
		OperationID string `json:"operation_id"`
	}

	id = change.Live.ID
	if change.Action == services.Add {
		_, err = p.api.Call(ctx, http.MethodPost, p.listsPath(), list{
			Name:        change.Want.Key,
			Kind:        redirectKind,
			Description: change.Want.Description,
		}, &created)
		if err != nil {
			goto end
		}
		id = created.ID
	}
	for source, target := range change.Want.Items {
		items = append(items, listItem{Redirect: redirectItem{
			SourceURL:  source,
			TargetURL:  target,
			StatusCode: http.StatusMovedPermanently,
		}})
	}
	slices.SortFunc(items, func(a, b listItem) int { return strings.Compare(a.Redirect.SourceURL, b.Redirect.SourceURL) })
	_, err = p.api.Call(ctx, http.MethodPut, p.listsPath()+"/"+id+"/items", items, &op)
	if err != nil {
		goto end
	}
	err = p.waitFor(ctx, op.OperationID)
end:
	return err
}

// waitFor waits until Cloudflare has finished a list update.
func (p *Provider) waitFor(ctx context.Context, operation string) (err error) {
	var op struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}

	for range maxPolls {
		_, err = p.api.Call(ctx, http.MethodGet, p.listsPath()+"/bulk_operations/"+operation, nil, &op)
		if err != nil {
			goto end
		}
		switch op.Status {
		case "completed":
			goto end
		case "failed":
			err = NewErr(ErrListUpdate, "reason", op.Error)
			goto end
		}
		err = services.Sleep(ctx, p.poll)
		if err != nil {
			goto end
		}
	}
	err = NewErr(ErrListPending, "status", op.Status)
end:
	return err
}

func (p *Provider) listsPath() string {
	return "/accounts/" + p.zone.Account.ID + "/rules/lists"
}
