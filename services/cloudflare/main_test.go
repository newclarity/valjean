package cloudflare

import (
	"os"
	"testing"

	"github.com/mikeschinkel/go-dt"
)

func TestMain(m *testing.M) {
	err := dt.EnsureUserHomeDir()
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}
