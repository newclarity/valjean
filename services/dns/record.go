// Package dns describes a domain's DNS the way a site file does: by purpose,
// with a list for everything else. It turns that into records, looks up what
// is live today, and reports mistakes and what is missing.
package dns

import (
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/publicsuffix"
	"gopkg.in/yaml.v3"
)

// Apex is how the name of the bare domain is written.
const Apex = "@"

// The types of record a site file can hold.
const (
	A     = "A"
	AAAA  = "AAAA"
	CNAME = "CNAME"
	MX    = "MX"
	TXT   = "TXT"
	SRV   = "SRV"
	CAA   = "CAA"
	NS    = "NS"
)

// Types lists every type a site file can hold.
var Types = []string{A, AAAA, CNAME, MX, TXT, SRV, CAA, NS}

// Section is the DNS of one domain.
type Section struct {
	// Website says where the site is hosted. It becomes the records for the
	// bare domain and www.
	Website *Website `yaml:"website,omitempty"`
	// Email says who runs the domain's email. It becomes the mail records.
	Email *Email `yaml:"email,omitempty"`
	// Records holds every other record.
	Records []Record `yaml:"records,omitempty"`
	// Dropped lists records that are live today and should go away.
	Dropped []Match `yaml:"dropped,omitempty"`
}

// Website is where the site is hosted.
type Website struct {
	// Host is one of the supported hosts, such as github-pages.
	Host string `yaml:"host"`
	// Account is the user's account name at the host, when its records need it.
	Account string `yaml:"account,omitempty"`
	// Proxied is whether visitors go through Cloudflare, which redirects need.
	// The default is true.
	Proxied *bool `yaml:"proxied,omitempty"`
}

// Email is who runs the domain's email.
type Email struct {
	// Provider is one of the supported email providers, or none for a domain
	// that gets no mail.
	Provider string `yaml:"provider"`
}

// Record is one DNS record.
type Record struct {
	// Name is the part before the domain, such as shop, or @ for the bare domain.
	Name string `yaml:"name"`
	// Type is A, AAAA, CNAME, MX, TXT, SRV, CAA or NS.
	Type string `yaml:"type"`
	// Value is what the record holds, as a zone file has it, without quotes
	// around text and without an MX record's priority.
	Value string `yaml:"value"`
	// Priority is for MX records. Servers with a lower one are tried first.
	Priority *int `yaml:"priority,omitempty"`
	// Proxied sends visitors through Cloudflare (the orange cloud). It is for
	// A, AAAA and CNAME records.
	Proxied bool `yaml:"proxied,omitempty"`
}

// Match picks records by name and, when given, by type and value.
type Match struct {
	Name  string `yaml:"name"`
	Type  string `yaml:"type,omitempty"`
	Value string `yaml:"value,omitempty"`
}

// Matches reports whether the match picks a record.
func (m Match) Matches(r Record) bool {
	return strings.EqualFold(m.Name, r.Name) &&
		(m.Type == "" || strings.EqualFold(m.Type, r.Type)) &&
		(m.Value == "" || clean(Record{Name: r.Name, Type: r.Type, Value: m.Value}).Value == r.Value)
}

// Same reports whether two records say the same thing in DNS.
func (r Record) Same(other Record) bool {
	return r.Name == other.Name && r.Type == other.Type && r.Value == other.Value && r.priority() == other.priority()
}

func (r Record) priority() (n int) {
	if r.Priority != nil && r.Type == MX {
		n = *r.Priority
	}
	return n
}

// IsAddress reports whether the record says where a name's server is.
func (r Record) IsAddress() bool {
	return r.Type == A || r.Type == AAAA || r.Type == CNAME
}

// IsSPF reports whether the record says who may send the domain's email.
func (r Record) IsSPF() bool {
	return r.Type == TXT && strings.HasPrefix(strings.ToLower(r.Value), "v=spf1")
}

// IsDMARC reports whether the record says what to do with forged email.
func (r Record) IsDMARC() bool {
	return r.Type == TXT && r.Name == "_dmarc"
}

// IsDKIM reports whether the record holds a key that signs email.
func (r Record) IsDKIM() bool {
	return (r.Type == TXT || r.Type == CNAME) && strings.Contains(r.Name+".", "._domainkey.")
}

