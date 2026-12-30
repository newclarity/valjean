package wpsrc

import (
	"bytes"
	"encoding/xml"
	"regexp"
	"strings"

	"github.com/mikeschinkel/go-dt"
)

// wxrDoc is the part of a WordPress eXtended RSS export valjean reads.
type wxrDoc struct {
	Channel struct {
		Link        string    `xml:"link"`
		BaseSiteURL string    `xml:"http://wordpress.org/export/1.2/ base_site_url"`
		BaseBlogURL string    `xml:"http://wordpress.org/export/1.2/ base_blog_url"`
		Items       []wxrItem `xml:"item"`
		Authors     []struct {
			ID          int    `xml:"author_id"`
			Login       string `xml:"author_login"`
			DisplayName string `xml:"author_display_name"`
		} `xml:"author"`
		Cats []struct {
			ID   int    `xml:"term_id"`
			Slug string `xml:"category_nicename"`
			Name string `xml:"cat_name"`
		} `xml:"category"`
		Tags []struct {
			ID   int    `xml:"term_id"`
			Slug string `xml:"tag_slug"`
			Name string `xml:"tag_name"`
		} `xml:"tag"`
		Terms []struct {
			Taxonomy string `xml:"term_taxonomy"`
			ID       int    `xml:"term_id"`
			Slug     string `xml:"term_slug"`
			Name     string `xml:"term_name"`
		} `xml:"term"`
	} `xml:"channel"`
}

type wxrItem struct {
	Title     string       `xml:"title"`
	Creator   string       `xml:"http://purl.org/dc/elements/1.1/ creator"`
	Link      string       `xml:"link"`
	GUID      string       `xml:"guid"`
	Content   string       `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	Excerpt   string       `xml:"http://wordpress.org/export/1.2/excerpt/ encoded"`
	ID        int          `xml:"post_id"`
	Date      string       `xml:"post_date"`
	DateGMT   string       `xml:"post_date_gmt"`
	Modified  string       `xml:"post_modified_gmt"`
	Name      string       `xml:"post_name"`
	Status    string       `xml:"status"`
	Parent    int          `xml:"post_parent"`
	MenuOrder int          `xml:"menu_order"`
	Type      string       `xml:"post_type"`
	AttURL    string       `xml:"attachment_url"`
	Terms     []wxrTerm    `xml:"category"`
	Meta      []wxrMeta    `xml:"postmeta"`
	Comments  []wxrComment `xml:"comment"`
}

type wxrTerm struct {
	Domain string `xml:"domain,attr"`
	Slug   string `xml:"nicename,attr"`
	Name   string `xml:",chardata"`
}

type wxrMeta struct {
	Key   string `xml:"meta_key"`
	Value string `xml:"meta_value"`
}

type wxrComment struct {
	ID       int    `xml:"comment_id"`
	Author   string `xml:"comment_author"`
	URL      string `xml:"comment_author_url"`
	DateGMT  string `xml:"comment_date_gmt"`
	Content  string `xml:"comment_content"`
	Approved string `xml:"comment_approved"`
	Type     string `xml:"comment_type"`
	Parent   int    `xml:"comment_parent"`
}

// badXMLChars are control characters XML forbids that old exports contain.
var badXMLChars = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f]")

// LoadWXR reads a site from a WordPress WXR export.
func LoadWXR(fp dt.Filepath) (site *Site, err error) {
	var data []byte
	var doc wxrDoc
	var dec *xml.Decoder

	data, err = fp.ReadFile()
	if err != nil {
		err = NewErr(ErrReadingWXR, fp.ErrKV(), err)
		goto end
	}
	data = badXMLChars.ReplaceAll(data, nil)
	dec = xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	err = dec.Decode(&doc)
	if err != nil {
		err = NewErr(ErrDecodingWXR, fp.ErrKV(), err)
		goto end
	}
	site = siteFromWXR(&doc)
end:
	return site, err
}

func siteFromWXR(doc *wxrDoc) (site *Site) {
	site = NewSite()
	setOption(site, HomeOption, firstNonEmpty(doc.Channel.BaseBlogURL, doc.Channel.Link))
	setOption(site, SiteURLOption, doc.Channel.BaseSiteURL)
	for _, c := range doc.Channel.Cats {
		site.AddTermName(CategoryTaxonomy, c.Slug, c.Name)
		site.AddTermSlug(CategoryTaxonomy, c.ID, c.Slug)
	}
	for _, t := range doc.Channel.Tags {
		site.AddTermName(TagTaxonomy, t.Slug, t.Name)
		site.AddTermSlug(TagTaxonomy, t.ID, t.Slug)
	}
	for _, t := range doc.Channel.Terms {
		site.AddTermName(t.Taxonomy, t.Slug, t.Name)
		site.AddTermSlug(t.Taxonomy, t.ID, t.Slug)
	}
	logins := map[string]int{}
	for _, a := range doc.Channel.Authors {
		if a.ID == 0 || a.Login == "" {
			continue
		}
		logins[a.Login] = a.ID
		site.Authors[a.ID] = nicenameOf(a.Login)
		if a.DisplayName != "" {
			site.AuthorNames[a.ID] = a.DisplayName
		}
	}
	for i := range doc.Channel.Items {
		addWXRItem(site, &doc.Channel.Items[i], logins)
	}
	return site
}

// reNotNicename is what WordPress's sanitize_title turns into dashes in a
// login to make its nicename.
var reNotNicename = regexp.MustCompile(`[^a-z0-9_-]+`)

// nicenameOf is the URL slug WordPress makes from a login.
func nicenameOf(login string) string {
	return strings.Trim(reNotNicename.ReplaceAllString(strings.ToLower(login), "-"), "-")
}

func addWXRItem(site *Site, it *wxrItem, logins map[string]int) {
	var post *Post

	if it.ID == 0 {
		return
	}
	post = &Post{
		ID:            it.ID,
		Type:          it.Type,
		Status:        it.Status,
		Title:         it.Title,
		Content:       it.Content,
		Excerpt:       it.Excerpt,
		Name:          it.Name,
		Date:          it.Date,
		DateGMT:       it.DateGMT,
		Modified:      it.Modified,
		Parent:        it.Parent,
		MenuOrder:     it.MenuOrder,
		GUID:          it.GUID,
		AttachmentURL: it.AttURL,
		Link:          it.Link,
		Author:        logins[it.Creator],
		Meta:          map[string][]string{},
	}
	for _, t := range it.Terms {
		post.Terms = append(post.Terms, TermRef{Taxonomy: t.Domain, Slug: t.Slug, Name: t.Name})
		site.AddTermName(t.Domain, t.Slug, t.Name)
	}
	for _, m := range it.Meta {
		post.Meta[m.Key] = append(post.Meta[m.Key], m.Value)
	}
	for _, c := range it.Comments {
		post.Comments = append(post.Comments, &Comment{
			ID:        c.ID,
			Parent:    c.Parent,
			Author:    c.Author,
			AuthorURL: c.URL,
			DateGMT:   c.DateGMT,
			Content:   c.Content,
			Approved:  c.Approved,
			Type:      commentType(c.Type),
		})
	}
	site.Posts[post.ID] = post
}

func setOption(site *Site, name, value string) {
	if value == "" {
		return
	}
	site.Options[name] = value
}

func firstNonEmpty(values ...string) (out string) {
	for _, v := range values {
		if v != "" {
			out = v
			break
		}
	}
	return out
}
