package dns

import (
	"context"
	"crypto/rand"
	"errors"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

// Client asks nameservers directly, so that no cache hides a change.
type Client struct {
	// Servers, when set, answer every question instead of the domain's own
	// nameservers. Each is an address with a port. Tests use it.
	Servers []string
	// Timeout is for one question.
	Timeout time.Duration
	// Tries and Wait allow for changes that take a while to reach every
	// nameserver.
	Tries int
	Wait  time.Duration
}

// Default is the client that Valjean's commands use.
var Default = &Client{Timeout: 4 * time.Second, Tries: 13, Wait: 5 * time.Second}

// Live is what a domain's DNS says today, as far as a lookup can tell.
type Live struct {
	// Nameservers is empty when the domain has none, as when nobody owns it.
	Nameservers []string
	Records     []Record
	// DNSSEC is on when the registrar publishes a key for the domain.
	DNSSEC bool
	// DNSSECUnknown is true when that could not be found out.
	DNSSECUnknown bool
}

// AtCloudflare reports whether Cloudflare answers for the domain already.
func (l *Live) AtCloudflare() bool {
	return slices.ContainsFunc(l.Nameservers, func(ns string) bool { return strings.HasSuffix(host(ns), ".ns.cloudflare.com") })
}

// at lists the live records with a name.
func (l *Live) at(name string) (records []Record) {
	for _, r := range l.Records {
		if r.Name == name {
			records = append(records, r)
		}
	}
	return records
}

// commonNames are the names a lookup always asks for. There is no way to ask
// a nameserver for all of a domain's names.
var commonNames = strings.Fields(`
	@ www www2 m mobile blog news shop store cart checkout pay payments billing invoice
	mail mail2 webmail email smtp imap pop pop3 mx mx1 mx2 relay exchange autodiscover autoconfig
	ftp sftp ssh cpanel whm webdisk cpcalendars cpcontacts plesk panel server host vpn remote
	api app apps admin portal my account accounts login auth sso secure dashboard crm
	docs doc wiki help support kb faq status forum community learn courses training events tickets
	booking book calendar meet drive files download downloads cdn static assets img images media video
	dev staging stage test beta demo sandbox old new git jobs careers about go link links click track
	newsletter lists send bounce bounces mg em email2 mandrill
	lyncdiscover sip msoid enterpriseregistration enterpriseenrollment
	_dmarc _mta-sts mta-sts _smtp._tls default._bimi _atproto _github-challenge _acme-challenge
	google._domainkey selector1._domainkey selector2._domainkey default._domainkey dkim._domainkey
	mail._domainkey k1._domainkey k2._domainkey k3._domainkey s1._domainkey s2._domainkey
	mandrill._domainkey mte1._domainkey mte2._domainkey smtp._domainkey mx._domainkey pm._domainkey
	fm1._domainkey fm2._domainkey fm3._domainkey sig1._domainkey zoho._domainkey zmail._domainkey
	protonmail._domainkey protonmail2._domainkey protonmail3._domainkey resend._domainkey
	brevo1._domainkey brevo2._domainkey hs1._domainkey hs2._domainkey cf2024-1._domainkey
	_sip._tls _sipfederationtls._tcp _autodiscover._tcp _imaps._tcp _submission._tcp _submissions._tcp
	_caldavs._tcp _carddavs._tcp _xmpp-client._tcp _xmpp-server._tcp`)

// maxAsking is how many questions wait for an answer at once.
const maxAsking = 16

// Lookup asks a domain's nameservers for the common names and the given ones.
func (c *Client) Lookup(ctx context.Context, domain string, names []string) (live *Live, err error) {
	var servers []string
	var wild, found []Record
	var ask, targets []string
	var name string
	var ok bool

	live = &Live{}
	live.Nameservers, servers, err = c.nameservers(ctx, domain)
	if err != nil || len(servers) == 0 {
		goto end
	}
	// A name nobody made gets an answer only from a wildcard record, which
	// would answer for every name below as well.
	wild, err = c.records(ctx, servers, domain, "valjean-"+strings.ToLower(rand.Text()))
	if err != nil {
		goto end
	}
	for _, name = range append(slices.Clone(commonNames), names...) {
		name = strings.ToLower(name)
		if !slices.Contains(ask, name) && (name == Apex || reName.MatchString(name)) && !strings.HasPrefix(name, "*") {
			ask = append(ask, name)
		}
	}
	found, err = c.all(ctx, servers, domain, ask)
	if err != nil {
		goto end
	}
	for _, r := range found {
		name, ok = ShortName(r.Value, domain)
		if r.Type == MX && ok && !slices.Contains(ask, name) && reName.MatchString(name) {
			ask = append(ask, name)
			targets = append(targets, name)
		}
	}
	if len(targets) > 0 {
		var more []Record
		more, err = c.all(ctx, servers, domain, targets)
		if err != nil {
			goto end
		}
		found = append(found, more...)
	}
	for _, r := range wild {
		r.Name = "*"
		live.Records = append(live.Records, r)
	}
	for _, r := range found {
		if !slices.ContainsFunc(wild, func(w Record) bool { w.Name = r.Name; return w.Same(r) }) {
			live.Records = append(live.Records, r)
		}
	}
	live.DNSSEC, err = c.signed(ctx, domain)
	if err != nil {
		live.DNSSECUnknown = true
		err = nil
	}
end:
	if err != nil {
		live = nil
		err = NewErr(ErrLookup, "domain", domain, err)
	}
	return live, err
}

// all asks for many names at once and gives the records in order of the names.
func (c *Client) all(ctx context.Context, servers []string, domain string, names []string) (all []Record, err error) {
	var wg sync.WaitGroup
	var turns chan struct{}
	var found [][]Record
	var errs []error

	turns = make(chan struct{}, maxAsking)
	found = make([][]Record, len(names))
	errs = make([]error, len(names))
	for i, name := range names {
		wg.Go(func() {
			turns <- struct{}{}
			found[i], errs[i] = c.records(ctx, servers, domain, name)
			<-turns
		})
	}
	wg.Wait()
	for _, e := range errs {
		if e != nil {
			err = e
			goto end
		}
	}
	all = slices.Concat(found...)
end:
	return all, err
}

// records asks for everything a name may have.
func (c *Client) records(ctx context.Context, servers []string, domain, name string) (found []Record, err error) {
	var types []uint16
	var msg *dns.Msg
	var r Record
	var ok bool

	types = []uint16{dns.TypeA, dns.TypeAAAA, dns.TypeMX, dns.TypeTXT}
	switch {
	case name == Apex:
		types = append(types, dns.TypeCAA)
	case strings.HasPrefix(name, "_") && (strings.HasSuffix(name, "._tcp") || strings.HasSuffix(name, "._tls") || strings.HasSuffix(name, "._udp")):
		types = []uint16{dns.TypeTXT, dns.TypeSRV}
	case strings.Contains(name, "_"):
		types = []uint16{dns.TypeTXT}
	}
	for _, t := range types {
		msg, err = c.ask(ctx, servers, FullName(name, domain), t)
		if err != nil {
			goto end
		}
		if msg.Rcode == dns.RcodeNameError {
			break
		}
		for _, rr := range append(slices.Clone(msg.Answer), msg.Ns...) {
			r, ok = fromRR(rr, domain)
			// Answers go on to where a CNAME leads, which isn't this name's.
			if !ok || r.Name != name || r.Type == NS && name == Apex {
				continue
			}
			if !slices.ContainsFunc(found, r.Same) {
				found = append(found, r)
			}
		}
		if slices.ContainsFunc(found, func(r Record) bool { return r.Type == NS || r.Type == CNAME }) {
			break
		}
	}
end:
	return found, err
}

// nameservers finds a domain's nameservers and their addresses.
func (c *Client) nameservers(ctx context.Context, domain string) (names, servers []string, err error) {
	var msg *dns.Msg
	var list []*net.NS
	var notFound *net.DNSError

	if len(c.Servers) > 0 {
		msg, err = c.ask(ctx, c.Servers, domain, dns.TypeNS)
		if err != nil {
			goto end
		}
		for _, rr := range msg.Answer {
			ns, ok := rr.(*dns.NS)
			if ok {
				names = append(names, host(ns.Ns))
			}
		}
		if len(names) > 0 {
			servers = c.Servers
		}
		goto end
	}
	list, err = net.DefaultResolver.LookupNS(ctx, domain+".")
	if errors.As(err, &notFound) && notFound.IsNotFound {
		err = nil
		goto end
	}
	if err != nil {
		goto end
	}
	for _, ns := range list {
		names = append(names, host(ns.Host))
	}
	servers, err = c.addresses(ctx, names)
end:
	slices.Sort(names)
	return names, servers, err
}

// addresses finds the servers' addresses, IPv4 first, since not every network
// has IPv6. It fails only when no server has one.
func (c *Client) addresses(ctx context.Context, names []string) (servers []string, err error) {
	var four, six []string
	var ips []net.IP

	if len(c.Servers) > 0 {
		servers = c.Servers
		goto end
	}
	for _, name := range names {
		ips, err = net.DefaultResolver.LookupIP(ctx, "ip", name)
		if err != nil {
			continue
		}
		for _, ip := range ips {
			if ip.To4() != nil {
				four = append(four, net.JoinHostPort(ip.String(), "53"))
				continue
			}
			six = append(six, net.JoinHostPort(ip.String(), "53"))
		}
	}
	servers = append(four, six...)
	if len(servers) > 0 {
		err = nil
	}
end:
	return servers, err
}

// ask puts one question to the servers in turn until one answers it.
func (c *Client) ask(ctx context.Context, servers []string, name string, t uint16) (answer *dns.Msg, err error) {
	var msg *dns.Msg
	var udp, tcp dns.Client

	msg = new(dns.Msg)
	msg.SetQuestion(dns.Fqdn(name), t)
	msg.SetEdns0(1232, false)
	udp = dns.Client{Timeout: c.Timeout, UDPSize: 1232}
	tcp = dns.Client{Timeout: c.Timeout, Net: "tcp"}
	for _, server := range servers[:min(len(servers), 4)] {
		answer, _, err = udp.ExchangeContext(ctx, msg, server)
		if err == nil && answer.Truncated {
			answer, _, err = tcp.ExchangeContext(ctx, msg, server)
		}
		if err == nil && (answer.Rcode == dns.RcodeSuccess || answer.Rcode == dns.RcodeNameError) {
			goto end
		}
		if err == nil {
			err = NewErr(ErrUnreachable, "server", server, "answer", dns.RcodeToString[answer.Rcode])
		}
		if ctx.Err() != nil {
			break
		}
	}
	err = NewErr(ErrUnreachable, "name", name, "type", dns.TypeToString[t], err)
end:
	return answer, err
}

// signed reports whether the zone above the domain has a DNSSEC key for it.
func (c *Client) signed(ctx context.Context, domain string) (yes bool, err error) {
	var servers []string
	var msg *dns.Msg

	_, above, _ := strings.Cut(domain, ".")
	_, servers, err = c.nameservers(ctx, above)
	if err != nil {
		goto end
	}
	if len(servers) == 0 {
		servers = c.Servers
	}
	if len(servers) == 0 {
		goto end
	}
	msg, err = c.ask(ctx, servers, domain, dns.TypeDS)
	if err != nil {
		goto end
	}
	yes = slices.ContainsFunc(msg.Answer, func(rr dns.RR) bool { return rr.Header().Rrtype == dns.TypeDS })
end:
	return yes, err
}

// Confirm asks Cloudflare's nameservers for every record of a setup, until
// they all give what the file has or the tries run out.
func (c *Client) Confirm(ctx context.Context, nameservers []string, setup *Setup) (err error) {
	var servers []string
	var errs []error
	var left, missing []Want
	var ok bool

	servers, err = c.addresses(ctx, nameservers)
	if err != nil || len(servers) == 0 {
		err = NewErr(ErrUnreachable, "nameservers", strings.Join(nameservers, ", "), err)
		goto end
	}
	left = setup.Wants
	for try := range max(c.Tries, 1) {
		if try > 0 {
			select {
			case <-ctx.Done():
				err = ctx.Err()
				goto end
			case <-time.After(c.Wait):
			}
		}
		missing = nil
		for _, w := range left {
			ok, err = c.confirmed(ctx, servers, setup.Domain, w)
			if err != nil {
				goto end
			}
			if !ok {
				missing = append(missing, w)
			}
		}
		left = missing
		if len(left) == 0 {
			goto end
		}
	}
	for _, w := range left {
		errs = append(errs, NewErr(ErrNotConfirmed, "name", w.FullName(setup.Domain), "type", w.Type, "value", w.Content()))
	}
	err = CombineErrs(errs)
end:
	return err
}

// confirmed asks for one record. Cloudflare may answer for a proxied record,
// or a CNAME at the bare domain, with addresses of its own choosing.
func (c *Client) confirmed(ctx context.Context, servers []string, domain string, w Want) (ok bool, err error) {
	var msg *dns.Msg
	var r Record
	var any, match bool
	var name string

	name = w.FullName(domain)
	if strings.HasPrefix(name, "*.") {
		name = "valjean-" + strings.ToLower(rand.Text()) + name[1:]
	}
	any = w.Proxied || w.Type == CNAME && w.Name == Apex
	for _, t := range []uint16{dns.StringToType[w.Type], dns.TypeA, dns.TypeAAAA} {
		msg, err = c.ask(ctx, servers, name, t)
		if err != nil {
			goto end
		}
		for _, rr := range append(slices.Clone(msg.Answer), msg.Ns...) {
			r, match = fromRR(rr, domain)
			ok = ok || match && any && r.IsAddress()
			r.Name = w.Name
			ok = ok || match && r.Same(w.Record)
		}
		if ok || !any {
			break
		}
	}
end:
	return ok, err
}

// fromRR turns a record from a nameserver or a zone file into a site file's.
// It is not ok for a type that a site file can't hold, or another domain's name.
func fromRR(rr dns.RR, domain string) (r Record, ok bool) {
	var priority int

	r.Name, ok = ShortName(rr.Header().Name, domain)
	if !ok {
		goto end
	}
	r.Type = dns.TypeToString[rr.Header().Rrtype]
	switch v := rr.(type) {
	case *dns.A:
		r.Value = v.A.String()
	case *dns.AAAA:
		r.Value = v.AAAA.String()
	case *dns.CNAME:
		r.Value = v.Target
	case *dns.MX:
		priority = int(v.Preference)
		r.Priority = &priority
		r.Value = v.Mx
	case *dns.TXT:
		for _, part := range v.Txt {
			// Each part is escaped as in a zone file, without its quotes.
			r.Value += unquote(`"` + part + `"`)
		}
	case *dns.SRV:
		r.Value = strings.Join([]string{
			strconv.Itoa(int(v.Priority)), strconv.Itoa(int(v.Weight)), strconv.Itoa(int(v.Port)), v.Target,
		}, " ")
	case *dns.CAA:
		r.Value = strconv.Itoa(int(v.Flag)) + " " + v.Tag + ` "` + v.Value + `"`
	case *dns.NS:
		r.Value = v.Ns
	default:
		ok = false
	}
	r = cleanFound(r)
end:
	return r, ok
}

// cleanFound is clean for a value that is no longer quoted, so that text
// which happens to start and end with a quote keeps them.
func cleanFound(r Record) (out Record) {
	var text string

	text = r.Value
	out = clean(r)
	if out.Type == TXT {
		out.Value = text
	}
	return out
}
