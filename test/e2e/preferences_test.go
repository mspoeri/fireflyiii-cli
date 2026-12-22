//go:build e2e

package e2e_test

import (
	"encoding/json"
	"net/http"
)

// seededPreference is a preference that every new instance has for its owner.
const seededPreference = "language"

// PreferencesSuite covers the preferences group. Preferences of the owner are shared by all tests, so `store` and
// `update` run only on a fresh instance; the reads run on the shared one and look at the seeded language preference.
type PreferencesSuite struct {
	groupSuite
}

// newPreferenceName returns a unique preference name. Firefly III stores names in lower case.
func newPreferenceName() string {
	return "e2e" + randomSuffix()
}

func (s *PreferencesSuite) TestList() {
	s.Run("list contains the seeded preference", func() {
		prefs := s.allPages(s.env.shared, "preferences", "list")
		names := make([]string, 0, len(prefs))
		for _, pref := range prefs {
			names = append(names, s.str(pref, "attributes", "name"))
		}

		s.Contains(names, seededPreference)
	})
}

func (s *PreferencesSuite) TestGet() {
	s.Run("get prints one preference by name", func() {
		pref := s.requireJSON(s.run(s.env.shared, "preferences", "get", seededPreference))

		s.Equal("preferences", s.str(pref, "data", "type"))
		s.Equal(seededPreference, s.str(pref, "data", "attributes", "name"))
	})

	s.Run("get of an unknown name is not found", func() {
		res := s.run(s.env.shared, "preferences", "get", newPreferenceName())

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})
}

// TestStoreAndUpdate uses a fresh instance, because the preferences of the owner are shared by all tests.
func (s *PreferencesSuite) TestStoreAndUpdate() {
	fresh := s.env.fresh(s.T())

	s.Run("store takes the JSON body from stdin and the preference is readable with get", func() {
		name := newPreferenceName()
		res := s.runWith(fresh, cliInput{stdin: `{"name":"` + name + `","data":"stored"}`}, "preferences", "store")

		stored := s.requireJSON(res)
		s.Equal(name, s.str(stored, "data", "attributes", "name"))
		s.Equal("stored", s.str(stored, "data", "attributes", "data"))
		got := s.requireJSON(s.run(fresh, "preferences", "get", name))
		s.Equal("stored", s.str(got, "data", "attributes", "data"))
	})

	s.Run("store rejects an unknown body field with exit code 2 and sends nothing", func() {
		name := newPreferenceName()
		res := s.runWith(fresh, cliInput{stdin: `{"name":"` + name + `","data":"x","bogus":"y"}`}, "preferences", "store")

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: bogus$`)
		status, _ := s.api(fresh, http.MethodGet, "/v1/preferences/"+name, "")
		s.Equal(http.StatusNotFound, status, "the preference must not exist")
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		names := []string{newPreferenceName(), newPreferenceName(), newPreferenceName()}
		stdin := `{"body":{"name":"` + names[0] + `","data":"1"}}` + "\n" +
			`{"body":{"name":"` + names[1] + `","data":"2","bogus":"y"}}` + "\n" +
			`{"body":{"name":"` + names[2] + `","data":"3"}}` + "\n"
		res := s.runWith(fresh, cliInput{stdin: stdin}, "preferences", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			s.Equal(names[i], s.str(s.decodeJSON(lines[i].Body), "data", "attributes", "name"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		for i, want := range []int{http.StatusOK, http.StatusNotFound, http.StatusOK} {
			status, _ := s.api(fresh, http.MethodGet, "/v1/preferences/"+names[i], "")
			s.Equal(want, status, "preference of line %d", i+1)
		}
	})

	s.Run("update takes the JSON body from stdin and the change is visible in get", func() {
		name := s.storePreference(fresh, "before")

		res := s.runWith(fresh, cliInput{stdin: `{"data":"after"}`}, "preferences", "update", name)

		updated := s.requireJSON(res)
		s.Equal("after", s.str(updated, "data", "attributes", "data"))
		got := s.requireJSON(s.run(fresh, "preferences", "get", name))
		s.Equal("after", s.str(got, "data", "attributes", "data"))
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		name := s.storePreference(fresh, "before")
		got := s.requireJSON(s.run(fresh, "preferences", "get", name))
		attributes, err := json.Marshal(s.field(got, "data", "attributes"))
		s.Require().NoError(err)

		res := s.runWith(fresh, cliInput{stdin: string(attributes)}, "preferences", "update", name)

		s.requireFailure(res, 2,
			`(?m)^error: usage error: -: invalid request: unknown fields: created_at, name, updated_at, user_group_id$`)
		_, unchanged := s.api(fresh, http.MethodGet, "/v1/preferences/"+name, "")
		s.Equal("before", s.str(unchanged, "data", "attributes", "data"))

		res = s.runWith(fresh, cliInput{stdin: `{"data":"stripped"}`}, "preferences", "update", name)

		s.Equal("stripped", s.str(s.requireJSON(res), "data", "attributes", "data"))
	})

	s.Run("update of an unknown name is not found", func() {
		res := s.runWith(fresh, cliInput{stdin: `{"data":"x"}`}, "preferences", "update", newPreferenceName())

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})
}

// storePreference creates a preference with a unique name and the string data on f through the API, not the CLI,
// and returns its name.
func (s *PreferencesSuite) storePreference(f *firefly, data string) string {
	s.T().Helper()

	name := newPreferenceName()
	status, body := s.api(f, http.MethodPost, "/v1/preferences", `{"name":"`+name+`","data":"`+data+`"}`)
	s.Require().Equal(http.StatusOK, status, "store preference: %v", body)

	return name
}
