package sitespec

import (
	"bytes"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/mikeschinkel/go-dt"
)

// DefaultPostTypes are converted when a site file names none.
var DefaultPostTypes = []string{"post", "page"}

var keyRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var taxonomyRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// fieldRE is a front matter field name a meta key may be copied to.
var fieldRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// Load reads, defaults and validates one site file.
func Load(fp dt.Filepath) (spec *Spec, err error) {
	var data []byte

	// Paths in the file are relative to it, so remember where it is.
	fp, err = fp.Abs()
	if err != nil {
		err = NewErr(ErrReadingSiteFile, fp.ErrKV(), err)
		goto end
	}
	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingSiteFile, fp.ErrKV(), err)
		goto end
	}
	spec, err = Parse(data, fp)
end:
	return spec, err
}

// Parse decodes, defaults and validates the text of a site file read from
// fp, an absolute path.
func Parse(data []byte, fp dt.Filepath) (spec *Spec, err error) {
	var dec *yaml.Decoder

	spec = &Spec{}
	dec = yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err = dec.Decode(spec)
	if err != nil {
		err = NewErr(ErrParsingSiteFile, fp.ErrKV(), err)
		goto end
	}
	spec.Filepath = fp
	spec.applyDefaults()
	err = spec.Validate()
	if err != nil {
		err = WithErr(err, fp.ErrKV())
	}
end:
	return spec, err
}

// LoadAll loads several site files and checks their keys are unique.
func LoadAll(fps []dt.Filepath) (specs []*Spec, err error) {
	var spec *Spec
	var errs []error
	var seen map[string]dt.Filepath
	var prev dt.Filepath
	var dup bool

	seen = map[string]dt.Filepath{}
	for _, fp := range fps {
		spec, err = Load(fp)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		prev, dup = seen[spec.Key]
		if dup {
			errs = append(errs, NewErr(ErrDuplicateKey, "key", spec.Key, "first", string(prev), fp.ErrKV()))
			continue
		}
		seen[spec.Key] = fp
		specs = append(specs, spec)
	}
	err = CombineErrs(errs)
	return specs, err
}

func (s *Spec) applyDefaults() {
	if len(s.PostTypes) == 0 {
		s.PostTypes = append([]string(nil), DefaultPostTypes...)
	}
	for i, d := range s.Domains {
		s.Domains[i] = strings.ToLower(strings.TrimSpace(d))
	}
	for _, it := range s.Items {
		it.Path = normalizePath(it.Path)
	}
}

// Validate reports every problem in the site file at once.
func (s *Spec) Validate() (err error) {
	var errs []error

	if !keyRE.MatchString(s.Key) {
		errs = append(errs, NewErr(ErrInvalidKey, "key", s.Key))
	}
	if len(s.Domains) == 0 {
		errs = append(errs, NewErr(ErrNoDomains))
	}
	if s.Sources.WXR == "" && s.Sources.Dump == "" {
		errs = append(errs, NewErr(ErrNoSources))
	}
	for name, tax := range s.Taxonomies {
		errs = append(errs, validateTaxonomy(name, tax)...)
	}
	for name := range s.AddTerms {
		if !taxonomyRE.MatchString(name) {
			errs = append(errs, NewErr(ErrInvalidTaxonomy, "add_terms", name))
		}
	}
	for key, field := range s.Meta {
		if field != "" && !fieldRE.MatchString(field) {
			errs = append(errs, NewErr(ErrInvalidMetaField, "meta", key, "field", field))
		}
	}
	for _, it := range s.Items {
		errs = append(errs, validateItem(it)...)
	}
	for _, r := range s.Redirects.Rules {
		errs = append(errs, validateRule(r)...)
	}
	for _, f := range s.Redirects.Files {
		if f.Path == "" {
			errs = append(errs, NewErr(ErrInvalidRedirectFile))
		}
	}
	errs = append(errs, validateListSettings(&s.Redirects)...)
	err = CombineErrs(errs)
	return err
}

func validateTaxonomy(name string, tax *Taxonomy) (errs []error) {
	if tax == nil {
		goto end
	}
	if tax.Hugo != "" && !taxonomyRE.MatchString(tax.Hugo) {
		errs = append(errs, NewErr(ErrInvalidTaxonomy, "taxonomy", name, "hugo", tax.Hugo))
	}
	for old, targets := range tax.Terms {
		for _, target := range targets {
			if strings.Count(target, ":") > 1 || strings.HasSuffix(target, ":") || strings.HasPrefix(target, ":") {
				errs = append(errs, NewErr(ErrInvalidTermTarget, "taxonomy", name, "term", old, "target", target))
			}
		}
	}
end:
	return errs
}

func validateItem(it *Item) (errs []error) {
	switch it.Action {
	case ImportAction, SkipAction, DraftAction:
	case RedirectAction:
		if it.To == "" {
			errs = append(errs, NewErr(ErrRedirectNeedsTo, "path", it.Path))
		}
	default:
		errs = append(errs, NewErr(ErrInvalidAction, "path", it.Path, "action", it.Action))
	}
	if it.Action == ImportAction && it.URL == "" && len(it.Terms) == 0 && len(it.FrontMatter) == 0 {
		errs = append(errs, NewErr(ErrEmptyItem, "path", it.Path))
	}
	if it.Path == "" && it.ID == 0 {
		errs = append(errs, NewErr(ErrItemNeedsPath))
	}
	return errs
}

func validateRule(r Rule) (errs []error) {
	var err error

	if r.From == "" || r.To == "" {
		errs = append(errs, NewErr(ErrInvalidRule, "from", r.From, "to", r.To))
		goto end
	}
	_, err = regexp.Compile(r.From)
	if err != nil {
		errs = append(errs, NewErr(ErrInvalidRule, "from", r.From, err))
	}
end:
	return errs
}

// validateListSettings checks what `valjean redirects build` reads.
func validateListSettings(rd *Redirects) (errs []error) {
	var err error

	for _, f := range rd.OldURLs {
		if f.Path == "" {
			errs = append(errs, NewErr(ErrInvalidURLFile))
		}
	}
	for _, pattern := range rd.Skip {
		if pattern == "" {
			errs = append(errs, NewErr(ErrInvalidSkip, "reason", "an empty pattern would skip every path"))
			continue
		}
		_, err = regexp.Compile(pattern)
		if err != nil {
			errs = append(errs, NewErr(ErrInvalidSkip, "skip", pattern, err))
		}
	}
	for tax, path := range rd.TermPages {
		if !taxonomyRE.MatchString(tax) || !strings.HasPrefix(path, "/") {
			errs = append(errs, NewErr(ErrInvalidTermPages, "taxonomy", tax, "path", path))
		}
	}
	return errs
}

// normalizePath gives a WordPress path a leading and trailing slash, keeping
// a file-like last segment such as /feed.xml as is.
func normalizePath(p string) (out string) {
	out = strings.TrimSpace(p)
	if out == "" {
		goto end
	}
	if !strings.HasPrefix(out, "/") {
		out = "/" + out
	}
	if strings.Contains(out[strings.LastIndex(out, "/"):], ".") {
		goto end
	}
	if !strings.HasSuffix(out, "/") {
		out += "/"
	}
end:
	return out
}
