// Package wpsrc reads a WordPress site's content from a WXR export, a
// mysqldump of its database, or both, into one in-memory model.
package wpsrc

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Post types and statuses valjean cares about.
const (
	PostType       = "post"
	PageType       = "page"
	AttachmentType = "attachment"
	PublishStatus  = "publish"
)

// Taxonomy names WordPress uses for its two built-in taxonomies.
const (
	CategoryTaxonomy = "category"
	TagTaxonomy      = "post_tag"
	// MenuTaxonomy is where classic menus are kept, one term each.
	MenuTaxonomy = "nav_menu"
)

// Option names read from wp_options.
const (
	SiteURLOption       = "siteurl"
	HomeOption          = "home"
	PermalinkOption     = "permalink_structure"
	CategoryBaseOption  = "category_base"
	TagBaseOption       = "tag_base"
	UploadPathOption    = "upload_path"
	UploadURLPathOption = "upload_url_path"
	PostsPerPageOption  = "posts_per_page"
	BlogNameOption      = "blogname"
	ShowOnFrontOption   = "show_on_front"
	PageOnFrontOption   = "page_on_front"
	PageForPostsOption  = "page_for_posts"
	StylesheetOption    = "stylesheet"
	AdminEmailOption    = "admin_email"
	// SidebarsOption lists each sidebar's widgets, and WidgetOptionPrefix and
	// a kind of widget make the option that holds their settings.
	SidebarsOption     = "sidebars_widgets"
	WidgetOptionPrefix = "widget_"
	// themeModsPrefix and the active theme's name make the option that holds
	// its settings, among them where its menus go.
	themeModsPrefix         = "theme_mods_"
	defaultUploadsURLPath   = "/wp-content/uploads/"
	defaultCategoryBasePath = "category"
	defaultTagBasePath      = "tag"
)

// Site is everything valjean reads from one WordPress site.
type Site struct {
	// Options holds the wp_options values valjean uses, by option name.
	Options map[string]string
	// Posts holds posts, pages and attachments, by post ID.
	Posts map[int]*Post
	// TermNames maps taxonomy → term slug → display name.
	TermNames map[string]map[string]string
	// TermSlugs maps taxonomy → term ID → term slug.
	TermSlugs map[string]map[int]string
	// Authors maps user ID → user_nicename, the author archive's slug. A
	// WXR export has no nicename, so it is made from the login there.
	Authors map[int]string
	// AuthorNames maps user ID → display name.
	AuthorNames map[int]string

	// rewrites is what Rewrites returned the first time.
	rewrites *Rewrites
}

// NewSite returns an empty Site.
func NewSite() *Site {
	return &Site{
		Options:     map[string]string{},
		Posts:       map[int]*Post{},
		TermNames:   map[string]map[string]string{},
		TermSlugs:   map[string]map[int]string{},
		Authors:     map[int]string{},
		AuthorNames: map[int]string{},
	}
}

// Post is one row of wp_posts with its terms, meta and comments.
type Post struct {
	ID       int
	Type     string
	Status   string
	Title    string
	Content  string
	Excerpt  string
	Name     string // post_name, the slug
	Date     string // post_date, site-local "2006-01-02 15:04:05"
	DateGMT  string
	Modified string // post_modified_gmt
	Parent   int
	// MenuOrder is the "Order" WordPress sorts pages by.
	MenuOrder int
	Author    int // post_author, a user ID; 0 when only the WXR had the post
	GUID      string
	// AttachmentURL is an attachment's file URL, from the WXR export.
	AttachmentURL string
	// Link is the post's permalink as the WXR export recorded it; empty when
	// the post came only from a dump.
	Link     string
	Terms    []TermRef
	Meta     map[string][]string
	Comments []*Comment
}

// TermRef is one term a post is filed under.
type TermRef struct {
	Taxonomy string
	Slug     string
	Name     string
}

// Comment is one row of wp_comments.
type Comment struct {
	ID        int
	Parent    int
	Author    string
	AuthorURL string
	DateGMT   string
	Content   string
	Approved  string
	Type      string
}

// MetaValue returns the post's first value for key, or "".
func (p *Post) MetaValue(key string) (value string) {
	values := p.Meta[key]
	if len(values) == 0 {
		goto end
	}
	value = values[0]
end:
	return value
}

// SortedPosts returns the site's posts ordered by ID.
func (s *Site) SortedPosts() (posts []*Post) {
	posts = make([]*Post, 0, len(s.Posts))
	for _, p := range s.Posts {
		posts = append(posts, p)
	}
	sort.Slice(posts, func(i, j int) bool {
		return posts[i].ID < posts[j].ID
	})
	return posts
}

