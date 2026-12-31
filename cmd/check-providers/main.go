// Command check-providers checks Valjean's pages about web hosts and email
// providers against the providers' own documentation. With --base and --head it
// checks the one page that a pull request changes, reading it from Git as data.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/newclarity/valjean/providers"
	"github.com/newclarity/valjean/services/dns"
)

func main() {
	var base, head string
	var err error

	flag.StringVar(&base, "base", "", "commit the pull request goes into")
	flag.StringVar(&head, "head", "", "last commit of the pull request")
	flag.Parse()
	if base == "" && head == "" {
		err = checkAll(context.Background())
	} else {
		err = checkPullRequest(context.Background(), base, head)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func checkAll(ctx context.Context) (err error) {
	var catalog *dns.Catalog
	var errs []error

	catalog, err = providers.BuiltIn()
	if err != nil {
		goto end
	}
	for _, page := range catalog.Pages() {
		errs = append(errs, providers.CheckPage(page), providers.CheckSources(ctx, providers.NewClient(), page))
	}
	err = providers.CombineErrs(errs)
end:
	return err
}

func checkPullRequest(ctx context.Context, base, head string) (err error) {
	var catalog *dns.Catalog
	var out, name, text string
	var page *dns.Page

	catalog, err = providers.BuiltIn()
	if err != nil {
		goto end
	}
	out, err = git(ctx, "diff", "--raw", "-z", "--no-renames", "--no-abbrev", base+"..."+head)
	if err != nil {
		goto end
	}
	name, err = providers.PageOf(parseChanges(out))
	if err != nil {
		goto end
	}
	if name == "" {
		fmt.Printf("no provider pages changed\n")
		goto end
	}
	text, err = git(ctx, "cat-file", "blob", head+":providers/"+name)
	if err != nil {
		goto end
	}
	page, err = dns.ParsePage(name, text)
	if err != nil {
		goto end
	}
	err = providers.CheckNew(page, catalog)
	if err != nil {
		goto end
	}
	err = providers.CheckSources(ctx, providers.NewClient(), page)
end:
	return err
}

// parseChanges reads git diff --raw -z: for each file a line of modes, IDs
// and a status, then the path.
func parseChanges(out string) (changes []providers.FileChange) {
	var parts, fields []string

	parts = strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(parts); i += 2 {
		fields = strings.Fields(strings.TrimPrefix(parts[i], ":"))
		if len(fields) == 5 {
			changes = append(changes, providers.FileChange{Mode: fields[1], Status: fields[4], Path: parts[i+1]})
		}
	}
	return changes
}

func git(ctx context.Context, args ...string) (out string, err error) {
	var data []byte
	var cmd *exec.Cmd

	cmd = exec.CommandContext(ctx, "git", args...)
	cmd.Stderr = os.Stderr
	data, err = cmd.Output()
	if err != nil {
		err = providers.NewErr(providers.ErrGit, "args", strings.Join(args, " "), err)
	}
	return string(data), err
}
