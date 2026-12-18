package migrate

import (
	_ "embed"
)

// commentsPartial is the Hugo partial that shows comments.json.
//
//go:embed hugo/comments.html
var commentsPartial []byte

// commentsPartialPath is where the partial goes, relative to the site root.
// layouts/partials works in every Hugo version.
const commentsPartialPath = "layouts/partials/valjean/comments.html"

// writeCommentsPartial adds the comments partial when comments are written,
// unless the site already has one, which may hold the user's edits.
func (plan *Plan) writeCommentsPartial(result *WriteResult) (err error) {
	var exists bool

	if !plan.Settings.Comments {
		goto end
	}
	exists, err = plan.file(commentsPartialPath).Exists()
	if err != nil || exists {
		goto end
	}
	err = plan.writeOutput(result, commentsPartialPath, commentsPartial)
end:
	return err
}