// Content is the value with an MX record's priority in front.
func (r Record) Content() (s string) {
	s = r.Value
	if r.Type == MX {
		s = strconv.Itoa(r.priority()) + " " + r.Value
	}
	return s
}

// FullName is the record's name with the domain.
func (r Record) FullName(domain string) string {
	return FullName(r.Name, domain)
}

// FullName joins a name and its domain.
func FullName(name, domain string) (full string) {
	full = name + "." + domain
	if name == Apex {
		full = domain
	}
	return full
}

// ShortName is a full name without its domain. It is not ok when the name
// isn't in the domain.
func ShortName(full, domain string) (name string, ok bool) {
	full = host(full)
	switch {
	case full == domain:
		name, ok = Apex, true
	default:
		name, ok = strings.CutSuffix(full, "."+domain)
	}
	return name, ok
}

// Found turns a provider's record, whose name is a full one, into a site
// file's. It is not ok for a type that a site file can't hold, or for another
// domain's name.
func Found(domain string, r Record) (out Record, ok bool) {
	out = r
	out.Name, ok = ShortName(r.Name, domain)
	ok = ok && slices.Contains(Types, r.Type)
	if r.Type != MX {
		out.Priority = nil
	}
	return clean(out), ok
}

// Line is the record as one line of a site file's list.
func (r Record) Line() (s string) {
	var node yaml.Node
	var data []byte
	var err error

	err = node.Encode(r)
	if err == nil {
		node.Style = yaml.FlowStyle
		data, err = yaml.Marshal(&node)
	}
	if err != nil {
		// A struct of plain values always encodes.
		panic(err)
	}
	return "- " + strings.TrimSpace(string(data))
}

// CheckDomain fails unless a name is one that people register, such as
// example.com, and not a subdomain of one.
func CheckDomain(domain string) (err error) {
	var whole string

	whole, err = publicsuffix.EffectiveTLDPlusOne(domain)
	if err != nil {
		err = NewErr(ErrInvalidDomain, "name", domain, err)
		goto end
	}
	if whole != domain {
		err = NewErr(ErrInvalidDomain, "name", domain, "use", whole)
	}
end:
	return err
}

// WholeDomain is the registered domain a host is in, or "".
func WholeDomain(name string) (whole string) {
	var err error

	whole, err = publicsuffix.EffectiveTLDPlusOne(host(name))
	if err != nil {
		whole = ""
	}
	return whole
}

var (
	reName = regexp.MustCompile(`^(\*|[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)*$`)
	reHost = regexp.MustCompile(`^([a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)
	reCAA  = regexp.MustCompile(`^(\d{1,3}) +([A-Za-z0-9]+) +"?([^"]*)"?$`)
)

// host is a host name in lowercase without the dot that may end it.
func host(s string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), "."))
}

// clean writes a record in the one form that records are compared in. What
// is wrong with it stays as it is, for problemWith to report.
func clean(r Record) (out Record) {
	var addr netip.Addr
	var err error
	var parts []string

	out = r
	out.Name = strings.ToLower(strings.TrimSpace(r.Name))
	out.Type = strings.ToUpper(strings.TrimSpace(r.Type))
	out.Value = strings.TrimSpace(r.Value)
	switch out.Type {
	case A, AAAA:
		addr, err = netip.ParseAddr(out.Value)
		if err == nil {
			out.Value = addr.String()
		}
	case CNAME, MX, NS:
		out.Value = host(out.Value)
	case TXT:
		out.Value = unquote(out.Value)
	case SRV:
		parts = strings.Fields(out.Value)
		if len(parts) == 4 {
			parts[3] = host(parts[3])
		}
		out.Value = strings.Join(parts, " ")
	case CAA:
		parts = reCAA.FindStringSubmatch(out.Value)
		if parts != nil {
			out.Value = parts[1] + " " + strings.ToLower(parts[2]) + ` "` + parts[3] + `"`
		}
	}
	return out
}

