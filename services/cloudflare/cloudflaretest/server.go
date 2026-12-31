// Package cloudflaretest is a stand-in for the parts of Cloudflare's API that
// package cloudflare uses, so tests never reach the real one. It keeps the
// API's awkward habits: pages of results, a 404 for a phase without rules,
// list updates that finish later, and defaults it fills in.
package cloudflaretest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const (
	// Token is the one token the server accepts.
	Token = "test-token"
	// Zone and Account are the IDs of the one domain the server has.
	Zone    = "zone-1"
	Account = "account-1"

	// SinglePhase and BulkPhase name the two sets of rules.
	SinglePhase = "http_request_dynamic_redirect"
	BulkPhase   = "http_request_redirect"

	prefix = "/client/v4"
)

// Nameservers are the ones the domain gets.
var Nameservers = []string{"ada.ns.cloudflare.com", "bob.ns.cloudflare.com"}

// Object is a JSON object.
type Object = map[string]any

// List is a list in the account.
type List struct {
	ID          string
	Name        string
	Kind        string
	Description string
	// Items hold what the API gives under "redirect".
	Items []Object
}

// Server is a fake Cloudflare account with one zone.
type Server struct {
	Domain string
	Lists  []*List
	// Rules holds each phase's rules. A phase that isn't there has no ruleset.
	Rules map[string][]Object
	// Forbidden holds the start of each path the token has no permission for.
	Forbidden []string
	// Zones is how many zones the domain has. With none, adding it makes one.
	Zones int
	// Pending is whether the domain still uses other nameservers.
	Pending bool
	// Accounts is how many accounts the token sees.
	Accounts int
	// Records holds the domain's DNS records.
	Records []Object
	// Busy is how many writes to refuse with a 429 first.
	Busy int
	// FailUpdates makes list updates end as failed.
	FailUpdates bool
	// Site answers requests to any host but the API's.
	Site http.Handler

	mu       sync.Mutex
	http     *httptest.Server
	writes   []string
	pending  int
	replaced func()
	nextID   int
}

// New starts a server for a domain with nothing set up.
func New(t testing.TB, domain string) *Server {
	t.Helper()
	s := &Server{Domain: domain, Zones: 1, Accounts: 1, Rules: map[string][]Object{}}
	s.http = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.http.Close)
	return s
}

// RoundTrip sends every request to the server, whatever its host, so nothing
// a test does can leave the computer.
func (s *Server) RoundTrip(req *http.Request) (*http.Response, error) {
	to, err := url.Parse(s.http.URL)
	if err != nil {
		return nil, err
	}
	out := req.Clone(req.Context())
	out.Host = req.URL.Host
	out.URL.Scheme = to.Scheme
	out.URL.Host = to.Host
	return s.http.Client().Transport.RoundTrip(out)
}

// Client is an HTTP client that only reaches the server.
func (s *Server) Client() *http.Client {
	return &http.Client{Transport: s}
}

// Writes lists the requests so far that asked for a change.
func (s *Server) Writes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.writes)
}

// RemoveRecords takes away the records of a type, as if by hand.
func (s *Server) RemoveRecords(recordType string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Records = slices.DeleteFunc(s.Records, func(r Object) bool { return r["type"] == recordType })
}

// Rule returns the rule with a ref, or nil.
func (s *Server) Rule(phase, ref string) Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.Rules[phase] {
		if r["ref"] == ref {
			return r
		}
	}
	return nil
}

