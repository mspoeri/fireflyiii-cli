//go:build e2e

package e2e_test

// PreferencesListSuite covers the preferences-list group, an operation the server serves beyond the spec (overlay).
// It only reads, on the shared instance, the seeded language preference.
type PreferencesListSuite struct {
	groupSuite
}

func (s *PreferencesListSuite) TestGet() {
	s.Run("get takes a comma-separated list of names and prints the preferences", func() {
		list := s.requireJSON(s.run(s.env.shared, "preferences-list", "get", seededPreference+","+newPreferenceName()))

		prefs := s.items(list, "data")
		names := make([]string, 0, len(prefs))
		for _, pref := range prefs {
			names = append(names, s.str(pref, "attributes", "name"))
		}
		s.Contains(names, seededPreference)
	})

	s.Run("get without the list is a usage error", func() {
		s.requireUsage(s.run(s.env.shared, "preferences-list", "get"),
			"error: usage error: preferences-list get: missing argument <preferenceList>, "+
				"see 'firefly help preferences-list get'")
	})
}
