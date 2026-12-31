package dns

import (
	"io"

	"github.com/miekg/dns"
)

// ReadZoneFile reads the records in a standard zone file, as most DNS
// providers export. It also returns the records it had to leave out: types a
// site file can't hold, and names outside the domain. The domain's own SOA and
// NS records aren't among either, since a new provider makes its own.
func ReadZoneFile(in io.Reader, domain string) (records []Record, left []string, err error) {
	var parser *dns.ZoneParser
	var r Record

	parser = dns.NewZoneParser(in, dns.Fqdn(domain), "")
	parser.SetDefaultTTL(3600)
	for rr, more := parser.Next(); more; rr, more = parser.Next() {
		name, inside := ShortName(rr.Header().Name, domain)
		if inside && name == Apex && (rr.Header().Rrtype == dns.TypeNS || rr.Header().Rrtype == dns.TypeSOA) {
			continue
		}
		r, inside = fromRR(rr, domain)
		if !inside || problemWith(r, domain) != "" {
			left = append(left, rr.String())
			continue
		}
		records = append(records, r)
	}
	err = parser.Err()
	if err != nil {
		err = NewErr(ErrZoneFile, "domain", domain, err)
		goto end
	}
	if len(records)+len(left) == 0 {
		err = NewErr(ErrZoneFile, "domain", domain, "reason", "it has no records")
	}
end:
	return records, left, err
}
