// Package sitespec defines the site file: the YAML file a user keeps for
// each WordPress site they convert, naming its sources and every choice that
// differs from valjean's defaults.
package sitespec

import (
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/mikeschinkel/go-dt"
	"github.com/newclarity/valjean/services"
	"github.com/newclarity/valjean/services/dns"
)

// Item actions.
const (
	// ImportAction converts the item normally; it is the default.
	ImportAction = ""
	// SkipAction leaves the item out.
	SkipAction = "skip"
	// DraftAction converts the item with draft: true.
	DraftAction = "draft"
	// RedirectAction leaves the item out and redirects its URL to To.
	RedirectAction = "redirect"
)

// Spec is one site file.
type Spec struct {
	// Filepath is where the spec was loaded from; relative paths in it are
	// relative to its directory.
	Filepath dt.Filepath `yaml:"-"`

	// Key is a short name for the site, such as "blog". It appears in each
	// converted page's wp_site front matter and in redirects.json.
	Key string `yaml:"key"`
	// Domains lists every host name the site was served from. The first is
	// where missing media is downloaded from. Links to any of them become
	// site-relative.
	Domains []string `yaml:"domains"`
	// Sources names the files to read. Only converting a site needs them.
	Sources Sources `yaml:"sources,omitempty"`
	// PostTypes lists the WordPress post types to convert; default post and page.
	PostTypes []string `yaml:"post_types,omitempty"`
	// Taxonomies maps WordPress taxonomy names (category, post_tag, ...) to
	// how their terms become Hugo terms.
	Taxonomies map[string]*Taxonomy `yaml:"taxonomies,omitempty"`
	// Menus names the Hugo menu each WordPress menu becomes, by the menu's
	// WordPress slug. An empty list drops the menu. Valjean names an unlisted
	// one itself.
	Menus map[string]Targets `yaml:"menus,omitempty"`
	// Forms holds the settings of the site's contact forms.
	Forms Forms `yaml:"forms,omitempty"`
	// AddTerms adds terms to every item from this site: Hugo taxonomy →
	// term slugs. Useful when merging sites.
	AddTerms map[string][]string `yaml:"add_terms,omitempty"`
	// Authors maps an author's WordPress nicename (the slug in /author/x/) to
	// the name written in author:. Naming any turns author: on even for a
	// site with one author.
	Authors map[string]string `yaml:"authors,omitempty"`
	// Meta copies postmeta keys into front matter: meta key → front matter
	// field, or "" to use the key itself. Only plain values are copied; a
	// serialized PHP value is reported instead.
	Meta map[string]string `yaml:"meta,omitempty"`
	// Slugs holds slug repairs.
	Slugs Slugs `yaml:"slugs,omitempty"`
	// Items holds exceptions for single posts or pages.
	Items []*Item `yaml:"items,omitempty"`
	// Redirects adds redirects from outside WordPress.
	Redirects Redirects `yaml:"redirects,omitempty"`
	// DNS describes the DNS of each domain, by domain, for `valjean dns` and
	// `valjean services`.
	DNS map[string]*dns.Section `yaml:"dns,omitempty"`
	// Services says how to set up what is in front of the site, for
	// `valjean services`.
	Services *services.Config `yaml:"services,omitempty"`
}

// Sources names a site's input files. At least one of WXR or Dump is required.
type Sources struct {
	// WXR is a WordPress export file (Tools → Export → All content).
	WXR string `yaml:"wxr,omitempty"`
	// Dump is a mysqldump or phpMyAdmin SQL export of the site's database.
	// When both are given, the dump is the source of truth.
	Dump string `yaml:"dump,omitempty"`
	// TablePrefix such as "wp_"; detected from the dump when empty.
	TablePrefix string `yaml:"table_prefix,omitempty"`
	// Docroot is a copy of the site's web root, where media files are found
	// by their URL path. Files not found are downloaded from the live site.
	Docroot string `yaml:"docroot,omitempty"`
	// UploadsURLPath overrides the URL path uploads are served from.
	UploadsURLPath string `yaml:"uploads_url_path,omitempty"`
}

// Taxonomy says what one WordPress taxonomy becomes.
type Taxonomy struct {
	// Hugo is the Hugo taxonomy its terms go to. Defaults: category →
	// categories, post_tag → tags, anything else → its own name.
	Hugo string `yaml:"hugo,omitempty"`
	// Skip leaves the whole taxonomy out.
	Skip bool `yaml:"skip,omitempty"`
	// Terms maps an old term slug to its new terms. A target is a slug in
	// the Hugo taxonomy above, or "taxonomy:slug" for another one. An empty
	// list drops the term. Unlisted terms keep their slug.
	Terms map[string]Targets `yaml:"terms,omitempty"`
	// Names gives display names to new or renamed terms, by slug.
	Names map[string]string `yaml:"names,omitempty"`
}