// problemWith says what is wrong with a clean record, or "".
func problemWith(r Record, domain string) (reason string) {
	var addr netip.Addr
	var err error

	switch {
	case r.Name == "":
		reason = "it needs a name; use @ for the bare domain"
	case r.Name == domain || strings.HasSuffix(r.Name, "."+domain):
		short, _ := ShortName(r.Name, domain)
		reason = "leave the domain out of the name: use " + strconv.Quote(short)
	case r.Name != Apex && !reName.MatchString(r.Name):
		reason = "the name can hold only letters, digits, -, _ and dots, or start with *"
	case r.Value == "":
		reason = "it needs a value"
	case r.Priority != nil && r.Type != MX:
		reason = "only an MX record takes a priority"
	case r.Proxied && !r.IsAddress():
		reason = "only A, AAAA and CNAME records can be proxied"
	}
	if reason != "" {
		goto end
	}
	switch r.Type {
	case A, AAAA:
		addr, err = netip.ParseAddr(r.Value)
		switch {
		case r.Type == A && (err != nil || !addr.Is4()):
			reason = "the value must be an IPv4 address, such as 192.0.2.1"
		case r.Type == AAAA && (err != nil || !addr.Is6() || addr.Is4In6() || addr.Zone() != ""):
			reason = "the value must be an IPv6 address, such as 2001:db8::1"
		}
	case CNAME, NS:
		if !reHost.MatchString(r.Value) {
			reason = "the value must be a full host name, such as shops.example.net"
		}
		if r.Type == CNAME && r.FullName(domain) == r.Value {
			reason = "it points at itself"
		}
		if r.Type == NS && r.Name == Apex {
			reason = "the domain's own nameservers are set at your registrar, not here"
		}
	case MX:
		switch {
		case !reHost.MatchString(r.Value):
			reason = "the value must be a mail server's full host name; an address goes in an A record of its own"
		case r.Priority == nil:
			reason = "it needs a priority, such as 10"
		case *r.Priority < 0 || *r.Priority > 65535:
			reason = "the priority must be from 0 to 65535"
		}
	case SRV:
		reason = srvProblem(r.Value)
	case CAA:
		if !reCAA.MatchString(r.Value) {
			reason = `the value must have a flag, a tag and a name, such as 0 issue "letsencrypt.org"`
		}
	case TXT:
		if len(r.Value) > 4000 {
			reason = "the text is too long"
		}
	default:
		reason = "the type must be one of " + strings.Join(Types, ", ")
	}
end:
	return reason
}

func srvProblem(value string) (reason string) {
	var parts []string
	var err error

	parts = strings.Fields(value)
	if len(parts) != 4 || !reHost.MatchString(parts[3]) {
		reason = "the value must have a priority, a weight, a port and a host name, such as 10 5 5060 sip.example.com"
		goto end
	}
	for _, p := range parts[:3] {
		_, err = strconv.ParseUint(p, 10, 16)
		if err != nil {
			reason = "the priority, weight and port must be numbers from 0 to 65535"
		}
	}
end:
	return reason
}

// unquote joins text written as one or more quoted strings, as DNS tools show
// it. Text that isn't quoted throughout stays as it is.
func unquote(s string) (out string) {
	var b strings.Builder
	var inside bool

	out = s
	if !strings.HasPrefix(s, `"`) || !strings.HasSuffix(s, `"`) || len(s) < 2 {
		goto end
	}
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '"':
			inside = !inside
		case !inside && s[i] != ' ' && s[i] != '\t':
			goto end
		case inside && s[i] == '\\' && i+1 < len(s):
			c, n := unescape(s[i+1:])
			b.WriteByte(c)
			i += n
		case inside:
			b.WriteByte(s[i])
		}
	}
	if !inside {
		out = b.String()
	}
end:
	return out
}

// unescape reads what follows a backslash: three digits for a byte, or a
// character that stands for itself. It returns how much it read.
func unescape(s string) (c byte, n int) {
	var code uint64
	var err error

	c, n = s[0], 1
	if len(s) < 3 {
		goto end
	}
	code, err = strconv.ParseUint(s[:3], 10, 8)
	if err == nil {
		c, n = byte(code), 3
	}
end:
	return c, n
}

// Quote writes text as quoted strings of at most 255 bytes, the most that one
// string in DNS can hold.
func Quote(s string) string {
	var parts []string
	var chunk string

	for first := true; first || s != ""; first = false {
		chunk = s[:min(len(s), 255)]
		s = s[len(chunk):]
		parts = append(parts, `"`+strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(chunk)+`"`)
	}
	return strings.Join(parts, " ")
}
