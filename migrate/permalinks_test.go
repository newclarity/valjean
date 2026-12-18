package migrate

import "testing"

func TestHugoPattern(t *testing.T) {
	for _, tc := range []struct {
		structure, pattern string
		ok                 bool
	}{
		{"/%year%/%postname%/", "/:year/:contentbasename/", true},
		{"/%year%/%monthnum%/%day%/%postname%/", "/:year/:month/:day/:contentbasename/", true},
		{"/%postname%/", "/:contentbasename/", true},
		{"/blog/%year%/%monthnum%/%postname%", "/blog/:year/:month/:contentbasename/", true},
		{"/archives/%post_id%", "", false},
		{"/%category%/%postname%/", "", false},
		{"/%year%/%postname%/%hour%/", "", false},
	} {
		got, reason := hugoPattern(tc.structure)
		if got != tc.pattern || (reason == "") != tc.ok {
			t.Errorf("hugoPattern(%q) = %q, %q; want %q, ok=%v", tc.structure, got, reason, tc.pattern, tc.ok)
		}
	}
}

func TestPostsSection(t *testing.T) {
	for _, tc := range []struct{ posts, content, section string }{
		{"content/posts", "content", "posts"},
		{"content/blog/", "content", "blog"},
		{"content/blog/posts", "content", ""},
		{"posts", "content", ""},
	} {
		got, _ := postsSection(Settings{PostsDir: tc.posts, ContentDir: tc.content})
		if got != tc.section {
			t.Errorf("postsSection(%q, %q) = %q, want %q", tc.posts, tc.content, got, tc.section)
		}
	}
}