// Targets is a list of term targets; YAML accepts one string or a list.
type Targets []string

// UnmarshalYAML accepts a scalar, a sequence, or null.
func (t *Targets) UnmarshalYAML(node *yaml.Node) (err error) {
	var list []string

	switch node.Kind {
	case yaml.ScalarNode:
		if node.Tag == "!!null" || node.Value == "" {
			*t = Targets{}
			goto end
		}
		*t = Targets{node.Value}
	default:
		err = node.Decode(&list)
		if err != nil {
			goto end
		}
		*t = list
	}
end:
	return err
}

// Forms says who gets the messages of the site's contact forms.
type Forms struct {
	// Key is the key that Web3Forms gave you. It e-mails every form's messages
	// to the address you got it for. Without a key, Hugo leaves the forms out.
	Key string `yaml:"key,omitempty"`
	// Each holds settings for single forms, by the name `valjean check` shows.
	// An empty list drops the form.
	Each map[string]*FormSetting `yaml:"each,omitempty"`
}

// KeyFor is a form's own key, or the one for every form.
func (f *Forms) KeyFor(name string) (key string) {
	key = f.Each[name].OwnKey()
	if key == "" {
		key = f.Key
	}
	return key
}

// FormSetting is what the site file says about one form. YAML accepts an empty
// list in its place, to drop the form.
type FormSetting struct {
	// Key is the key for a form that goes to another address.
	Key string `yaml:"key,omitempty"`

	dropped bool
}

// OwnKey is the form's own key, or "".
func (s *FormSetting) OwnKey() (key string) {
	if s != nil {
		key = s.Key
	}
	return key
}

// Dropped reports whether the site file leaves the form out.
func (s *FormSetting) Dropped() bool {
	return s != nil && s.dropped
}

// DropForm is the setting that leaves a form out.
func DropForm() *FormSetting {
	return &FormSetting{dropped: true}
}

// UnmarshalYAML accepts a form's settings or an empty list.
func (s *FormSetting) UnmarshalYAML(node *yaml.Node) (err error) {
	var set struct {
		Key string `yaml:"key"`
	}

	if node.Kind == yaml.SequenceNode && len(node.Content) == 0 {
		s.dropped = true
		goto end
	}
	if node.Kind != yaml.MappingNode {
		err = NewErr(ErrInvalidForm, "line", node.Line)
		goto end
	}
	// Decode wouldn't tell of a misspelled setting here.
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value != "key" {
			err = NewErr(ErrInvalidForm, "line", node.Content[i].Line, "setting", node.Content[i].Value)
			goto end
		}
	}
	err = node.Decode(&set)
	if err != nil {
		goto end
	}
	s.Key = set.Key
end:
	return err
}

// Slugs holds slug repairs.
type Slugs struct {
	// Redash rebuilds dashed slugs for posts whose slug is their title
	// squeezed together without dashes, as some old blog imports left them.
	// The old URL keeps working as an alias.
	Redash bool `yaml:"redash,omitempty"`
}

// Item is an exception for one post or page, found by its WordPress path.
type Item struct {
	// ID is the item's WordPress post ID. It picks the item when two posts
	// had the same URL path; otherwise Path does.
	ID int `yaml:"id,omitempty"`
	// Path is the item's WordPress URL path, such as /2010/hello-world/.
	Path string `yaml:"path,omitempty"`
	// Action is skip, draft, redirect, or empty to import normally.
	Action string `yaml:"action,omitempty"`
	// To is where a redirect action sends the old URL.
	To string `yaml:"to,omitempty"`
	// URL gives the item a new URL path; the old one becomes an alias.
	URL string `yaml:"url,omitempty"`
	// Terms edits the item's terms, by Hugo taxonomy.
	Terms map[string]*TermEdit `yaml:"terms,omitempty"`
	// FrontMatter adds or replaces front matter fields.
	FrontMatter map[string]any `yaml:"front_matter,omitempty"`
}

// TermEdit changes one item's terms in one Hugo taxonomy.
type TermEdit struct {
	// Set replaces the terms; an empty list removes them all.
	Set *[]string `yaml:"set,omitempty"`
	Add []string  `yaml:"add,omitempty"`
	// Remove takes terms away after Set and Add.
	Remove []string `yaml:"remove,omitempty"`
}

