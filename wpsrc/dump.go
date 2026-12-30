package wpsrc

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mikeschinkel/go-dt"
)

// WordPress table names without their prefix.
const (
	postsTable         = "posts"
	postmetaTable      = "postmeta"
	commentsTable      = "comments"
	termsTable         = "terms"
	termTaxonomyTable  = "term_taxonomy"
	termRelationsTable = "term_relationships"
	optionsTable       = "options"
	usersTable         = "users"
)

var reSubsitePrefix = regexp.MustCompile(`^(.*_)\d+_$`)

var wpTables = []string{
	postsTable, postmetaTable, commentsTable, termsTable,
	termTaxonomyTable, termRelationsTable, optionsTable, usersTable,
}

// defaultColumns is WordPress's column order, for dumps whose INSERTs carry
// no column list and that lack the CREATE TABLE statement.
var defaultColumns = map[string][]string{
	postsTable: {"ID", "post_author", "post_date", "post_date_gmt", "post_content",
		"post_title", "post_excerpt", "post_status", "comment_status", "ping_status",
		"post_password", "post_name", "to_ping", "pinged", "post_modified",
		"post_modified_gmt", "post_content_filtered", "post_parent", "guid",
		"menu_order", "post_type", "post_mime_type", "comment_count"},
	postmetaTable: {"meta_id", "post_id", "meta_key", "meta_value"},
	commentsTable: {"comment_ID", "comment_post_ID", "comment_author",
		"comment_author_email", "comment_author_url", "comment_author_IP",
		"comment_date", "comment_date_gmt", "comment_content", "comment_karma",
		"comment_approved", "comment_agent", "comment_type", "comment_parent", "user_id"},
	termsTable: {"term_id", "name", "slug", "term_group"},
	usersTable: {"ID", "user_login", "user_pass", "user_nicename", "user_email",
		"user_url", "user_registered", "user_activation_key", "user_status", "display_name"},
	termTaxonomyTable:  {"term_taxonomy_id", "term_id", "taxonomy", "description", "parent", "count"},
	termRelationsTable: {"object_id", "term_taxonomy_id", "term_order"},
	optionsTable:       {"option_id", "option_name", "option_value", "autoload"},
}

// usedOptions lists the wp_options rows valjean reads.
var usedOptions = []string{
	SiteURLOption, HomeOption, PermalinkOption, CategoryBaseOption,
	TagBaseOption, UploadPathOption, UploadURLPathOption, PostsPerPageOption,
	BlogNameOption, ShowOnFrontOption, PageOnFrontOption, PageForPostsOption,
	StylesheetOption,
}

// LoadDumpArgs configures LoadDump.
type LoadDumpArgs struct {
	Filepath dt.Filepath
	// TablePrefix such as "wp_"; detected from the dump when empty.
	TablePrefix string
	// ReadBuffer is how many bytes to read at a time: 0 means
	// DefaultReadBuffer, and a negative number the whole file at once.
	ReadBuffer int64
}

// LoadDump reads a site from a mysqldump or phpMyAdmin SQL export, which
// may be gzip-compressed. It reads ReadBuffer bytes at a time and keeps only
// the rows valjean uses.
func LoadDump(args LoadDumpArgs) (site *Site, prefix string, err error) {
	var dump *sqlDump
	var meta *metaRows

	dump, meta, err = readDump(args)
	if err != nil {
		goto end
	}
	prefix = args.TablePrefix
	if prefix == "" {
		prefix, err = detectPrefix(dump)
		if err != nil {
			err = WithErr(err, args.Filepath.ErrKV())
			goto end
		}
	}
	site, err = siteFromDump(dump, prefix, meta)
	if err != nil {
		err = WithErr(err, args.Filepath.ErrKV())
	}
end:
	return site, prefix, err
}

// DumpSite is one WordPress site read from a dump that may hold several.
type DumpSite struct {
	Prefix string
	Site   *Site
}

// LoadDumpSites reads every WordPress site in a dump, such as each site of
// a multisite network, reading the file once. TablePrefix is ignored.
func LoadDumpSites(args LoadDumpArgs) (sites []DumpSite, err error) {
	var dump *sqlDump
	var meta *metaRows
	var site *Site
	var prefixes []string

	args.TablePrefix = ""
	dump, meta, err = readDump(args)
	if err != nil {
		goto end
	}
	prefixes = prefixCandidates(dump)
	if len(prefixes) == 0 {
		err = NewErr(ErrNoTablePrefix, args.Filepath.ErrKV())
		goto end
	}
	for _, prefix := range prefixes {
		site, err = siteFromDump(dump, prefix, meta)
		if err != nil {
			err = WithErr(err, "prefix", prefix, args.Filepath.ErrKV())
			goto end
		}
		sites = append(sites, DumpSite{Prefix: prefix, Site: site})
	}
end:
	return sites, err
}

