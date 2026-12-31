// Package providers holds a page for each web host and email provider that a
// site file can name, and the checks that a contributed page has to pass.
package providers

import (
	"embed"

	"github.com/newclarity/valjean/services/dns"
)

// Files holds the pages that this version of Valjean came with.
//
//go:embed host/*.md email/*.md
var Files embed.FS

// BuiltIn is the catalog of the pages in Files.
func BuiltIn() (*dns.Catalog, error) {
	return dns.LoadCatalog(Files)
}
