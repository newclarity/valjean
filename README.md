# Valjean: WordPress to Hugo

Convert one or more WordPress sites into a [Hugo](https://gohugo.io/) site, keeping every old URL working.

Valjean reads a WordPress **WXR export** (Tools → Export), a **mysqldump** of the WordPress database, or both. It needs no MySQL server and no PHP. It writes Hugo page bundles with front matter, comments, term pages, media files and redirects. Each site's choices live in a YAML *site file* that you edit and keep in your project.

- **Old URLs keep working.** Each page keeps its WordPress URL. Old slugs, attachment pages, category and tag archives, and redirects you supply all become Hugo aliases or entries in `static/redirects.json`. Valjean can also write `_redirects` (Netlify, Cloudflare Pages), `.htaccess` (Apache) and nginx files.
- **Content converts to Markdown.** Classic-editor and Gutenberg posts, captions, code blocks from the common highlighters, footnotes, embeds and in-page anchors all convert, and editor leftovers are cleaned up. See [Content](#content).
- **Links between your posts are rewritten.** A link to any of your domains becomes site-relative. A link to a post that moved points at its new URL, and an old `/?p=123` link at the post itself. When WordPress was in a subfolder, such as `example.com/blog`, links within it lose the folder, and links to the rest of `example.com` stay full URLs. In a dump from a development copy, such as `localhost:8080/mysite`, a link such as `/about/` is taken to be the site's own.
- **Media is copied.** Files come from a copy of the old web root if you have one. Otherwise Valjean downloads them from the live site, one at a time with a pause between requests, and reports anything it could not find. A missing resized copy such as `photo-300x200.jpg` is replaced by its original (`photo.jpg`, then `photo-scaled.jpg`), and the links follow. Jetpack Photon URLs (`i0.wp.com/yoursite/...`) and resizing queries such as `?resize=` on media links are turned back into plain links to the file.
- **Extensions add what Valjean lacks.** An extension converts a WordPress plugin's shortcodes, or adds commands. See [Extensions](#extensions).
- **DNS and redirects at Cloudflare.** Valjean can move your domain's DNS to Cloudflare without losing a record, and set up real 301 redirects there. See [Cloudflare](#cloudflare).
- **Several sites can merge into one.** Give `convert` several site files. Path collisions between sites are reported before anything is written.

## Install

Download the program for your computer; it's a single file with nothing else to install. Run the one command that matches yours:

**Mac with Apple silicon (M1 or later)**

```bash
curl -fsSL https://github.com/newclarity/valjean/releases/latest/download/valjean_darwin_arm64.tar.gz | tar -xz valjean
```

**Mac with an Intel chip**

```bash
curl -fsSL https://github.com/newclarity/valjean/releases/latest/download/valjean_darwin_amd64.tar.gz | tar -xz valjean
```

**Linux on x86-64**

```bash
curl -fsSL https://github.com/newclarity/valjean/releases/latest/download/valjean_linux_amd64.tar.gz | tar -xz valjean
```

**Linux on ARM64**

```bash
curl -fsSL https://github.com/newclarity/valjean/releases/latest/download/valjean_linux_arm64.tar.gz | tar -xz valjean
```

That leaves `valjean` in the current folder. Move it to a folder on your `PATH`:

```bash
sudo mkdir -p /usr/local/bin && sudo mv valjean /usr/local/bin/
```

**Windows:** download [valjean_windows_amd64.zip](https://github.com/newclarity/valjean/releases/latest/download/valjean_windows_amd64.zip), unzip it, and put `valjean.exe` in a folder on your `PATH`.

To check which version you have:

```bash
valjean version
```

On a Mac, use the command above instead of downloading in a browser: the program isn't signed with an Apple certificate, so macOS blocks browser downloads of it. Every release also has a `checksums.txt` with the SHA-256 of each file.

## Quick start

Run these from the root of your Hugo site. The file names below are examples; use your own.

**1. Draft a site file** from your export and/or dump. `init` reads them and writes `<domain>.yaml`, listing every category and tag, ready to edit:

```bash
valjean init example.WordPress.2026-12-16.xml example-db.sql
```

**2. Edit the site file** (see [Site file](#site-file)), then **check** it. `check` reads everything, plans the conversion and reports counts, problems, media and renamed slugs. It writes nothing:

```bash
valjean check example.com.yaml
```

**3. Convert:**

```bash
valjean convert example.com.yaml
```

`convert` refuses to write into content directories that already hold pages, so it never overwrites your edits by accident. Add `--force` when you really mean to convert again.

### Why a database dump?

WXR exports are often incomplete. On real sites they can miss posts, attachments and metadata. A mysqldump (or phpMyAdmin SQL export) is the whole database. Give both when you can: the dump is the source of truth, and the WXR fills in anything the dump lacks. A dump may be compressed as `.gz`, `.zip` or `.tar.gz`, as long as an archive holds one `.sql` file. When one dump holds several WordPress sites, such as a multisite network or two installs sharing a database, `init` writes a site file for each, named after its domain, and prints the `convert` command for each. To merge some of them into one Hugo site, list their site files in one `convert`.

## Content

- **Markdown with some HTML.** Posts from the classic editor and from Gutenberg become Markdown. Tables, iframes, aligned images and captions stay as HTML (see [Hugo settings](#hugo-settings-the-output-needs)). WordPress's automatic paragraphs are applied to classic posts.
- **Captions.** `[caption]`, its older name `[wp_caption]` and Gutenberg's captioned image blocks come out the same way.
- **Galleries, audio, video and playlists.** Valjean converts WordPress's own `[gallery]`, `[audio]`, `[video]` and `[playlist]` shortcodes to plain HTML that needs no JavaScript. As in WordPress, a shortcode that names no files shows the ones attached to its post. `[video]` with a YouTube or Vimeo URL becomes Hugo's shortcode for it. See [Theme notes](#theme-notes) for the gallery's CSS.
- **Code blocks** become fenced blocks with their language, whichever highlighter wrote them: `<pre lang="x">`, `[code]` and `[sourcecode]`, Prism and highlight.js (`language-x`, `lang-x`), SyntaxHighlighter (`brush: x`, `[php]`, `[css]` and its other language shortcodes, and its Gutenberg block), and Crayon (`lang:x`, `[crayon lang="x"]`). A code block whose class names no language Valjean knows is reported.
- **Embeds.** A YouTube, Vimeo, X (Twitter), Instagram or GitHub Gist URL alone on its line, in `[embed]`, or in a Gutenberg embed block becomes Hugo's shortcode for it (a `<script>` tag for a gist, since Hugo dropped its gist shortcode). Any other URL stays as it is.
- **Footnotes and anchors.** `[footnotes]` blocks become Goldmark footnotes. Elements with an `id` keep an anchor, so in-page links and hand-made footnote lists still work.
- **Cleanup.** Gutenberg block comments, empty paragraphs, style-only spans, and entities double-encoded by old imports (`&amp;#8217;`) in titles, excerpts and term names are removed or fixed.
- **Summaries.** The first `<!--more-->` stays as Hugo's summary divider, and a post's excerpt becomes both its `description:` and its `summary:`.
- **Forms.** A static site can't receive a form, so a form plugin's block is left out and `check` names each page that had one. Link an e-mail address there, or use a form service. A form plugin's shortcode stays in the text, like any other shortcode.
- **Lists WordPress filled in itself.** The Latest Posts, Archives, Categories, Tag Cloud and Page List blocks become Hugo shortcodes that Valjean adds to your site, so the lists stay up to date as you write. Latest Comments becomes a fixed list of the newest comments in your export.
- **Synced patterns and social links.** Valjean puts a synced pattern's content into each page that showed it, and turns Social Icons into a list of links.
- **Other blocks WordPress filled in itself**, such as a search box, a calendar or an RSS feed, hold no content to convert. `check` names them with a page count, and `-v 2` lists the pages.
- **Sidebar and footer widgets.** Valjean turns each sidebar of a classic theme into a Hugo partial, a piece of a theme that you add to a layout. See [Theme notes](#theme-notes). It leaves out the widgets that need WordPress, such as a search box, a calendar or most plugins' widgets, and `check` names them. Only a database dump holds widgets; a WXR export doesn't.
- **Other shortcodes** (from form plugins and the like) stay in the text. `check` names them with a page count, and `convert` lists every page in `.valjean/unknown-shortcodes.tsv`, so you can write a Hugo shortcode for each or edit the pages.

## Commands

| Command | What it does |
|---|---|
| `valjean init <export.xml\|dump.sql>...` | Writes a site file for each WordPress site in the sources. Files for the same site are grouped by their home URL, and a dump holding several sites gets a file for each. It looks up each domain's DNS to draft the `dns:` part. `--full` also writes every other setting, commented out. `--dir` picks where the files go, and `--table-prefix` picks one site of such a dump. |
| `valjean check <site.yaml>...` | Plans and reports, writing nothing, including the [URL coverage](#url-coverage) summary and every old URL nothing answers. `-v 2` also lists each renamed slug, missing media file and covered URL. |
| `valjean convert <site.yaml>...` | Writes the Hugo site. `--throttle 2s` sets the pause between media downloads. `--dry-run` behaves like `check`. |
| `valjean conflicts apply <site.yaml>...` | Copies your choices from the site's `.url-conflicts.json` into the site file, then removes it. See [Posts with the same URL](#posts-with-the-same-url). |
| `valjean redirects build [<site.yaml>...]` | Writes a list of exact redirects for every old URL, resolved against the site Hugo built. See [Redirect list](#redirect-list). |
| `valjean redirects check [<site.yaml>...]` | Fails when that list is out of date, and prints nothing when it isn't. |
| `valjean redirects replay --urls <file.tsv> [<site.yaml>...]` | Fails when any old URL in a file doesn't land where the file says. |
| `valjean dns check <site.yaml>` | Lists the DNS records that the site file stands for, and reports mistakes and what's missing. Changes nothing. See [Cloudflare](#cloudflare). |
| `valjean dns import <zone-file> <site.yaml>` | Adds the records of a zone file, exported from your DNS provider, to the site file. `--domain` picks the domain when the site file has several. |
| `valjean dns update` | Downloads the newest pages about hosts and email providers, and shows what changed. |
| `valjean services plan <site.yaml>` | Shows what would change at Cloudflare for the site's DNS and redirects. Changes nothing. |
| `valjean services apply <site.yaml>` | Makes those changes, confirms them, and tries the live checks or says how to switch nameservers. |
| `valjean services check <site.yaml>` | Fails when what is live differs from the site file, and prints nothing when it doesn't. |
| `valjean plugin add <program>` | Checks a signed extension, shows what it does and installs it. See [Extensions](#extensions). |
| `valjean plugin list` | Lists the extensions, and the authors you trust. |
| `valjean plugin remove <name>` | Uninstalls an extension. |
| `valjean plugin trust --name <author> <key>` | Trusts the extensions an author signs. `plugin untrust <key>` takes that back. |
| `valjean plugin keygen <file>` | For extension authors: makes a key to sign with. |
| `valjean plugin sign --key <file> <program>` | For extension authors: signs a program. |
| `valjean version` | Shows which version this is, and so does `valjean --version`. A copy you built yourself shows its commit and date. |
| `valjean help [command]` | Shows help. |

Global flags: `--site/-s <dir>` is the Hugo site to write into (default: the current directory), `--force/-f`, `--dry-run`, `--verbosity/-v <0-3>` and `--quiet/-q`.

## Site file

A site file describes one WordPress site. `init` writes one with what every site needs, and `init --full` adds every other setting, commented out. Paths in it are relative to the file itself. Here is every key:

```yaml
key: example                 # short id; lowercase letters, digits, dashes
domains: [example.com, www.example.com, old-name.org]
                             # every host the site was served from; links to
                             # any become site-relative; media downloads try
                             # them in order
sources:
  wxr: export.xml            # either or both
  dump: db.sql
  table_prefix: wp_          # only when the dump holds several installs
  docroot: public_html       # a copy of the old web root, for media
  uploads_url_path: /wp-content/uploads/
                             # only if the site served uploads elsewhere
post_types: [post, page]     # default; add custom post types to convert them

taxonomies:                  # WordPress taxonomy → Hugo taxonomy and terms
  category:
    hugo: topics             # default: category → categories
    terms:
      tutorials: how-to      # rename
      golang: [go, tags:golang]   # several targets; another taxonomy
      uncategorized: []      # drop
    names:
      how-to: How-To         # display name for a new slug
  post_tag:
    hugo: tags               # default: post_tag → tags
  nav_menu:
    skip: true               # internal taxonomies are skipped by default

menus:                       # WordPress menu slug → Hugo menu name
  site-menu: main
  old-menu: []               # drop

add_terms:                   # added to every page from this site
  categories: [archive]

authors:                     # author: names, by WordPress nicename
  jane-doe: Jane Doe         # (author: is written only for sites with
                             # more than one author, or when this is set)

meta:                        # postmeta copied into front matter
  _yoast_wpseo_metadesc: description   # meta key: front matter field
  subtitle: ""               # "" keeps the key as the field name

slugs:
  redash: true               # "/2004/welcometotherealworld/" becomes
                             # "/2004/welcome-to-the-real-world/" when the slug
                             # is the title with its dashes squeezed out (old
                             # blog imports); the old URL stays as an alias

items:                       # exceptions, by WordPress path or post ID
  - path: /about/
    action: draft            # or skip, or redirect (with to:)
  - path: /sample-page/
    action: redirect
    to: /
  - path: /2010/hello-world/
    url: /hello/             # new URL; the old one becomes an alias
    terms:
      categories: {add: [news], remove: [uncategorized]}   # also set: [...]
    front_matter:
      featured: true
  - id: 42                   # by ID, when two posts had the same path
    url: /hello-2/

redirects:                   # redirects from outside WordPress
  exact:
    /old-page/: /new-page/
  rules:                     # regular expressions, tried in order, anchored
    - {from: '/blog(/.*)', to: '/$1'}   # at the start, ignoring case
  files:                     # TSV files with a header row
    - {path: old-urls.tsv, old: old_url, new: new_path}
  # The rest is only for `valjean redirects build`:
  old_urls:                  # files of more old URLs, such as access log paths
    - {path: logged-paths.txt}                # one per line
    - {path: older-blog.tsv, column: url}     # or a TSV column
  skip:                      # old paths something else answers first, such as
    - '^/wp-'                # a firewall rule; regular expressions, ignoring case
  term_pages:                # a Hugo taxonomy whose terms have a second,
    tags: /archive/tags/     # permanent page, for old URLs to go to

# These two are only for the dns and services commands; see Cloudflare below.
dns:                         # each domain's DNS, by purpose
  example.com:
    website: {host: github-pages, account: example}
    email: {provider: google-workspace}
    records:                 # everything else
      - {name: shop, type: CNAME, value: shops.example.net}
    dropped:                 # live today, and not wanted
      - {name: ftp}
services:                    # redirects at Cloudflare
  config_dir: valjean        # folder in ~/.config with the API token
  bulk_redirects:
    file: .valjean/redirect-list.tsv
```

`meta:` copies plain postmeta values into front matter; a whole number stays a number and a key with several values becomes a list. Values a plugin stored as serialized PHP (`a:2:{...}`) are left out and reported, since there's no safe way to guess what they mean. `convert` lists every meta key your converted posts have, with a count and an example, in `.valjean/meta-keys.tsv`.

Every WordPress term keeps its slug unless you map it. Taxonomies other than `categories` and `tags` must also be listed under `[taxonomies]` in your Hugo config.

## Config file

Tool settings, as opposed to site choices, live in `.valjean/config.json` in the Hugo site. That file is layered over `~/.config/valjean/config.json`, which Valjean creates with the defaults on first run. Each folder is configurable, in case a default clashes with your project.

```json
{
  "paths": {
    "posts": "content/posts",
    "pages": "content/pages",
    "content": "content",
    "static": "static",
    "data": "data",
    "reports": ".valjean",
    "redirects_json": "static/redirects.json",
    "netlify_redirects": "static/_redirects",
    "cloudflare_redirects": "static/_redirects",
    "apache_redirects": "static/.htaccess",
    "nginx_redirects": ".valjean/nginx-redirects.conf",
    "nginx_maps": ".valjean/nginx-maps.conf",
    "old_urls": ".valjean/old-urls.tsv",
    "redirect_list": ".valjean/redirect-list.tsv",
    "public": "public"
  },
  "outputs": {
    "comments": true,
    "term_pages": true,
    "date_archives": false,
    "terms_json": false,
    "hugo_permalinks": true,
    "nested_pages": false
  },
  "redirects": {
    "formats": []
  },
  "media": {
    "download": true,
    "throttle": "1s",
    "user_agent": "valjean (+https://github.com/newclarity/valjean)",
    "featured_image": "static"
  },
  "front_matter": {
    "preset": "",
    "rename": {},
    "drop": []
  },
  "dump": {
    "read_buffer": "256MB"
  },
  "extensions": {
    "enabled": {},
    "order": []
  }
}
```

`redirects.formats` takes any of `netlify`, `cloudflare` (Cloudflare Pages), `apache` and `nginx`. `netlify` and `cloudflare` both write `_redirects`, so pick the one for your host.

Hugo ignores a page inside another page's folder, so by default a child page goes beside its parent: WordPress's `/about/team/` is written to `content/pages/about-team/` with `url: /about/team/`, and the URL doesn't change. With `outputs.nested_pages` on, child pages stay inside the parent's folder and the parent becomes `_index.md`, a Hugo section. That keeps the tree, but the parent is then rendered by your theme's list layout, which in many themes lists the children instead of showing the page's text.

`dump.read_buffer` is how much of a database dump Valjean reads at a time, such as `"256MB"` or `"8GB"`, or `"all"` for the whole file at once. Valjean keeps only the rows it uses (the site's WordPress tables, without post revisions), so even a multi-gigabyte dump needs a few gigabytes of memory at most. A bigger buffer uses more memory but in our tests was no faster than the default.

`front_matter` fits the front matter to your theme. `preset` writes the featured image where a theme looks for it: `papermod` (`cover.image`), `stack` (`image`), `ananke` (`featured_image`) or `blowfish` (`featureimage`); `images:` stays for Hugo's own social-card templates. `rename` maps a field Valjean writes to another name, such as `{"description": "summary"}`, and `drop` leaves fields out, such as `["wp_guid", "wp_id"]`. They apply in that order: preset, rename, drop.

`media.featured_image` says where a post's featured image goes. With `static` (the default) it stays at its old path and is listed in the post's `images:`, which Hugo's social-card templates and most themes read. With `bundle` it is also copied into the post's folder as `cover.jpg` (or `.png`, and so on) and `images:` points there, so a theme can resize it with Hugo's image processing. The copy under `static/` stays, because the post body and the old attachment URLs may still link it.

### Home page and posts page

When WordPress showed a page as its front page (Settings → Reading), that page becomes the site's home page, `content/_index.md`, and its own path, such as `/home/`, becomes an alias. The page that listed the posts becomes `content/posts/_index.md` with its old URL, so Hugo lists the posts there. Your theme decides whether its home and list pages show the page's text.

If a block theme's front page was edited in the Site Editor, its text and images are in a template, not in a page. Valjean puts that template's content in `content/_index.md`, along with the front page's own text where the template showed it. A front page that nobody edited is only in the theme's files, which Valjean doesn't read; `check` warns when that leaves the home page empty. The header and footer are your Hugo theme's job, so `check` only quotes any text they had besides the site's name and menus.

With several site files in one `convert`, the home page, posts page and menus come from the first.

### Menus

Valjean turns WordPress menus into Hugo menus, with their submenus, and adds them to `hugo.toml` or `hugo.yaml`.

- **Classic themes:** every menu under Appearance → Menus that has entries. The one in the theme's main place, such as `primary`, is named `main`, and the one in its footer `footer`. Only a database dump records those places; with just a WXR export, a site's only menu becomes `main`.
- **Block themes:** the menus the theme's header, footer and templates showed. The header's only menu is named `main` and the footer's only menu `footer`.

When a classic theme has several places with similar names, such as `primary` and `primary_menu`, the biggest menu becomes `main`. Any other menu keeps its WordPress slug. To choose the names yourself, or drop a menu, list them under `menus:` in the site file:

```yaml
menus:
  site-menu: main
  legal: footer
  old-menu: []
```

`init` writes that list when a site has more than one menu, with how many entries each has and where the theme showed it. When Valjean can't tell which menu is the main one, `check` asks you to pick it. If you change the names after `convert` added the menus, delete the menus from the Hugo config and convert again.

The entries themselves are in the Hugo config, which is where you add, change or remove one. An entry for a page, post or category that is gone or unpublished is left out, and so is one for a category, tag or other term that no converted page uses. `check` names each one it leaves out. The entry counts that `init` writes are from before any are left out. "Open link in a new tab" and CSS classes aren't kept.

As with permalinks, Valjean adds menus only when the file exists and sets none yet. Otherwise it leaves the file alone, and `check -v 2` prints the menus for you to add.

### Permalinks

With `outputs.hugo_permalinks` on (the default), Valjean turns WordPress's permalink setting into a Hugo `permalinks` rule. For example, `/%year%/%postname%/` becomes:

```toml
[permalinks]
  posts = "/:year/:contentbasename/"
```

Posts whose old URL the rule reproduces get no `url:` in their front matter, and new posts you write follow the same pattern. Valjean appends the rule to `hugo.toml` or `hugo.yaml` only when that is safe: the file exists and sets no `permalinks` yet. Nothing else in the file changes. If your config is JSON or a `config/` folder, or already sets permalinks, Valjean leaves it alone, keeps `url:` on every post, and prints the rule for you to add. `:contentbasename` needs Hugo 0.144 or later.

Structures using `%post_id%`, `%category%`, `%author%` or a time of day have no Hugo equivalent, so those posts keep `url:`.

## What gets written

| Output | Where |
|---|---|
| Home page and posts page | `content/_index.md` and `content/posts/_index.md` (see [Home page and posts page](#home-page-and-posts-page)) |
| Menus | `hugo.toml` or `hugo.yaml` (see [Menus](#menus)) |
| Posts | `content/posts/<year>/<slug>/index.md` |
| Pages | `content/pages/<slug>/index.md`; a child page goes beside its parent (`/about/team/` in `about-team/`) |
| Other post types named in `post_types` | `content/<type>/<slug>/index.md` |
| Approved comments | `comments.json` beside each page, and a partial that shows them in `layouts/partials/valjean/` (when `outputs.comments`) |
| Term pages with display names | `content/<taxonomy>/<slug>/_index.md` (when `outputs.term_pages`) |
| Year and month archives | `content/dates/<year>/_index.md` and `<month>.md` (when `outputs.date_archives`) |
| Every term's display name | `data/terms.json` (when `outputs.terms_json`) |
| Redirects | `static/redirects.json` always, plus the formats you choose |
| Media | `static/<original path>` |
| Every old URL | `.valjean/old-urls.tsv`, which `redirects build` reads |
| Sidebars and footers | `layouts/partials/valjean/sidebars/<name>.html` (see [Theme notes](#theme-notes)) |
| Shortcodes for the lists WordPress filled in itself | `layouts/shortcodes/valjean/` (only the ones your pages use; Valjean never overwrites them, so edit them freely) |
| Reports | `.valjean/url-coverage.tsv`, `.valjean/missing-media.tsv`, `.valjean/renamed-slugs.tsv`, `.valjean/unknown-shortcodes.tsv`, `.valjean/meta-keys.tsv` |

Front matter holds `title`, `date` (with the post's original UTC offset), `lastmod` (when the post was edited after it was published), `author` (see [Site file](#site-file)), `url` (the WordPress permalink, unless the [permalinks](#permalinks) rule gives the same URL), `description` and `summary` (the excerpt), `images` (the featured image), fields from `meta:`, one list per taxonomy, `aliases`, `draft`, and `wp_site`, `wp_id`, `wp_guid` (the ID WordPress's feed gave the post), `wp_type` and `wp_comments` (the approved comment count). Fields from an item's `front_matter` are added after these, and config's `front_matter` settings apply last.

### Posts with the same URL

WordPress sometimes let two posts have the same URL, such as a page and a post with the same slug, or two copies left by a repeated import. It showed only one of them. Valjean settles these the same way, without stopping: a page keeps the URL over a post, otherwise the newest post keeps it, the other moves to a URL ending in `-2`, and exact copies are left out.

`check` and `convert` end with a framed `!! ATTENTION` notice listing each one, and write them to `<site>.url-conflicts.json` beside the site file. To change any of them, edit its `title`, `url` or `action` (`"skip"` leaves it out) and run `valjean conflicts apply <site>.yaml`. That adds an item picked by post ID to the site file for each, so the notice goes away. A `url:` you set yourself that clashes with another post stops `check`, as before.

### Garbled characters

`check` warns when posts have text like `â€™` where `’` belongs: UTF-8 that was decoded twice, usually because the database stores UTF-8 in latin1 tables. Valjean only warns; it changes nothing. Exporting the database again with `mysqldump --default-character-set=latin1` usually gives clean UTF-8.

### URL coverage

`check` and `convert` rebuild every URL the WordPress site answered and say what each one leads to now:

```
old URLs 22: page 8, alias 1, redirect 4, draft 1, missing 8
  example missing author /author/jane-doe/
  example missing feed /feed/
```

The list covers the home page and its feeds, published posts and pages, attachment pages, and the category, tag, author, year and month archives that listed at least one published post, plus each term's feed. Each URL is a `page` (a Hugo page is at that URL), an `alias`, a `redirect`, a `rule` (a regex redirect, which only a 404 page script applies), a `draft` (its page was converted as a draft, so the published site lacks it) or `missing`. `convert` writes the full table to `.valjean/url-coverage.tsv`. A WXR export has no author URL slugs, so without a dump Valjean derives them from the login names, which matches WordPress unless a slug was changed by hand. Day archives, pagination and per-post comment feeds are not listed here, but they are in `.valjean/old-urls.tsv`.

### Redirects

Aliases cover each page's own old URLs, and Hugo writes those redirect pages itself. `static/redirects.json` holds everything else, for a 404 page script to use:

- `exact`: old path → new path, such as attachment pages, category and tag archives and their feeds (those no converted page uses go to the list of all categories or tags), the site feeds (`/feed/`, `/feed/rss2/`, `/feed/atom/`, `/comments/feed/` and so on, all to Hugo's `/index.xml`), and your exact and file redirects. Chains are resolved to one hop.
- `rules`: your regular expressions, in order.
- `ids`: site key → WordPress post ID → new path, for old `?p=123` links.

`_redirects`, `.htaccess` and the nginx files hold the exact redirects. The `netlify`, `apache` and `nginx` formats also redirect old shortlinks, `/?p=123`, `/?page_id=45` and `/?attachment_id=67`, to the post's new URL:

- **Netlify:** forced query-parameter rules (`/ p=123 /2020/hello-world/ 301!`).
- **Apache:** every redirect is a `mod_rewrite` rule in `.htaccess`. Apache reads that file again on each request, so tens of thousands of redirects add about a tenth of a second to every page; on a site that large, use another format if you can.
- **nginx:** `map` blocks in `nginx-maps.conf`, which goes inside the `http` block, and the lines that use them in `nginx-redirects.conf`, inside the `server` block. If nginx warns that it could not build an optimal `map_hash`, the redirects still work; setting `map_hash_max_size` higher in the `http` block silences it.

Cloudflare Pages and GitHub Pages can't match query strings, so there the shortlinks need a script that reads the `ids` in `redirects.json`. Post IDs repeat across sites, so with several site files only the first one's shortlinks get server rules; every site's IDs are in `redirects.json`. Shortlinks to pages converted as drafts are left out.

### Redirect list

Some hosts, GitHub Pages among them, can't answer an old URL with a real HTTP 301. Hugo's aliases and a 404 page script work for visitors, but a search engine may treat the old URLs as dead. A service in front of the site, such as Cloudflare's Bulk Redirects, can send real 301s if you give it a list of exact paths. `valjean redirects build` writes that list. `valjean services` then [sets it up at Cloudflare](#cloudflare-redirects), or you can upload it yourself.

Build the site, then the list. Build it as you publish it, without `--buildDrafts`, so no redirect points at a draft:

```bash
hugo
```

```bash
valjean redirects build example.com.yaml
```

The list is `.valjean/redirect-list.tsv`: an old path, a tab and its final target on each line, sorted, so you can commit it and review changes as a diff. `--public` names another build folder, `--list` another list file, and `--dry-run` only counts. The site files are optional, and supply the settings under `redirects:`; their sources aren't read.

The old paths come from `.valjean/old-urls.tsv`, `static/redirects.json`, Hugo's alias pages and your `old_urls` files. Each is followed to the page it ends on:

1. An exact redirect. `redirects.json` wins over the site file, since you may have edited it since converting.
2. The page at the same path in another letter case, or a dated post whose slug differs only in dashes, underscores and dots.
3. For WordPress's other views of a page (`/feed/`, `/amp/`, `/page/2/`, `/comment-page-2/`, an attachment page), the page itself.
4. Your rules: those in `redirects.json`, then the site file's.
5. The one post with that slug in another year, or whose slug starts that way, as WordPress guesses. A date archive goes to its month or year.

A path gets no entry when it leads to no page, when the built site still serves it, when a `skip` pattern matches it, or when it holds percent-encoding, spaces or quotes, which a server may rewrite before matching. `-v 2` lists the paths that lead nowhere. Paths are listed in their original letter case, with and without the trailing slash. Shortlinks such as `/?p=123` aren't in the list, because it matches paths only.

`valjean redirects check` fails when the list isn't what `build` would write now. Run it in CI after `hugo`.

`valjean redirects replay` follows old URLs through the list and the built site, and fails if any ends anywhere but where it should. Give it a TSV file with a header row; `--old` and `--new` name the columns (default `old` and `new`):

```bash
valjean redirects replay --urls logged-urls.tsv example.com.yaml
```

An old URL may be a path or a full URL. For shortlinks, `replay` looks up the ID in `redirects.json`; with several sites, use full URLs so it can tell whose ID it is.

### Hugo settings the output needs

Converted pages keep some HTML: captions, aligned images, tables, embeds, in-page anchors. Hugo drops raw HTML from Markdown unless you allow it, so add this to your Hugo config:

```toml
[markup.goldmark.renderer]
  unsafe = true
```

### Theme notes

- **Images** keep WordPress's alignment classes (`alignleft`, `alignright`, `aligncenter`, `alignnone`), and captions use `wp-caption` and `wp-caption-text`. Style those classes in your theme.
- **Sidebars**: `check` lists the sidebars your WordPress theme had, with how many widgets each has now. To show one, add its partial to your theme's layout:

  ```go-html-template
  <aside>{{ partial "valjean/sidebars/sidebar-1.html" . }}</aside>
  ```

  Each widget keeps WordPress's classes, such as `widget` and `widget-title`, for your CSS. Valjean never overwrites a partial once it exists, so edit it freely. With several site files in one `convert`, the sidebars come from the first.
- **Galleries** keep WordPress's `gallery` and `gallery-item` classes, and `--columns` holds the number of columns. This CSS shows a gallery as a grid:

  ```css
  .gallery { display: grid; gap: 1rem; grid-template-columns: repeat(var(--columns, 3), 1fr); }
  .gallery-item { margin: 0; }
  .gallery-item img { width: 100%; height: auto; }
  ```

- **Comments**: each `comments.json` lists a post's approved comments as `{id, parent, depth, author, url, date, kind, html}`, in reading order: oldest first, each reply right after the comment it answers. `convert` also writes `layouts/partials/valjean/comments.html`, which shows them read-only with replies indented and `#comment-123` anchors, so old links to a comment still land on it. Add `{{ partial "valjean/comments.html" . }}` to your single-page layout. Valjean never overwrites the partial once it exists, so edit it freely.
- **Feeds**: feed readers know each post by the GUID in WordPress's feed, usually `http://example.com/?p=123`. If Hugo's feed gives the post a different GUID, subscribers see every old post again as new. To keep the old GUIDs, copy Hugo's [built-in RSS template](https://github.com/gohugoio/hugo/blob/master/tpl/tplimpl/embedded/templates/rss.xml) to `layouts/rss.xml` and replace its `<guid>{{ .Permalink }}</guid>` line with:

  ```go-html-template
  {{ with .Params.wp_guid }}<guid isPermaLink="false">{{ . }}</guid>{{ else }}<guid>{{ .Permalink }}</guid>{{ end }}
  ```

- **Date archives** use `layout: year` and `layout: month`, with `year` and `month` in their front matter, so your theme needs `year.html` and `month.html` layouts that list the posts of that period.

## Cloudflare

Valjean can set up your domain's DNS at [Cloudflare](https://www.cloudflare.com/), and have Cloudflare answer your old URLs with real 301 redirects, which GitHub Pages can't do. Both are described in the site file, under `dns:` and `services:`. You can use either without the other, and Cloudflare's free plan is enough. It works for any static site: for these commands the site file needs only `key`, `domains` and those two parts, and no WordPress export.

### From site file to live domain

Nothing your visitors see changes until step 6.

1. **Draft.** `valjean init` looks up common names in your domain's DNS and writes the `dns:` part, with other common records commented out. A commented line creates nothing. For a site file you have already, write the part by hand or start at step 2.
2. **Fill in.** A lookup can only ask about names it knows or guesses. If your DNS provider can export a zone file (the standard BIND format), add what's in it. For Route 53, see [below](#records-from-route-53).

   ```bash
   valjean dns import example.com.zone example.com.yaml
   ```

3. **Check.** This lists every record Valjean would create, reports mistakes, and compares the file with the DNS you have today. It changes nothing. Compare its list with the one at your current DNS provider.

   ```bash
   valjean dns check example.com.yaml
   ```

4. **Preview.** Make [an API token](#the-cloudflare-api-token) first. This shows what would change at Cloudflare, and changes nothing.

   ```bash
   valjean services plan example.com.yaml
   ```

5. **Apply.** This adds the domain to Cloudflare if it isn't there, creates the records and redirects, and asks Cloudflare's nameservers for each record to confirm it.

   ```bash
   valjean services apply example.com.yaml
   ```

6. **Switch.** Valjean prints Cloudflare's two nameservers. Enter them at your registrar, the company you renew the domain with. If DNSSEC is on, turn it off there first, or [the domain can become unreachable](https://developers.cloudflare.com/dns/zone-setups/full-setup/setup/).
7. **Confirm.** When Cloudflare has noticed the switch, which can take a day, this compares what is live with the file and tries the redirects. It prints nothing when all is well.

   ```bash
   valjean services check example.com.yaml
   ```

### The dns part

Say where the site is hosted and who runs the domain's email, and list everything else:

```yaml
dns:
  example.com:
    website: {host: github-pages, account: example}
    email: {provider: google-workspace}
    records:
      - {name: shop, type: CNAME, value: shops.example.net}   # online store
      - {name: "@", type: TXT, value: google-site-verification=abc123}
    dropped:
      - {name: ftp}
```

| Key | What it does |
|---|---|
| `website` | Becomes the records for the bare domain and `www`. `account` is your name at the host. They are proxied (the orange cloud), because redirects need that; `proxied: false` turns it off. |
| `email` | Becomes the mail records. `none` is for a domain that gets no email, and stops others from sending in its name. |
| `records` | Any other record: `name` (`@` is the bare domain), `type` (A, AAAA, CNAME, MX, TXT, SRV, CAA or NS), `value`, `priority` for an MX, and `proxied: true` to send visitors through Cloudflare. An SRV's value is its priority, weight, port and host. |
| `dropped` | Records that are live today and should go away, by `name` and, to be more exact, `type` and `value`. Without this, `dns check` fails on a live record that the file lacks. |

The supported names, each with a page of instructions:

| Key | Names |
|---|---|
| `host` | [`github-pages`](providers/host/github-pages.md) |
| `provider` | [`google-workspace`](providers/email/google-workspace.md), [`microsoft-365`](providers/email/microsoft-365.md), [`cloudflare-email-routing`](providers/email/cloudflare-email-routing.md), `none` |

With another host or email provider, leave the key out and put its records under `records:`. You can also [add a page for it](#adding-a-host-or-email-provider).

- **Your own SPF record wins.** A domain can have only one. If a second service sends email for you, write one SPF record under `records:` that names them all; it replaces the provider's.
- **DKIM keys differ for each account.** `dns check` tells you when yours is missing and where to find it.
- **Email at your old web host** ends when you close that account. `dns check` fails if the email would go to the new web host by mistake. Cloudflare Email Routing is a free replacement that forwards to an inbox you have. Save your old email first.
- **One site file per domain.** When several site files are for the same domain, only one may have its `dns:` part.
- **Records the file doesn't name are left alone** at Cloudflare and listed in the plan. The exceptions do the same job as one the file has, such as an old address for the website: the plan shows those as updated or removed.

**GitHub Pages' HTTPS certificate.** GitHub issues it after it sees its own addresses in your DNS, and the orange cloud hides them. If GitHub reports that the certificate isn't there an hour or so after the switch, set `proxied: false` under `website:` and run `services apply`. Once GitHub's Pages settings let you select Enforce HTTPS, take `proxied: false` out and apply again. Redirects don't work in between, so the live checks fail.

**Newer pages.** Each release of Valjean contains the pages above. `dns check` says when there are newer ones, and this downloads them and shows which records changed:

```bash
valjean dns update
```

### Records from Route 53

These steps are for you or for an AI agent working with you. They need the [AWS command-line tool](https://aws.amazon.com/cli/), signed in with permission to list zones and records (`route53:ListHostedZones` and `route53:ListResourceRecordSets`). They only read from AWS.

1. List the zone's records, with your domain in place of `example.com`. Keep the dot after it.

   ```bash
   aws route53 list-resource-record-sets --output json --hosted-zone-id "$(aws route53 list-hosted-zones --output text --query 'HostedZones[?Name==`example.com.` && Config.PrivateZone==`false`].Id')" > route53.json
   ```

2. Skip the `NS` and `SOA` records of the domain itself. Cloudflare has its own.
3. Leave the website's records, for the bare domain and `www`, to `website:`. Leave the records of a supported email provider to `email:`. Add its DKIM records to `records:`.
4. Turn each of the others into a line under `records:`:

| In Route 53 | In the site file |
|---|---|
| `Name` | Without the domain and the last dot; `@` for the bare domain. `\052` is `*`. |
| Several `ResourceRecords` | One line for each. |
| `MX`, such as `10 mail.example.net` | `value: mail.example.net` and `priority: 10`. |
| `TXT` | The text without its outer quotes. When it is in several quoted parts, join them with nothing in between. |
| `AliasTarget` that is another name in the zone | Copy that name's record. |
| `AliasTarget` elsewhere, such as CloudFront or a load balancer | A `CNAME` to its `DNSName`, without the last dot. An A and an AAAA alias become one `CNAME`. |
| The same, at a name that has other records too | A `CNAME` can't share its name, except at the bare domain. Look up the addresses it leads to and use A and AAAA records. They can change, so tell the domain's owner. |
| `SetIdentifier`, with `Weight`, `Region`, `Failover`, `GeoLocation`, `GeoProximityLocation`, `CidrRoutingConfig`, `MultiValueAnswer` or a `HealthCheckId` | Nothing matches these exactly. **Never pick one.** Show the domain's owner every variant and let them choose. |
| A type that the site file doesn't take | Tell the domain's owner. They can add it in Cloudflare's dashboard. |

5. Count: every record in `route53.json` is now in the file, covered by `website:` or `email:`, listed under `dropped:`, or settled with the owner.
6. Run `valjean dns check example.com.yaml` and settle what it reports.

### The Cloudflare API token

Valjean needs one token, with only the permissions that your site file calls for. When it is missing or lacks a permission, Valjean prints the exact list.

| Permission | Access | Needed for |
|---|---|---|
| Zone > Zone | Read | Finding the domain |
| Zone > Zone | Edit, instead of Read | Adding the domain to Cloudflare |
| Zone > DNS | Edit | Creating the records, if the file has a `dns:` part |
| Zone > Single Redirect | Edit | Wildcard redirects, if the file has any |
| Account > Account Filter Lists | Edit | Bulk redirects, if the file has any |
| Account > Bulk URL Redirects | Edit | Bulk redirects, if the file has any |

A token can't be limited to a domain that Cloudflare doesn't have yet, so there are two ways:

- **Simplest:** let Valjean add the domain, with a token for all the domains in your account. Set it to expire in 7 days.
- **Narrowest:** add the domain in Cloudflare's dashboard yourself, then make a token for that domain alone, with Read instead of Edit for Zone.

**Steps for a person**, from [Cloudflare's guide](https://developers.cloudflare.com/fundamentals/api/get-started/create-token/):

1. Sign in at Cloudflare, then open User settings > API credentials > API tokens.
2. Select Create token, name it, and choose Start from scratch.
3. Add the permissions from the table, choose the domains it covers, and set an expiration.
4. Continue to the summary, check it, and select Create token.
5. Cloudflare shows the token only once. Make a file for it that only you can read:

   ```bash
   mkdir -p ~/.config/valjean && touch ~/.config/valjean/cloudflare.env && chmod 600 ~/.config/valjean/cloudflare.env
   ```

   Open that file in a text editor and add one line: `CLOUDFLARE_API_TOKEN=`, with the token right after it.
6. Run `valjean services plan example.com.yaml` to test it.

**Steps for an AI agent** that uses a browser or the computer are the same, with these limits:

- The user signs in. Never handle a password or a sign-in code.
- Fill in the form by its visible labels, not by screen positions, and stop at the summary for the user to review.
- The user selects Create token and saves the token. Take no screenshots while it shows, and never ask for it in the chat.
- If the page doesn't match these steps, stop and say so.
- Show the user what `services plan` prints, and wait for their yes before you run `services apply`.
- The user changes the nameservers.

The token never goes in the site file. Instead of the file, you can set `CLOUDFLARE_API_TOKEN` in the environment. If you have several tokens, name another folder in `~/.config` with `config_dir` under `services:`. If the token can use several Cloudflare accounts, set `CLOUDFLARE_ACCOUNT_ID` as well, in either place.

### Cloudflare redirects

`valjean services` compares the site file's `services:` part with what is live at Cloudflare and changes only what differs. The site's records have to be proxied (the orange cloud), or no redirect fires.

```yaml
services:
  bulk_redirects:
    file: .valjean/redirect-list.tsv
    live_checks: ['^/[0-9]{4}/']
  wildcard_redirects:
    - ref: old-feeds
      description: Old WordPress feeds
      path: ['*/feed', '*/feed/*']
      except: [/feed, /feed/, /feed/index.html]
      target: /feed/
      same_host: true
      live_check: /comments/feed/
```

| Key | What it does |
|---|---|
| `domain` | The site's main domain, without `www`. The default is the first of the site file's `domains`. It can be a subdomain, such as `blog.example.com`; see [below](#several-sites-on-one-domain). |
| `config_dir` | The folder in `~/.config` that holds your API token (default: `valjean`). |
| `bulk_redirects` | Exact redirects: a Bulk Redirect list and the rule that turns it on. `file` is what `redirects build` wrote, relative to the site file. `list` names the list at Cloudflare; Valjean makes the name from the domain, such as `example_com_old_urls`, and after a change of name the old list stays there. `ref` identifies the rule (default: the list's name). |
| `wildcard_redirects` | Single Redirects. `ref` identifies each one. `path` is one pattern or several, where `*` is any characters. `except` holds exact paths to leave alone. `same_host` keeps the host name the visitor used, instead of `domain`. |
| `live_checks`, `live_check` | What `apply` and `check` request from the live site at the end: the first old path in the list that matches each regular expression, and one path for each wildcard redirect. They keep trying for a minute, since changes take a while to spread. They wait until the domain uses Cloudflare's nameservers. |
| `remove_redirects` | Refs of wildcard redirects to take down. |
| `cloudflare` | `{plan: pro}` when you aren't on the free plan, which has [lower limits](https://developers.cloudflare.com/rules/url-forwarding/#availability). `services plan` fails when a change would pass one. |

`host`, `dns` and `analytics` each take a `provider`. The only ones so far are `github-pages`, `cloudflare` and `cloudflare`, which are also the defaults. Records and redirects belong to the `dns` provider, and nothing is set up for the other two yet.

- **Only what the site file names is touched.** Other lists and rules in the account and zone stay as they are. The named list is replaced whole, so an entry added to it by hand goes away.
- **Dropping a wildcard redirect from the site file leaves it live.** Put its ref in `remove_redirects` to take it down.
- **A rule you made by hand has a ref Cloudflare chose.** If the site file describes the same rule under another ref, `plan` fails and gives the live ref to use, instead of adding a duplicate.
- **Order isn't compared.** Cloudflare runs Single Redirects before Bulk Redirects, and the first match wins. New rules go after the ones already there.

#### Several sites on one domain

For a site at `blog.example.com`, Valjean uses the `example.com` domain in your Cloudflare account, unless the subdomain was added on its own. Its wildcard redirects apply to `blog.example.com` only.

Give each site its own `list` name, and its own `ref` for each wildcard redirect. `plan` fails when a wildcard redirect's `ref` belongs to another site. It can't tell whose a list is, so two sites that name the same list replace each other's redirects.

A site at `example.com` itself is different: its wildcard redirects apply to every subdomain with an orange cloud, too.

## Extensions

An extension converts shortcodes that Valjean leaves as they are, or changes what Valjean makes of the ones it converts. It can also add commands. It is a program, in any language, made with [valjean-ext](https://github.com/newclarity/valjean-ext) or to its JSON Schemas.

### Install one

Every extension is signed by its author. The first time you use an author's extension, get their public key from their own site and trust it:

```bash
valjean plugin trust --name "Ann Example" <key>
```

```bash
valjean plugin add ./gallery
```

`plugin add` checks the signature, shows what the extension converts, which commands it adds and what it says it needs, and asks before it installs anything. To update an extension, add the new version the same way.

Valjean refuses an update signed with a different key than the version you have. If the author's site says they have a new key, run `plugin remove` for their extensions and `plugin untrust` for the old key, then trust the new key and add the extensions again.

Authors make their own keys, and nobody at Valjean approves them. A signature proves that a program came from the holder of that key and wasn't changed since. It doesn't mean anyone has reviewed it, or that it's safe.

An extension runs with your permissions, like any program you install, so trust only authors you would take a program from. Valjean gives it none of your environment variables except the ones it asked for and you approved, and refuses to run a program that has changed since you installed it. Only you can install an extension: a site's own files can't.

### Choose per site

A site's `.valjean/config.json` can turn an extension off, and choose which ones go first:

```json
{
  "extensions": {
    "enabled": { "gallery": false },
    "order": ["video", "embeds"]
  }
}
```

A shortcode goes through every extension that converts it. Valjean's own converter comes first, then the extensions in order, each seeing what the ones before it made. The report counts the shortcodes each one changed. When one extension can't convert one shortcode, you get a warning and the page keeps what was there. When an extension stops working altogether, `convert` writes nothing.

### Compile one in

Go developers can build a Valjean with extensions inside, which needs no signature. Import the extensions' packages beside Valjean:

```go
package main

import (
	"os"

	_ "example.com/gallery"
	"github.com/newclarity/valjean/valjeanpkg"
)

func main() {
	os.Exit(valjeanpkg.RunCLI(os.Args[1:]))
}
```

## Not built in

These may come in Valjean Pro. If you need one, [join the Pro waitlist](https://valjean.app) and tick the features you want. Found a bug? Please [open an issue](https://github.com/newclarity/valjean/issues).

- Regex redirect rules in `_redirects`, `.htaccess` and nginx form. Today they go to `redirects.json` only.
- A ready-made 404 page script that applies `redirects.json`.
- Reading from a live MySQL server instead of a dump.

## Built with

Valjean is built on these Go packages by Mike Schinkel, each usable on its own:

- [go-cliutil](https://github.com/mikeschinkel/go-cliutil): the command line framework (commands, flags, help).
- [go-cfgstore](https://github.com/mikeschinkel/go-cfgstore): layered JSON config in user and project directories.
- [go-dt](https://github.com/mikeschinkel/go-dt): domain types for file paths, directories, URLs and more.
- [go-doterr](https://github.com/mikeschinkel/go-doterr): drop-in errors with metadata.

## Development

Building Valjean needs Go 1.27 or later, and [just](https://just.systems/) for the shortcuts. `just build` writes `bin/valjean`, and this runs the checks:

```bash
just test
```

The golden test converts the hand-made site in `testdata/example` and compares the result with `testdata/golden`. After an intended change to the output, regenerate the golden files and review the diff:

```bash
just update-golden
```

The commands, the wording of errors and reports, the file formats and the environment variables each have a stability contract in `.go-stability/contracts.json`. Each format has a JSON Schema in `schemas/`, and `schemas/commands.json` describes every command, flag, argument and exit code. A test fails when the code and the contracts differ, and `just lint` checks the contracts with [gostab](https://github.com/mikeschinkel/go-stability). Both run on every push. After a change you mean, update them:

```bash
just contracts
```

### Adding a host or email provider

Each name that `website:` and `email:` take has one Markdown page, in `providers/host/` or `providers/email/`. The YAML at its top tells Valjean which records to create, and its text guides the people and agents who use it. To add yours, copy the page nearest to it and send a pull request.

A wrong mail server would send people's email to someone else, so a pull request has to pass these checks, whoever reviews it:

1. **The provider's own documentation confirms it.** Every record's value has to be on one of the pages under `sources`, which must be on the provider's `domain`.
2. **Records stay on the provider's domain.** When one points elsewhere, as GitHub's do to github.io, a maintainer has to add that domain to Valjean first.
3. **An existing provider's `domain` can't change.**
4. **Names can't imitate.** A new name or domain too close to an existing one fails.
5. **One page per pull request, and nothing else.** The checks run from the main branch, treat the page as data, and never run anything in it.
6. **Instructions stay plain.** Hidden text, HTML, code, commands, pictures and links off the provider's domain fail.

What differs for each account goes under `ask_user`, with a note on where to find it. Records that the provider adds itself go under `provider_adds`. `before_switching` is a sentence that Valjean prints before the user switches nameservers.

The same checks run on every page each week, to catch a provider that changes its records. This runs them on your computer:

```bash
go run ./cmd/check-providers
```

## License

Valjean is licensed under the [Functional Source License](https://fsl.software/), FSL-1.1-MIT. You may use, change and share it for any purpose, including paid work for your clients, except to offer it to others as a commercial product or service that competes with it. Each version becomes available under the MIT license two years after its release. See [LICENSE](LICENSE) for the exact terms.

The `doterr.go` files are from [go-doterr](https://github.com/mikeschinkel/go-doterr) and stay under the MIT license in their headers.
