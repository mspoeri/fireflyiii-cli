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

	s.Run("get without the version is a usage error", func() {
		s.requireUsage(s.run(shared, "release-notes", "get"),
			"error: usage error: release-notes get: missing argument <version>, see 'firefly help release-notes get'")
	})

	s.Run("get with an extra argument is a usage error", func() {
		s.requireUsage(s.run(shared, "release-notes", "get", releaseNotesVersion, "x"),
			`error: usage error: release-notes get: unexpected argument "x", see 'firefly help release-notes get'`)
	})
}

func (s *ReleaseNotesSuite) TestHelp() {
	shared := s.env.shared

	s.Run("help release-notes lists the verb of the group", func() {
		res := s.run(shared, "help", "release-notes")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Contains(res.stdout, "get")
	})

	s.Run("help release-notes get prints the argument", func() {
		s.requireOperationHelp(s.run(shared, "help", "release-notes", "get"), operationHelp{
			usage: "Usage: firefly [global flags] release-notes get [flags] <version>",
			args:  []string{"<version>"},
			flags: []helpFlag{batchFlag()},
		})
	})

	s.Run("an unknown verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "release-notes", "list"),
			`error: usage error: unknown command "release-notes list", see 'firefly help release-notes'`)
	})

	s.Run("the group without a verb is a usage error that points to the help of the group", func() {
		s.requireUsage(s.run(shared, "release-notes"),
			"error: usage error: no command given, see 'firefly help release-notes'")
	})
}