// Redirects adds redirects from outside WordPress.
type Redirects struct {
	// Exact maps an old path to a new path or URL.
	Exact map[string]string `yaml:"exact,omitempty"`
	// Rules are regular expressions tried in order, written to
	// redirects.json only.
	Rules []Rule `yaml:"rules,omitempty"`
	// Files are tab-separated files of old → new paths.
	Files []RedirectFile `yaml:"files,omitempty"`

	// The rest shape the redirect list `valjean redirects build` writes.

	// OldURLs are files of more old URLs, such as paths from access logs.
	OldURLs []URLFile `yaml:"old_urls,omitempty"`
	// Skip lists regular expressions, ignoring case, for old paths that
	// something ahead of the list answers, such as a firewall rule.
	Skip []string `yaml:"skip,omitempty"`
	// TermPages maps a Hugo taxonomy to the path of its terms' permanent
	// pages, for a site that has them: tags → /archive/tags/.
	TermPages map[string]string `yaml:"term_pages,omitempty"`
}

// Rule is one regular-expression redirect.
type Rule struct {
	From string `yaml:"from"`
	To   string `yaml:"to"`
}

// RedirectFile is a TSV file whose header row names its columns.
type RedirectFile struct {
	Path string `yaml:"path"`
	// Old and New name the columns; defaults "old" and "new".
	Old string `yaml:"old,omitempty"`
	New string `yaml:"new,omitempty"`
}

// URLFile is a file of old URLs or paths: one per line, or a TSV file whose
// header row names its columns.
type URLFile struct {
	Path string `yaml:"path"`
	// Column names the TSV column; empty means one URL per line, no header.
	Column string `yaml:"column,omitempty"`
}

// MenuNames splits Menus into the names chosen, by WordPress slug, and the
// menus dropped.
func (s *Spec) MenuNames() (names map[string]string, dropped map[string]bool) {
	names, dropped = map[string]string{}, map[string]bool{}
	for slug, to := range s.Menus {
		if len(to) == 0 {
			dropped[slug] = true
			continue
		}
		names[slug] = to[0]
	}
	return names, dropped
}

// HugoTaxonomy returns the Hugo taxonomy a WordPress taxonomy maps to, or ""
// when it is skipped.
func (s *Spec) HugoTaxonomy(wpTaxonomy string) (name string) {
	var tax *Taxonomy

	tax = s.Taxonomies[wpTaxonomy]
	switch {
	case tax != nil && tax.Skip:
		name = ""
	case tax != nil && tax.Hugo != "":
		name = tax.Hugo
	default:
		name = DefaultHugoTaxonomy(wpTaxonomy)
	}
	return name
}

// DefaultHugoTaxonomy names the Hugo taxonomy a WordPress taxonomy maps to
// when the site file does not say.
func DefaultHugoTaxonomy(wpTaxonomy string) (name string) {
	switch wpTaxonomy {
	case "category":
		name = "categories"
	case "post_tag":
		name = "tags"
	default:
		name = wpTaxonomy
	}
	return name
}

// Item returns the exception for a post, by its ID, else by its WordPress
// path; or nil.
func (s *Spec) Item(id int, wpPath string) (item *Item) {
	wpPath = normalizePath(wpPath)
	for _, it := range s.Items {
		if it.ID != 0 && it.ID == id {
			item = it
			goto end
		}
	}
	for _, it := range s.Items {
		if it.ID == 0 && strings.EqualFold(it.Path, wpPath) {
			item = it
			goto end
		}
	}
end:
	return item
}

// ConvertsType reports whether the site converts a WordPress post type.
func (s *Spec) ConvertsType(postType string) (ok bool) {
	for _, t := range s.PostTypes {
		if t == postType {
			ok = true
			break
		}
	}
	return ok
}

// Path resolves a path from the site file against the file's directory.
func (s *Spec) Path(p string) (fp dt.Filepath, err error) {
	if p == "" {
		goto end
	}
	fp, err = dt.ParseFilepath(p)
	if err != nil {
		goto end
	}
	if strings.HasPrefix(p, "~") {
		// Only a ~ path goes through Expand, which would also resolve a
		// relative path against the working directory, not the site file.
		fp, err = fp.Expand()
		goto end
	}
	if fp.IsAbs() {
		goto end
	}
	fp = dt.FilepathJoin(s.Filepath.Dir(), fp)
end:
	return fp, err
}
