# Valjean: WordPress to Hugo

Convert one or more WordPress sites into a [Hugo](https://gohugo.io/) site, keeping every old URL working.

Valjean reads a WordPress **WXR export** (Tools → Export), a **mysqldump** of the WordPress database, or both. It needs no MySQL server and no PHP. It writes Hugo page bundles with front matter, comments, term pages, media files and redirects. Each site's choices live in a YAML *site file* that you edit and keep in your project.

- **Old URLs keep working.** Each page keeps its WordPress URL. Old slugs, attachment pages, category and tag archives, and redirects you supply all become Hugo aliases or entries in `static/redirects.json`. Valjean can also write `_redirects` (Netlify, Cloudflare Pages), `.htaccess` (Apache) and nginx files.
- **Content converts to Markdown.** Classic-editor and Gutenberg posts, captions, code blocks from the common highlighters, footnotes, embeds and in-page anchors all convert, and editor leftovers are cleaned up. See [Content](#content).
- **Links between your posts are rewritten.** A link to any of your domains becomes site-relative. A link to a post that moved points at its new URL.
- **Media is copied.** Files come from a copy of the old web root if you have one. Otherwise Valjean downloads them from the live site, one at a time with a pause between requests, and reports anything it could not find. A missing resized copy such as `photo-300x200.jpg` is replaced by its original (`photo.jpg`, then `photo-scaled.jpg`), and the links follow. Jetpack Photon URLs (`i0.wp.com/yoursite/...`) and resizing queries such as `?resize=` on media links are turned back into plain links to the file.
- **Extensions add what Valjean lacks.** An extension converts a WordPress plugin's shortcodes, or adds commands. See [Extensions](#extensions).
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

WXR exports are often incomplete. On real sites they can miss posts, attachments and metadata. A mysqldump (or phpMyAdmin SQL export) is the whole database. Give both when you can: the dump is the source of truth, and the WXR fills in anything the dump lacks. A dump may be gzip-compressed, whatever its name. When one dump holds several WordPress sites, such as a multisite network or two installs sharing a database, `init` writes a site file for each, named after its domain, and prints the `convert` command for each. To merge some of them into one Hugo site, list their site files in one `convert`.

## Content

- **Markdown with some HTML.** Posts from the classic editor and from Gutenberg become Markdown. Tables, iframes, aligned images and captions stay as HTML (see [Hugo settings](#hugo-settings-the-output-needs)). WordPress's automatic paragraphs are applied to classic posts.
- **Captions.** `[caption]` and Gutenberg's captioned image blocks come out the same way.
- **Code blocks** become fenced blocks with their language, whichever highlighter wrote them: `<pre lang="x">`, `[code]` and `[sourcecode]`, Prism and highlight.js (`language-x`, `lang-x`), SyntaxHighlighter (`brush: x`, `[php]`, `[css]` and its other language shortcodes, and its Gutenberg block), and Crayon (`lang:x`, `[crayon lang="x"]`). A code block whose class names no language Valjean knows is reported.
- **Embeds.** A YouTube, Vimeo, X (Twitter), Instagram or GitHub Gist URL alone on its line, in `[embed]`, or in a Gutenberg embed block becomes Hugo's shortcode for it (a `<script>` tag for a gist, since Hugo dropped its gist shortcode). Any other URL stays as it is.
- **Footnotes and anchors.** `[footnotes]` blocks become Goldmark footnotes. Elements with an `id` keep an anchor, so in-page links and hand-made footnote lists still work.
- **Cleanup.** Gutenberg block comments, empty paragraphs, style-only spans, and entities double-encoded by old imports (`&amp;#8217;`) in titles, excerpts and term names are removed or fixed.
- **Summaries.** The first `<!--more-->` stays as Hugo's summary divider, and a post's excerpt becomes both its `description:` and its `summary:`.
- **Forms.** A static site can't receive a form, so a form plugin's block is left out and `check` names each page that had one. Link an e-mail address there, or use a form service. A form plugin's shortcode stays in the text, like any other shortcode.
- **Blocks WordPress filled in itself**, such as the latest posts, a search box or a synced pattern, hold no content to convert. `check` names them with a page count, and `-v 2` lists the pages.
- **Other shortcodes** (`[gallery]`, form plugins and the like) stay in the text. `check` names them with a page count, and `convert` lists every page in `.valjean/unknown-shortcodes.tsv`, so you can write a Hugo shortcode for each or edit the pages.

## Commands

| Command | What it does |
|---|---|
| `valjean init <export.xml\|dump.sql>...` | Writes a site file for each WordPress site in the sources. Files for the same site are grouped by their home URL, and a dump holding several sites gets a file for each. `--dir` picks where the files go, and `--table-prefix` picks one site of such a dump. |
| `valjean check <site.yaml>...` | Plans and reports, writing nothing, including the [URL coverage](#url-coverage) summary and every old URL nothing answers. `-v 2` also lists each renamed slug, missing media file and covered URL. |
| `valjean convert <site.yaml>...` | Writes the Hugo site. `--throttle 2s` sets the pause between media downloads. `--dry-run` behaves like `check`. |
| `valjean conflicts apply <site.yaml>...` | Copies your choices from the site's `.url-conflicts.json` into the site file, then removes it. See [Posts with the same URL](#posts-with-the-same-url). |
| `valjean redirects build [<site.yaml>...]` | Writes a list of exact redirects for every old URL, resolved against the site Hugo built. See [Redirect list](#redirect-list). |
| `valjean redirects check [<site.yaml>...]` | Fails when that list is out of date, and prints nothing when it isn't. |
| `valjean redirects replay --urls <file.tsv> [<site.yaml>...]` | Fails when any old URL in a file doesn't land where the file says. |
| `valjean services plan <services.json>` | Shows what would change at Cloudflare for the site's redirects. Changes nothing. See [Cloudflare redirects](#cloudflare-redirects). |
| `valjean services apply <services.json>` | Makes those changes, then tries the config's live checks. |
| `valjean services check <services.json>` | Fails when what is live differs from the config, and prints nothing when it doesn't. |
| `valjean plugin add <program>` | Checks a signed extension, shows what it does and installs it. See [Extensions](#extensions). |
| `valjean plugin list` | Lists the extensions, and the authors you trust. |
| `valjean plugin remove <name>` | Uninstalls an extension. |
| `valjean plugin trust --name <author> <key>` | Trusts the extensions an author signs. `plugin untrust <key>` takes that back. |
| `valjean plugin keygen <file>` | For extension authors: makes a key to sign with. |
| `valjean plugin sign --key <file> <program>` | For extension authors: signs a program. |
| `valjean help [command]` | Shows help. |

Global flags: `--site/-s <dir>` is the Hugo site to write into (default: the current directory), `--force/-f`, `--dry-run`, `--verbosity/-v <0-3>` and `--quiet/-q`.

## Site file

A site file describes one WordPress site. `init` writes a commented one, and paths in it are relative to the file itself. Here is every key:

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

Any other menu keeps its WordPress slug. An entry for a page, post or category that is gone or unpublished is left out. "Open link in a new tab" and CSS classes aren't kept.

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

### Cloudflare redirects

`valjean services` sends the redirect list to Cloudflare, so that a site on GitHub Pages can answer its old URLs with real 301s. It compares a config file with what is live and changes only what differs. It works for any static site, whether or not it came from WordPress. The domain has to be in a Cloudflare account already, with its web records proxied (the orange cloud), or no redirect fires.

Describe the site in a JSON file, here `services.json`:

```json
{
  "domain": "example.com",
  "settings_dir": "example-website",
  "bulk_redirects": {
    "list": "example_com_old_urls",
    "file": ".valjean/redirect-list.tsv",
    "live_checks": ["^/[0-9]{4}/"]
  },
  "wildcard_redirects": [
    {
      "ref": "old-feeds",
      "description": "Old WordPress feeds",
      "path": ["*/feed", "*/feed/*"],
      "except": ["/feed", "/feed/", "/feed/index.html"],
      "target": "/feed/",
      "same_host": true,
      "live_check": "/comments/feed/"
    }
  ]
}
```

| Key | What it does |
|---|---|
| `domain` | The site's main domain, without `www`. It can be a subdomain, such as `blog.example.com`; see [below](#several-sites-on-one-domain). |
| `settings_dir` | A folder in `~/.config` that holds your API token. Not needed when the token is in the environment. |
| `bulk_redirects` | Exact redirects: a Bulk Redirect list and the rule that turns it on. `file` is what `redirects build` wrote, relative to the config. `list` names the list at Cloudflare. `ref` identifies the rule (default: the list's name). |
| `wildcard_redirects` | Single Redirects. `ref` identifies each one. `path` is one pattern or several, where `*` is any characters. `except` holds exact paths to leave alone. `same_host` keeps the host name the visitor used, instead of `domain`. |
| `live_checks`, `live_check` | What `apply` requests from the live site at the end: the first old path in the list that matches each regular expression, and one path for each wildcard redirect. It keeps trying for a minute, since changes take a while to spread. |
| `remove_redirects` | Refs of wildcard redirects to take down. |
| `cloudflare` | `{"plan": "pro"}` when you aren't on the free plan, which has [lower limits](https://developers.cloudflare.com/rules/url-forwarding/#availability). `plan` fails when a change would pass one. |

`host`, `dns` and `analytics` each take a `provider`. The only ones so far are `github-pages`, `cloudflare` and `cloudflare`, which are also the defaults. Redirects belong to the `dns` provider, and nothing is set up for the other two yet.

Create an API token in the Cloudflare dashboard with these permissions:

- Account > Account Filter Lists > Edit
- Account > Bulk URL Redirects > Edit
- Zone > Single Redirect > Edit
- Zone > Zone > Read

Give it to Valjean as `CLOUDFLARE_API_TOKEN`, or save it as `CLOUDFLARE_API_TOKEN=...` in `~/.config/<settings_dir>/cloudflare.env` with mode 600. The token never goes in the config file.

Then look at the plan, and apply it:

```bash
valjean services plan services.json
```

```bash
valjean services apply services.json
```

- **Only what the config names is touched.** Other lists and rules in the account and zone stay as they are. The named list is replaced whole, so an entry added to it by hand goes away.
- **Dropping a wildcard redirect from the config leaves it live.** Put its ref in `remove_redirects` to take it down.
- **A rule you made by hand has a ref Cloudflare chose.** If the config describes the same rule under another ref, `plan` fails and gives the live ref to use, instead of adding a duplicate.
- **Order isn't compared.** Cloudflare runs Single Redirects before Bulk Redirects, and the first match wins. New rules go after the ones already there.

#### Several sites on one domain

For a site at `blog.example.com`, Valjean uses the `example.com` domain in your Cloudflare account, unless the subdomain was added on its own. Its wildcard redirects apply to `blog.example.com` only.

Give each site its own `list` name, and its own `ref` for each wildcard redirect. `plan` fails when a wildcard redirect's `ref` belongs to another site. It can't tell whose a list is, so two sites that name the same list replace each other's redirects.

A site at `example.com` itself is different: its wildcard redirects apply to every subdomain with an orange cloud, too.

### Hugo settings the output needs

Converted pages keep some HTML: captions, aligned images, tables, embeds, in-page anchors. Hugo drops raw HTML from Markdown unless you allow it, so add this to your Hugo config:

```toml
[markup.goldmark.renderer]
  unsafe = true
```

### Theme notes

- **Images** keep WordPress's alignment classes (`alignleft`, `alignright`, `aligncenter`, `alignnone`), and captions use `wp-caption` and `wp-caption-text`. Style those classes in your theme.
- **Comments**: each `comments.json` lists a post's approved comments as `{id, parent, depth, author, url, date, kind, html}`, in reading order: oldest first, each reply right after the comment it answers. `convert` also writes `layouts/partials/valjean/comments.html`, which shows them read-only with replies indented and `#comment-123` anchors, so old links to a comment still land on it. Add `{{ partial "valjean/comments.html" . }}` to your single-page layout. Valjean never overwrites the partial once it exists, so edit it freely.
- **Feeds**: feed readers know each post by the GUID in WordPress's feed, usually `http://example.com/?p=123`. If Hugo's feed gives the post a different GUID, subscribers see every old post again as new. To keep the old GUIDs, copy Hugo's [built-in RSS template](https://github.com/gohugoio/hugo/blob/master/tpl/tplimpl/embedded/templates/rss.xml) to `layouts/rss.xml` and replace its `<guid>{{ .Permalink }}</guid>` line with:

  ```go-html-template
  {{ with .Params.wp_guid }}<guid isPermaLink="false">{{ . }}</guid>{{ else }}<guid>{{ .Permalink }}</guid>{{ end }}
  ```

- **Date archives** use `layout: year` and `layout: month`, with `year` and `month` in their front matter, so your theme needs `year.html` and `month.html` layouts that list the posts of that period.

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

## License

Valjean is licensed under the [Functional Source License](https://fsl.software/), FSL-1.1-MIT. You may use, change and share it for any purpose, including paid work for your clients, except to offer it to others as a commercial product or service that competes with it. Each version becomes available under the MIT license two years after its release. See [LICENSE](LICENSE) for the exact terms.

The `doterr.go` files are from [go-doterr](https://github.com/mikeschinkel/go-doterr) and stay under the MIT license in their headers.
