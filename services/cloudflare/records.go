package cloudflare

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/newclarity/valjean/services"
	"github.com/newclarity/valjean/services/dns"
)

// autoTTL lets Cloudflare choose how long others may keep a record.
const autoTTL = 1

// dnsRecord is a record as the API has it. SRV and CAA records are written
// with data instead of content.
type dnsRecord struct {
	ID       string         `json:"id,omitempty"`
	Type     string         `json:"type"`
	Name     string         `json:"name"`
	Content  string         `json:"content,omitempty"`
	Priority *int           `json:"priority,omitempty"`
	Proxied  bool           `json:"proxied"`
	TTL      int            `json:"ttl"`
	Data     map[string]any `json:"data,omitempty"`
}

// newRecord turns a site file's record into the API's.
func newRecord(domain string, r dns.Record) (out dnsRecord) {
	var parts []string

	out = dnsRecord{Type: r.Type, Name: r.FullName(domain), Content: r.Value, Priority: r.Priority, Proxied: r.Proxied, TTL: autoTTL}
	switch r.Type {
	case dns.TXT:
		out.Content = dns.Quote(r.Value)
	case dns.SRV:
		parts = strings.Fields(r.Value)
		out.Content = ""
		out.Data = map[string]any{
			"priority": number(parts[0]), "weight": number(parts[1]), "port": number(parts[2]), "target": parts[3],
		}
	case dns.CAA:
		parts = strings.SplitN(r.Value, " ", 3)
		out.Content = ""
		out.Data = map[string]any{"flags": number(parts[0]), "tag": parts[1], "value": strings.Trim(parts[2], `"`)}
	}
	return out
}

// number reads digits that the site file's checks have already passed.
func number(s string) (n int) {
	var err error

	n, err = strconv.Atoi(s)
	if err != nil {
		n = 0
	}
	return n
}

// record turns the API's record into a site file's. It is not ok for a type
// that a site file can't hold.
func (r dnsRecord) record(domain string) (out dns.Record, ok bool) {
	var value string

	value = r.Content
	if r.Type == dns.SRV && len(r.Data) > 0 {
		value = join(r.Data, "priority", "weight", "port", "target")
	}
	if r.Type == dns.CAA && len(r.Data) > 0 {
		value = join(r.Data, "flags", "tag", "value")
	}
	out, ok = dns.Found(domain, dns.Record{Name: r.Name, Type: r.Type, Value: value, Priority: r.Priority, Proxied: r.Proxied})
	return out, ok
}

// join writes some of a record's data in order, with spaces between.
func join(data map[string]any, keys ...string) string {
	var parts []string

	for _, key := range keys {
		switch v := data[key].(type) {
		case float64:
			parts = append(parts, strconv.Itoa(int(v)))
		case string:
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " ")
}

// liveRecords reads every record of a zone that a site file could hold.
func (p *Provider) liveRecords(ctx context.Context, z *zone) (live []services.Resource, err error) {
	var all []dnsRecord
	var r services.Resource
	var record dns.Record
	var ok bool

	all, err = getAll[dnsRecord](ctx, p.api, "/zones/"+z.ID+"/dns_records", url.Values{"per_page": {"100"}})
	if err != nil {
		goto end
	}
	for _, found := range all {
		record, ok = found.record(z.Name)
		if !ok {
			continue
		}
		r = services.NewDNSRecord(z.Name, record)
		r.ID = found.ID
		live = append(live, r)
	}
end:
	return live, err
}

func (p *Provider) applyRecord(ctx context.Context, change services.Change) (err error) {
	var path string
	var in dnsRecord

	path = "/zones/" + p.zones[cmp.Or(change.Want.Host, change.Live.Host)].ID + "/dns_records"
	if change.Action != services.Remove {
		in = newRecord(change.Want.Host, change.Want.Record)
	}
	switch change.Action {
	case services.Remove:
		_, err = p.api.Call(ctx, http.MethodDelete, path+"/"+change.Live.ID, nil, nil)
	case services.Update:
		_, err = p.api.Call(ctx, http.MethodPatch, path+"/"+change.Live.ID, in, nil)
	default:
		_, err = p.api.Call(ctx, http.MethodPost, path, in, nil)
	}
	return err
}