// List returns the list with a name, or nil.
func (s *Server) List(name string) *List {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.Lists {
		if l.Name == name {
			return l
		}
	}
	return nil
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Host != "api.cloudflare.com" {
		if s.Site == nil {
			http.NotFound(w, r)
			return
		}
		s.Site.ServeHTTP(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, prefix)
	if r.Method != http.MethodGet {
		s.writes = append(s.writes, r.Method+" "+path)
	}
	if r.Header.Get("Authorization") != "Bearer "+Token {
		// What the API gives for a malformed token.
		fail(w, http.StatusBadRequest, 6003, "Invalid request headers")
		return
	}
	for _, f := range s.Forbidden {
		if strings.HasPrefix(path, f) {
			fail(w, http.StatusForbidden, 10000, "Authentication error")
			return
		}
	}
	if r.Method != http.MethodGet && s.Busy > 0 {
		s.Busy--
		fail(w, http.StatusTooManyRequests, 10020, "pending operation")
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	scope := strings.Join(parts[:min(2, len(parts))], "/")
	switch {
	case path == "/zones" && r.Method == http.MethodPost:
		s.addZone(w, r)
	case path == "/zones":
		s.zones(w, r)
	case path == "/accounts":
		accounts := []Object{}
		for i := range s.Accounts {
			accounts = append(accounts, Object{"id": "account-" + strconv.Itoa(i+1)})
		}
		ok(w, accounts, Object{"page": 1, "total_pages": 1})
	case scope == "zones/"+Zone && len(parts) > 2 && parts[2] == "dns_records":
		s.records(w, r, parts[3:])
	case scope == "accounts/"+Account && len(parts) > 3 && parts[2] == "rules" && parts[3] == "lists":
		s.lists(w, r, parts[4:])
	case (scope == "accounts/"+Account || scope == "zones/"+Zone) && len(parts) > 2 && parts[2] == "rulesets":
		s.rulesets(w, r, parts[0], parts[3:])
	default:
		fail(w, http.StatusNotFound, 7003, "Could not route to "+path)
	}
}

func (s *Server) zones(w http.ResponseWriter, r *http.Request) {
	zones := []Object{}
	if name := r.URL.Query().Get("name"); name == "" || name == s.Domain {
		for i := range s.Zones {
			id := Account
			if i > 0 {
				id = "account-" + strconv.Itoa(i+1)
			}
			if r.URL.Query().Get("account.id") == "" || r.URL.Query().Get("account.id") == id {
				zone := s.zone()
				zone["id"], zone["account"] = "zone-"+strconv.Itoa(i+1), Object{"id": id}
				zones = append(zones, zone)
			}
		}
	}
	ok(w, zones, Object{"page": 1, "total_pages": 1})
}

func (s *Server) zone() Object {
	status := "active"
	if s.Pending {
		status = "pending"
	}
	return Object{"id": Zone, "status": status, "name_servers": Nameservers, "account": Object{"id": Account}}
}

func (s *Server) addZone(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name, Type string
		Account    struct{ ID string }
	}
	if !decode(w, r, &in) {
		return
	}
	if s.Zones > 0 || in.Name != s.Domain || in.Type != "full" || in.Account.ID != Account {
		fail(w, http.StatusBadRequest, 1061, "can't add "+in.Name)
		return
	}
	s.Zones, s.Pending = 1, true
	ok(w, s.zone(), nil)
}

// records keeps the API's rules: no CNAME beside an address, no record twice,
// text in quotes, and data instead of content for SRV and CAA.
func (s *Server) records(w http.ResponseWriter, r *http.Request, parts []string) {
	if r.Method == http.MethodGet {
		const perPage = 3
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil {
			page = 1
		}
		from := min((page-1)*perPage, len(s.Records))
		ok(w, s.Records[from:min(from+perPage, len(s.Records))], Object{"page": page, "total_pages": (len(s.Records) + perPage - 1) / perPage})
		return
	}
	at := -1
	if len(parts) == 1 {
		at = slices.IndexFunc(s.Records, func(rec Object) bool { return rec["id"] == parts[0] })
	}
	if r.Method != http.MethodPost && at < 0 {
		fail(w, http.StatusNotFound, 81044, "Record does not exist.")
		return
	}
	if r.Method == http.MethodDelete {
		s.Records = slices.Delete(s.Records, at, at+1)
		ok(w, Object{"id": parts[0]}, nil)
		return
	}
	in := Object{}
	if !decode(w, r, &in) {
		return
	}
	data, hasData := in["data"].(Object)
	content, _ := in["content"].(string)
	switch in["type"] {
	case "SRV":
		content = fmt.Sprintf("%v %v %v %v", data["priority"], data["weight"], data["port"], data["target"])
	case "CAA":
		content = fmt.Sprintf("%v %v %q", data["flags"], data["tag"], data["value"])
	case "TXT":
		hasData = !strings.HasPrefix(content, `"`)
	}
	if hasData != (in["type"] == "SRV" || in["type"] == "CAA") || content == "" {
		fail(w, http.StatusBadRequest, 9000, "DNS record is invalid")
		return
	}
	in["content"] = content
	for i, rec := range s.Records {
		if i == at || rec["name"] != in["name"] {
			continue
		}
		if rec["type"] == in["type"] && rec["content"] == content {
			fail(w, http.StatusBadRequest, 81058, "An identical record already exists.")
			return
		}
		if address(rec) && address(in) && (rec["type"] == "CNAME" || in["type"] == "CNAME") {
			fail(w, http.StatusBadRequest, 81053, "An A, AAAA, or CNAME record with that host already exists.")
			return
		}
	}
	if at >= 0 {
		in["id"] = parts[0]
		s.Records[at] = in
	} else {
		in["id"] = s.id("record")
		s.Records = append(s.Records, in)
	}
	ok(w, in, nil)
}

func address(rec Object) bool {
	return rec["type"] == "A" || rec["type"] == "AAAA" || rec["type"] == "CNAME"
}

// ZoneFile gives the domain's records as its nameservers would, with an
// address of Cloudflare's in place of a proxied one.
func (s *Server) ZoneFile() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	for _, ns := range Nameservers {
		fmt.Fprintf(&b, "%s. NS %s.\n", s.Domain, ns)
	}
	for _, rec := range s.Records {
		content := rec["content"].(string)
		switch {
		case rec["proxied"] == true:
			fmt.Fprintf(&b, "%s. A 104.16.0.1\n", rec["name"])
			continue
		case rec["type"] == "CNAME" || rec["type"] == "SRV":
			content += "."
		case rec["type"] == "MX":
			content = fmt.Sprintf("%v %s.", rec["priority"], content)
		}
		fmt.Fprintf(&b, "%s. %s %s\n", rec["name"], rec["type"], content)
	}
	return b.String()
}

