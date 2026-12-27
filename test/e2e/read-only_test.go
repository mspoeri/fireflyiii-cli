//go:build e2e

package e2e_test

// ReadOnlySuite covers `--read-only`, the setting that refuses every operation that changes something. `cron get` and
// `notifications test`, which change something although they are GET requests, are tested with their groups.
type ReadOnlySuite struct {
	groupSuite
}

// categories returns how many categories named name the shared instance has, read through the API.
func (s *ReadOnlySuite) categories(name string) int {
	s.T().Helper()

	count := 0
	for _, category := range s.apiAll(s.env.shared, "/v1/categories", nil) {
		if s.str(category, "attributes", "name") == name {
			count++
		}
	}

	return count
}

func (s *ReadOnlySuite) TestRefused() {
	shared := s.env.shared
	line := readOnlyLine("categories store")

	s.Run("--read-only refuses a command that changes something, and nothing is created", func() {
		name := newCategoryName()

		s.requireUsage(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`}, readOnlyFlag, "categories", "store"),
			line)
		s.Zero(s.categories(name))
	})

	s.Run("FIREFLY_READ_ONLY refuses it too", func() {
		name := newCategoryName()
		in := cliInput{stdin: `{"name":"` + name + `"}`, env: map[string]string{envReadOnly: "true"}}

		s.requireUsage(s.runWith(shared, in, "categories", "store"), line)
		s.Zero(s.categories(name))
	})

	s.Run("--batch is refused as a whole, without a line of output", func() {
		name := newCategoryName()
		in := cliInput{stdin: `{"body":{"name":"` + name + `"}}` + "\n"}

		s.requireUsage(s.runWith(shared, in, readOnlyFlag, "categories", "store", "--batch"), line)
		s.Zero(s.categories(name))
	})

	s.Run("it is reported before missing settings and before an input is read", func() {
		res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{},
			readOnlyFlag, "categories", "store", inputPath("missing.json"))

		s.requireUsage(res, line)
	})

	s.Run("a mistake on the command line is reported first", func() {
		s.requireUsage(s.run(shared, readOnlyFlag, "categories", "delete"),
			"error: usage error: categories delete: missing argument <id>, see 'ff3 help categories delete'")
	})
}

func (s *ReadOnlySuite) TestAllowed() {
	shared := s.env.shared

	s.Run("a command that only reads works", func() {
		s.storeAccount(shared)

		s.NotEmpty(s.items(s.requireJSON(s.run(shared, readOnlyFlag, "accounts", "list")), "data"))
		in := cliInput{env: map[string]string{envReadOnly: "true"}}
		s.NotEmpty(s.items(s.requireJSON(s.runWith(shared, in, "accounts", "list")), "data"))
	})

	s.Run("a dry run works and creates nothing", func() {
		name := newCategoryName()

		s.requirePlanned(s.runWith(shared, cliInput{stdin: `{"name":"` + name + `"}`},
			readOnlyFlag, "categories", "store", dryRun), plannedCategory(name))
		s.Zero(s.categories(name))
	})

	s.Run("--read-only=false wins over FIREFLY_READ_ONLY", func() {
		name := newCategoryName()
		in := cliInput{stdin: `{"name":"` + name + `"}`, env: map[string]string{envReadOnly: "true"}}

		s.requireJSON(s.runWith(shared, in, readOnlyFlag+"=false", "categories", "store"))
		s.Equal(1, s.categories(name))
	})
}
