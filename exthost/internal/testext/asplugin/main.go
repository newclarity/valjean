// Command asplugin is testext as a program that stays running.
package main

import (
	"github.com/newclarity/valjean-ext/vjplugin"
	"github.com/newclarity/valjean/exthost/internal/testext"
)

func main() {
	vjplugin.Serve(testext.Extension{})
}