// AddTermName records a term's display name unless one is already known.
func (s *Site) AddTermName(taxonomy, slug, name string) {
	names := s.TermNames[taxonomy]
	if names == nil {
		names = map[string]string{}
		s.TermNames[taxonomy] = names
	}
	if names[slug] != "" {
		goto end
	}
	names[slug] = name
end:
	return
}

// AddTermSlug records a term's ID unless one is already known.
func (s *Site) AddTermSlug(taxonomy string, id int, slug string) {
	if id == 0 || slug == "" {
		return
	}
	if s.TermSlugs[taxonomy] == nil {
		s.TermSlugs[taxonomy] = map[int]string{}
	}
	if s.TermSlugs[taxonomy][id] == "" {
		s.TermSlugs[taxonomy][id] = slug
	}
}

var (
	// reMenuLocations is the menus setting inside a theme's settings, which
	// PHP serialized; reMenuLocation is one location and its menu's ID.
	reMenuLocations = regexp.MustCompile(`"nav_menu_locations";a:\d+:\{([^{}]*)\}`)
	reMenuLocation  = regexp.MustCompile(`s:\d+:"([^"]*)";(?:i:|s:\d+:")(\d+)`)
)

// themeMods is the active theme's settings. MySQL ignores case when WordPress
// looks up an option, so a theme's folder may be renamed MyTheme to mytheme.
func (s *Site) themeMods() (mods string) {
	var name string
	var ok bool

	name = themeModsPrefix + s.Options[StylesheetOption]
	mods, ok = s.Options[name]
	if ok {
		goto end
	}
	for key, value := range s.Options {
		if strings.EqualFold(key, name) {
			mods = value
			break
		}
	}
end:
	return mods
}

// MenuLocations maps each place the active theme shows a classic menu, such
// as "primary", to the menu's slug. Only a dump records them.
func (s *Site) MenuLocations() (locations map[string]string) {
	var m []string
	var slug string

	locations = map[string]string{}
	m = reMenuLocations.FindStringSubmatch(s.themeMods())
	if m == nil {
		goto end
	}
	for _, loc := range reMenuLocation.FindAllStringSubmatch(m[1], -1) {
		slug = s.TermSlugs[MenuTaxonomy][atoi(loc[2])]
		if slug != "" {
			locations[loc[1]] = slug
		}
	}
end:
	return locations
}

// UploadsURLPath is the URL path WordPress serves uploads from, such as
// "/wp-content/uploads/", always with leading and trailing slashes.
func (s *Site) UploadsURLPath() (urlPath string) {
	urlPath = s.Options[UploadURLPathOption]
	if urlPath != "" {
		urlPath = pathOfURL(urlPath)
		goto end
	}
	urlPath = s.Options[UploadPathOption]
	if urlPath == "" {
		urlPath = defaultUploadsURLPath
		goto end
	}
	urlPath = pathOfURL(urlPath)
end:
	return ensureSlashes(urlPath)
}

// defaultPostsPerPage is WordPress's own default.
const defaultPostsPerPage = 10

// PostsPerPage is how many posts each archive page listed. A WXR export does
// not record it, so without a dump it is WordPress's default.
func (s *Site) PostsPerPage() (n int) {
	var err error

	n, err = strconv.Atoi(s.Options[PostsPerPageOption])
	if err != nil || n < 1 {
		n = defaultPostsPerPage
	}
	return n
}

// FrontPageID is the page WordPress showed at the site's root, or 0 when it
// showed the latest posts there, or the sources don't say.
func (s *Site) FrontPageID() int {
	return s.readingPage(PageOnFrontOption)
}

// PostsPageID is the page whose URL listed the latest posts, or 0.
func (s *Site) PostsPageID() int {
	return s.readingPage(PageForPostsOption)
}

// readingPage is a page ID from Settings → Reading. WordPress keeps the IDs
// after the front page is switched back to the latest posts, so they count
// only while it is a page.
func (s *Site) readingPage(option string) (id int) {
	if s.Options[ShowOnFrontOption] == "page" {
		id = atoi(s.Options[option])
	}
	return id
}

// CategoryBase is the first URL segment of category archives.
func (s *Site) CategoryBase() string {
	return baseOrDefault(s.Options[CategoryBaseOption], defaultCategoryBasePath)
}

// TagBase is the first URL segment of tag archives.
func (s *Site) TagBase() string {
	return baseOrDefault(s.Options[TagBaseOption], defaultTagBasePath)
}
