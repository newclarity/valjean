// Command valjean converts WordPress sites to a Hugo site.
package main

import (
	"os"

	"github.com/newclarity/valjean/valjeanpkg"
)

func main() {
	os.Exit(valjeanpkg.RunCLI(os.Args[1:]))
}