func (s *Server) lists(w http.ResponseWriter, r *http.Request, parts []string) {
	what := r.Method + " " + strconv.Itoa(len(parts))
	switch {
	case what == "GET 0":
		// One per page, to test that every page is read.
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil {
			page = 1
		}
		found := []Object{}
		if page <= len(s.Lists) {
			l := s.Lists[page-1]
			found = append(found, Object{"id": l.ID, "name": l.Name, "kind": l.Kind, "description": l.Description, "num_items": len(l.Items)})
		}
		ok(w, found, Object{"page": page, "total_pages": len(s.Lists)})
	case what == "POST 0":
		var in struct{ Name, Kind, Description string }
		if !decode(w, r, &in) {
			return
		}
		l := &List{ID: s.id("list"), Name: in.Name, Kind: in.Kind, Description: in.Description}
		s.Lists = append(s.Lists, l)
		ok(w, Object{"id": l.ID}, nil)
	case what == "GET 2" && parts[0] == "bulk_operations":
		s.operation(w)
	case what == "GET 2" && parts[1] == "items":
		s.items(w, r, s.listByID(parts[0]))
	case what == "PUT 2" && parts[1] == "items":
		s.replace(w, r, s.listByID(parts[0]))
	default:
		fail(w, http.StatusMethodNotAllowed, 10405, "not something package cloudflare should ask for")
	}
}

func (s *Server) listByID(id string) *List {
	i := slices.IndexFunc(s.Lists, func(l *List) bool { return l.ID == id })
	if i < 0 {
		return &List{}
	}
	return s.Lists[i]
}

// items gives two items per page, with a cursor to the next.
func (s *Server) items(w http.ResponseWriter, r *http.Request, l *List) {
	at := 0
	if r.URL.Query().Get("cursor") != "" {
		_, err := fmt.Sscanf(r.URL.Query().Get("cursor"), "after-%d", &at)
		if err != nil {
			fail(w, http.StatusBadRequest, 10400, "invalid cursor")
			return
		}
	}
	end := min(at+2, len(l.Items))
	found := []Object{}
	for _, it := range l.Items[at:end] {
		found = append(found, Object{"id": "item", "redirect": it})
	}
	cursors := Object{}
	if end < len(l.Items) {
		cursors["after"] = fmt.Sprintf("after-%d", end)
	}
	ok(w, found, Object{"cursors": cursors})
}

