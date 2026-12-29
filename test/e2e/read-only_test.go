//go:build e2e

package e2e_test

// ReadOnlySuite covers `--read-only`, the setting that refuses every operation that changes something.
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
}
