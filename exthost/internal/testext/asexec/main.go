// Command asexec is testext as a program run once per call.
package main

import (
	"github.com/newclarity/valjean-ext/vjexec"
	"github.com/newclarity/valjean/exthost/internal/testext"
)

func main() {
	vjexec.Serve(testext.Extension{})
}
