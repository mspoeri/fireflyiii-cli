//go:build e2e

package e2e_test

const (
	// releaseNotesVersion is a version whose release notes ship with the image of Firefly III 6.7.23.
	releaseNotesVersion = "6.7.8"
	// releaseNotesHeading is the first line of its release notes.
	releaseNotesHeading = "Important new stuff"
)

// ReleaseNotesSuite covers the release-notes group. The server reads the notes from files in its image and needs no
// internet access; for a version without a file it answers 200 with null notes. So every answer is predictable.
type ReleaseNotesSuite struct {
	groupSuite
}

func (s *ReleaseNotesSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the release notes of a version as Markdown and HTML", func() {
		notes := s.requireJSON(s.run(shared, "release-notes", "get", releaseNotesVersion))

		s.Equal(releaseNotesVersion, s.str(notes, "version"))
		s.Regexp(`^#### `+releaseNotesHeading+`\n`, s.str(notes, "release_notes_markdown"))
		s.Regexp(`^<h4>`+releaseNotesHeading+`</h4>\n`, s.str(notes, "release_notes"))
	})

	s.Run("get accepts the version with a leading v", func() {
		notes := s.requireJSON(s.run(shared, "release-notes", "get", "v"+releaseNotesVersion))

		s.Equal(releaseNotesVersion, s.str(notes, "version"))
		s.Contains(s.str(notes, "release_notes_markdown"), releaseNotesHeading)
	})

	s.Run("get of a version without release notes prints null notes, not an error", func() {
		notes := s.requireJSON(s.run(shared, "release-notes", "get", "0.0.1"))

		s.Equal("0.0.1", s.str(notes, "version"))
		s.Nil(s.field(notes, "release_notes"))
		s.Nil(s.field(notes, "release_notes_markdown"))
	})

	s.Run("get --batch prints one result per envelope", func() {
		stdin := `{"path":{"version":"` + releaseNotesVersion + `"}}` + "\n" + `{"path":{"version":"0.0.1"}}` + "\n"

		res := s.runWith(shared, cliInput{stdin: stdin}, "release-notes", "get", "--batch")

		s.Require().Zero(res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2, res.stdout)
		for i, version := range []string{releaseNotesVersion, "0.0.1"} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(version, s.str(s.decodeJSON(lines[i].Body), "version"))
		}
	})
}
