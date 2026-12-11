package usecase

import "path/filepath"

const (
	releaseNotesDir                   = ".release-notes"
	releaseNotesArchiveDirName        = "archive"
	releaseNotesOutputFile            = "RELEASE_NOTES.md"
	releaseNotesGitKeepFile           = ".gitkeep"
	releaseNoteMarkdownExt     string = ".md"
	defaultReleaseNoteSlug            = "release-note"
	releaseNotesTemplateBody          = "<!-- Write your release note here. Supports full markdown " +
		"including code blocks. -->"
)

func releaseNotesArchiveDir(dir, version string) string {
	return filepath.Join(dir, releaseNotesArchiveDirName, version)
}