// readDump parses a dump, keeping the tables of args.TablePrefix, or of
// every prefix when it is empty.
func readDump(args LoadDumpArgs) (dump *sqlDump, meta *metaRows, err error) {
	var f *os.File
	var r io.Reader
	var info os.FileInfo
	var chunk int64

	f, err = args.Filepath.Open()
	if err != nil {
		err = NewErr(ErrReadingDump, args.Filepath.ErrKV(), err)
		goto end
	}
	defer closeDump(f, args.Filepath, &err)
	r, err = dumpReader(f)
	if err != nil {
		err = NewErr(ErrReadingDump, args.Filepath.ErrKV(), err)
		goto end
	}
	chunk = args.ReadBuffer
	if chunk < 0 {
		info, err = f.Stat()
		if err != nil {
			err = NewErr(ErrReadingDump, args.Filepath.ErrKV(), err)
			goto end
		}
		chunk = info.Size() + 1
	}
	meta = newMetaRows()
	dump, err = parseSQLDumpFrom(sqlDumpArgs{
		Reader: r,
		Chunk:  int(chunk),
		Want:   wantTables(args.TablePrefix),
		Keep:   meta.keep,
	})
	if err != nil {
		err = WithErr(err, args.Filepath.ErrKV())
	}
end:
	return dump, meta, err
}

// metaRow is one postmeta row, stored compactly: a postmeta table can hold
// millions of rows (WooCommerce keeps orders' details there).
type metaRow struct {
	post  int
	key   string
	value string
}

// metaRows collects postmeta rows as the dump is read, sharing each meta
// key's string among its rows.
type metaRows struct {
	rows map[string][]metaRow
	keys map[string]string
}

func newMetaRows() *metaRows {
	return &metaRows{rows: map[string][]metaRow{}, keys: map[string]string{}}
}

// keep is the parser's row filter: postmeta rows go to m, revisions are
// dropped, and every other row stays in its table.
func (m *metaRows) keep(t *sqlTable, row []sqlValue) (keep bool) {
	var post, key, value int
	var k string
	var ok bool

	keep = true
	switch {
	case strings.HasSuffix(t.Name, postmetaTable):
		keep = false
		post = columnIndex(t, postmetaTable, "post_id")
		key = columnIndex(t, postmetaTable, "meta_key")
		value = columnIndex(t, postmetaTable, "meta_value")
		if post < 0 || key < 0 || value < 0 || max(post, key, value) >= len(row) {
			goto end
		}
		k, ok = m.keys[row[key].Text]
		if !ok {
			k = row[key].Text
			m.keys[k] = k
		}
		m.rows[t.Name] = append(m.rows[t.Name], metaRow{post: atoi(row[post].Text), key: k, value: row[value].Text})
	default:
		keep = keepRow(t, row)
	}
end:
	return keep
}

// wantTables keeps the given prefix's WordPress tables, and for a multisite
// subsite the network's users table. With no prefix it keeps every table
// that looks like WordPress's, and the prefix is detected afterwards.
func wantTables(prefix string) func(string) bool {
	var names map[string]bool
	var m []string

	if prefix == "" {
		return isWPTable
	}
	names = map[string]bool{}
	for _, t := range wpTables {
		names[prefix+t] = true
	}
	m = reSubsitePrefix.FindStringSubmatch(prefix)
	if m != nil {
		names[m[1]+usersTable] = true
	}
	return func(name string) bool { return names[name] }
}

// keepRow drops post revisions as they are read: they repeat whole posts
// and valjean never uses them.
func keepRow(t *sqlTable, row []sqlValue) (keep bool) {
	var i int

	keep = true
	if !strings.HasSuffix(t.Name, postsTable) {
		goto end
	}
	i = columnIndex(t, postsTable, "post_type")
	if i >= 0 && i < len(row) && row[i].Text == "revision" {
		keep = false
	}
end:
	return keep
}

// columnIndex is a column's position, from the dump or WordPress's default
// order, or -1.
func columnIndex(t *sqlTable, table, column string) (i int) {
	var cols []string

	cols = t.Columns
	if len(cols) == 0 {
		cols = defaultColumns[table]
	}
	i = slices.Index(cols, column)
	return i
}

func isWPTable(name string) (ok bool) {
	for _, t := range wpTables {
		if strings.HasSuffix(name, t) {
			ok = true
			break
		}
	}
	return ok
}