// replace starts an update of every item, which takes effect only once the
// operation has been asked about three times.
func (s *Server) replace(w http.ResponseWriter, r *http.Request, l *List) {
	var in []struct {
		Redirect Object `json:"redirect"`
	}
	if !decode(w, r, &in) {
		return
	}
	if s.pending > 0 {
		fail(w, http.StatusTooManyRequests, 10020, "pending operation")
		return
	}
	items := []Object{}
	for _, it := range in {
		// A default the caller doesn't send.
		it.Redirect["preserve_path_suffix"] = true
		items = append(items, it.Redirect)
	}
	s.pending = 3
	s.replaced = func() { l.Items = items }
	ok(w, Object{"operation_id": "op-1"}, nil)
}

func (s *Server) operation(w http.ResponseWriter) {
	s.pending = max(0, s.pending-1)
	switch {
	case s.pending > 0:
		ok(w, Object{"id": "op-1", "status": "running"}, nil)
	case s.FailUpdates:
		ok(w, Object{"id": "op-1", "status": "failed", "error": "duplicate items"}, nil)
	default:
		if s.replaced != nil {
			s.replaced()
		}
		s.replaced = nil
		ok(w, Object{"id": "op-1", "status": "completed"}, nil)
	}
}

func (s *Server) rulesets(w http.ResponseWriter, r *http.Request, scope string, parts []string) {
	phase, kind := SinglePhase, "zone"
	if scope == "accounts" {
		phase, kind = BulkPhase, "root"
	}
	_, exists := s.Rules[phase]
	id := "ruleset-" + kind
	path := strings.Join(parts, "/")
	switch {
	case r.Method == http.MethodGet && path == "phases/"+phase+"/entrypoint":
		if !exists {
			fail(w, http.StatusNotFound, 10003, "could not find entrypoint ruleset in the "+phase+" phase")
			return
		}
		ok(w, Object{"id": id, "phase": phase, "rules": s.Rules[phase]}, nil)
	case r.Method == http.MethodPost && path == "":
		var in struct {
			Kind, Phase string
			Rules       []Object
		}
		if !decode(w, r, &in) {
			return
		}
		if exists || in.Kind != kind || in.Phase != phase {
			fail(w, http.StatusBadRequest, 20217, "exceeded maximum number of rulesets for the phase")
			return
		}
		s.Rules[phase] = []Object{}
		for _, rl := range in.Rules {
			s.addRule(phase, rl)
		}
		ok(w, Object{"id": id}, nil)
	case r.Method == http.MethodPost && exists && path == id+"/rules":
		rl := Object{}
		if !decode(w, r, &rl) {
			return
		}
		s.addRule(phase, rl)
		ok(w, Object{"id": id}, nil)
	case exists && len(parts) == 3 && parts[0] == id && parts[1] == "rules":
		s.changeRule(w, r, phase, parts[2])
	default:
		fail(w, http.StatusMethodNotAllowed, 10405, "not something package cloudflare should ask for")
	}
}

func (s *Server) addRule(phase string, rl Object) {
	rl["id"] = s.id("rule")
	s.Rules[phase] = append(s.Rules[phase], rl)
}

func (s *Server) changeRule(w http.ResponseWriter, r *http.Request, phase, id string) {
	i := slices.IndexFunc(s.Rules[phase], func(rl Object) bool { return rl["id"] == id })
	if i < 0 {
		fail(w, http.StatusNotFound, 10004, "no such rule")
		return
	}
	switch r.Method {
	case http.MethodPatch:
		rl := Object{}
		if !decode(w, r, &rl) {
			return
		}
		rl["id"] = id
		s.Rules[phase][i] = rl
	case http.MethodDelete:
		s.Rules[phase] = slices.Delete(s.Rules[phase], i, i+1)
	}
	ok(w, Object{"id": "ruleset"}, nil)
}

func (s *Server) id(kind string) string {
	s.nextID++
	return kind + "-new-" + strconv.Itoa(s.nextID)
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	err := json.NewDecoder(r.Body).Decode(out)
	if err != nil {
		fail(w, http.StatusBadRequest, 10400, err.Error())
	}
	return err == nil
}

func ok(w http.ResponseWriter, result any, info Object) {
	write(w, http.StatusOK, Object{"success": true, "errors": []Object{}, "result": result, "result_info": info})
}

func fail(w http.ResponseWriter, status, code int, message string) {
	write(w, status, Object{"success": false, "errors": []Object{{"code": code, "message": message}}, "result": nil})
}

func write(w http.ResponseWriter, status int, body Object) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	err := json.NewEncoder(w).Encode(body)
	if err != nil {
		panic(err)
	}
}
