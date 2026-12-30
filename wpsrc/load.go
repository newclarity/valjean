package wpsrc

import (
	"github.com/mikeschinkel/go-dt"
)

// LoadArgs names a site's sources. At least one of WXR or Dump is required.
type LoadArgs struct {
	WXR         dt.Filepath
	Dump        dt.Filepath
	TablePrefix string
	// ReadBuffer is passed to LoadDump.
	ReadBuffer int64
	// DumpSite, when set, is the site already read from Dump with
	// TablePrefix, so the dump is not read again.
	DumpSite *Site
}

// LoadResult is a loaded site and what loading found out about its sources.
type LoadResult struct {
	Site *Site
	// TablePrefix is the prefix used to read the dump.
	TablePrefix string
	// OnlyInWXR and OnlyInDump count posts, pages and attachments that one
	// source had and the other lacked.
	OnlyInWXR  int
	OnlyInDump int
}

// Load reads a site from its WXR export, its database dump, or both. With
// both, the dump is the source of truth and the export fills in what the dump
// lacks: posts missing from it, and each post's recorded permalink.
func Load(args LoadArgs) (result *LoadResult, err error) {
	var wxr, dump *Site

	result = &LoadResult{}
	if args.WXR == "" && args.Dump == "" {
		err = NewErr(ErrNoSources)
		goto end
	}
	if args.WXR != "" {
		wxr, err = LoadWXR(args.WXR)
		if err != nil {
			goto end
		}
	}
	if args.DumpSite != nil {
		dump, result.TablePrefix = args.DumpSite, args.TablePrefix
	}
	if args.Dump != "" && dump == nil {
		dump, result.TablePrefix, err = LoadDump(LoadDumpArgs{
			Filepath:    args.Dump,
			TablePrefix: args.TablePrefix,
			ReadBuffer:  args.ReadBuffer,
		})
		if err != nil {
			goto end
		}
	}
	switch {
	case dump == nil:
		result.Site = wxr
	case wxr == nil:
		result.Site = dump
	default:
		result.Site = dump
		result.OnlyInWXR, result.OnlyInDump = merge(dump, wxr)
	}
end:
	return result, err
}

// merge fills dump from wxr and returns how many posts only one source had.
func merge(dump, wxr *Site) (onlyInWXR, onlyInDump int) {
	var dp *Post

	for name, value := range wxr.Options {
		if dump.Options[name] == "" {
			dump.Options[name] = value
		}
	}
	for tax, names := range wxr.TermNames {
		for slug, name := range names {
			dump.AddTermName(tax, slug, name)
		}
	}
	for tax, slugs := range wxr.TermSlugs {
		for id, slug := range slugs {
			dump.AddTermSlug(tax, id, slug)
		}
	}
	for id, nicename := range wxr.Authors {
		if dump.Authors[id] == "" {
			dump.Authors[id] = nicename
		}
	}
	for id, name := range wxr.AuthorNames {
		if dump.AuthorNames[id] == "" {
			dump.AuthorNames[id] = name
		}
	}
	for id, wp := range wxr.Posts {
		dp = dump.Posts[id]
		if dp == nil {
			dump.Posts[id] = wp
			onlyInWXR++
			continue
		}
		dp.Link = wp.Link
		if dp.Author == 0 {
			dp.Author = wp.Author
		}
		if dp.AttachmentURL == "" {
			dp.AttachmentURL = wp.AttachmentURL
		}
	}
	for id := range dump.Posts {
		if wxr.Posts[id] == nil {
			onlyInDump++
		}
	}
	return onlyInWXR, onlyInDump
}