// detectPrefix finds the prefix P for which both Pposts and Poptions exist.
func detectPrefix(dump *sqlDump) (prefix string, err error) {
	var candidates []string

	candidates = prefixCandidates(dump)
	switch len(candidates) {
	case 0:
		err = NewErr(ErrNoTablePrefix)
	case 1:
		prefix = candidates[0]
	default:
		err = NewErr(ErrManyTablePrefixes, "prefixes", strings.Join(candidates, ", "))
	}
	return prefix, err
}

// prefixCandidates are the prefixes that have both a posts and an options
// table, sorted.
func prefixCandidates(dump *sqlDump) (candidates []string) {
	var p string

	for _, name := range dump.created {
		if !strings.HasSuffix(name, postsTable) {
			continue
		}
		p = strings.TrimSuffix(name, postsTable)
		if !containsString(dump.created, p+optionsTable) {
			continue
		}
		candidates = append(candidates, p)
	}
	sort.Strings(candidates)
	return candidates
}

// siteFromDump builds a Site from the dump's tables with the given prefix.
func siteFromDump(dump *sqlDump, prefix string, meta *metaRows) (site *Site, err error) {
	var t *sqlTable

	site = NewSite()
	t, err = dumpTable(dump, prefix, postsTable)
	if err != nil {
		goto end
	}
	for i := range t.Rows {
		addDumpPost(site, t.Row(i))
	}
	t, err = dumpTable(dump, prefix, optionsTable)
	if err != nil {
		goto end
	}
	addDumpOptions(site, t)
	addDumpMeta(site, meta.rows[prefix+postmetaTable])
	addDumpComments(site, dump.tables[prefix+commentsTable])
	addDumpTerms(site, dump, prefix)
	addDumpAuthors(site, usersTableOf(dump, prefix))
end:
	return site, err
}

// dumpTable returns a required table, filling in WordPress's default column
// order when the dump gave none.
func dumpTable(dump *sqlDump, prefix, name string) (t *sqlTable, err error) {
	t = dump.tables[prefix+name]
	if t == nil {
		err = NewErr(ErrTableNotInDump, "table", prefix+name)
		goto end
	}
	fillColumns(t, name)
end:
	return t, err
}

func fillColumns(t *sqlTable, name string) {
	if t == nil || len(t.Columns) > 0 {
		return
	}
	t.Columns = defaultColumns[name]
}

func addDumpPost(site *Site, row map[string]string) {
	var id int

	id = atoi(row["ID"])
	if id == 0 {
		return
	}
	site.Posts[id] = &Post{
		ID:        id,
		Type:      row["post_type"],
		Status:    row["post_status"],
		Title:     row["post_title"],
		Content:   row["post_content"],
		Excerpt:   row["post_excerpt"],
		Name:      row["post_name"],
		Date:      row["post_date"],
		DateGMT:   row["post_date_gmt"],
		Modified:  row["post_modified_gmt"],
		Parent:    atoi(row["post_parent"]),
		MenuOrder: atoi(row["menu_order"]),
		Author:    atoi(row["post_author"]),
		GUID:      row["guid"],
		Meta:      map[string][]string{},
	}
}

func addDumpOptions(site *Site, t *sqlTable) {
	var row map[string]string

	for i := range t.Rows {
		row = t.Row(i)
		if !containsString(usedOptions, row["option_name"]) && !strings.HasPrefix(row["option_name"], themeModsPrefix) {
			continue
		}
		site.Options[row["option_name"]] = row["option_value"]
	}
}

func addDumpMeta(site *Site, rows []metaRow) {
	var post *Post

	for _, r := range rows {
		post = site.Posts[r.post]
		if post == nil {
			continue
		}
		post.Meta[r.key] = append(post.Meta[r.key], r.value)
	}
}

func addDumpComments(site *Site, t *sqlTable) {
	var row map[string]string
	var post *Post

	if t == nil {
		return
	}
	fillColumns(t, commentsTable)
	for i := range t.Rows {
		row = t.Row(i)
		post = site.Posts[atoi(row["comment_post_ID"])]
		if post == nil {
			continue
		}
		post.Comments = append(post.Comments, &Comment{
			ID:        atoi(row["comment_ID"]),
			Parent:    atoi(row["comment_parent"]),
			Author:    row["comment_author"],
			AuthorURL: row["comment_author_url"],
			DateGMT:   row["comment_date_gmt"],
			Content:   row["comment_content"],
			Approved:  row["comment_approved"],
			Type:      commentType(row["comment_type"]),
		})
	}
}

// commentType normalizes WordPress's pre-5.5 empty comment_type.
func commentType(t string) string {
	if t == "" {
		return "comment"
	}
	return t
}

type dumpTerm struct {
	slug string
	name string
}

type dumpTaxonomy struct {
	termID   int
	taxonomy string
}

func addDumpTerms(site *Site, dump *sqlDump, prefix string) {
	var terms map[int]dumpTerm
	var taxonomies map[int]dumpTaxonomy
	var t *sqlTable
	var row map[string]string
	var post *Post
	var tax dumpTaxonomy
	var term dumpTerm
	var ok bool

	terms = map[int]dumpTerm{}
	taxonomies = map[int]dumpTaxonomy{}
	t = dump.tables[prefix+termsTable]
	if t == nil {
		goto end
	}
	fillColumns(t, termsTable)
	for i := range t.Rows {
		row = t.Row(i)
		terms[atoi(row["term_id"])] = dumpTerm{slug: row["slug"], name: row["name"]}
	}
	t = dump.tables[prefix+termTaxonomyTable]
	if t == nil {
		goto end
	}
	fillColumns(t, termTaxonomyTable)
	for i := range t.Rows {
		row = t.Row(i)
		tax = dumpTaxonomy{termID: atoi(row["term_id"]), taxonomy: row["taxonomy"]}
		taxonomies[atoi(row["term_taxonomy_id"])] = tax
		term = terms[tax.termID]
		if term.slug == "" {
			// A taxonomy row whose term was deleted.
			continue
		}
		site.AddTermName(tax.taxonomy, term.slug, term.name)
		site.AddTermSlug(tax.taxonomy, tax.termID, term.slug)
	}
	t = dump.tables[prefix+termRelationsTable]
	if t == nil {
		goto end
	}
	fillColumns(t, termRelationsTable)
	for i := range t.Rows {
		row = t.Row(i)
		post = site.Posts[atoi(row["object_id"])]
		if post == nil {
			continue
		}
		tax, ok = taxonomies[atoi(row["term_taxonomy_id"])]
		if !ok {
			continue
		}
		term = terms[tax.termID]
		if term.slug == "" {
			// A relationship to a deleted term, which WordPress ignores.
			continue
		}
		post.Terms = append(post.Terms, TermRef{Taxonomy: tax.taxonomy, Slug: term.slug, Name: term.name})
	}
end:
	return
}

// atoi parses a numeric column, treating anything unparsable as 0.
func atoi(s string) (n int) {
	var err error

	n, err = strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		n = 0
	}
	return n
}

// usersTableOf finds the users table: a multisite subsite's prefix, such as
// wp_2_, shares the network's wp_users.
func usersTableOf(dump *sqlDump, prefix string) (t *sqlTable) {
	var m []string

	t = dump.tables[prefix+usersTable]
	if t != nil {
		goto end
	}
	m = reSubsitePrefix.FindStringSubmatch(prefix)
	if m == nil {
		goto end
	}
	t = dump.tables[m[1]+usersTable]
end:
	return t
}

// addDumpAuthors records each user's URL slug and display name. Nothing else from wp_users is
// kept: it holds e-mail addresses and password hashes.
func addDumpAuthors(site *Site, t *sqlTable) {
	var row map[string]string
	var id int

	if t == nil {
		return
	}
	fillColumns(t, usersTable)
	for i := range t.Rows {
		row = t.Row(i)
		id = atoi(row["ID"])
		if id == 0 || row["user_nicename"] == "" {
			continue
		}
		site.Authors[id] = row["user_nicename"]
		if row["display_name"] != "" {
			site.AuthorNames[id] = row["display_name"]
		}
	}
}

// gzipMagic starts every gzip file.
var gzipMagic = []byte{0x1f, 0x8b}

// dumpReader reads f, decompressing it when it is gzip, whatever its name.
func dumpReader(f io.Reader) (r io.Reader, err error) {
	var br *bufio.Reader
	var head []byte

	br = bufio.NewReader(f)
	r = br
	head, err = br.Peek(len(gzipMagic))
	if err != nil {
		// A file shorter than the magic number is not gzip.
		err = nil
		goto end
	}
	if !bytes.Equal(head, gzipMagic) {
		goto end
	}
	r, err = gzip.NewReader(br)
end:
	return r, err
}

// closeDump closes a dump file, reporting a failure only when nothing else
// went wrong first.
func closeDump(f *os.File, fp dt.Filepath, err *error) {
	var cerr error

	cerr = f.Close()
	if cerr != nil && *err == nil {
		*err = NewErr(ErrReadingDump, fp.ErrKV(), cerr)
	}
}
