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

// TestStoreWithoutData covers the bodies of `preferences store` that delete an existing preference of that name: 6.7.23
// takes null, also from a missing field or an empty text, as a request to delete, and answers 200 with the id 0.
func (s *PreferencesSuite) TestStoreWithoutData() {
	fresh := s.env.fresh(s.T())

	// This is why ff3 requires the data (docs/firefly-iii-api.md, "Required body fields"), so the bodies go through the
	// API.
	s.Run("the API deletes the preference without data on 6.7.23", func() {
		for _, data := range []string{``, `,"data":null`, `,"data":""`, `,"data":" "`} {
			name := s.storePreference(fresh, "kept")

			status, answer := s.api(fresh, http.MethodPost, "/v1/preferences", `{"name":"`+name+`"`+data+`}`)

			s.Require().Equal(http.StatusOK, status, "answer to %q: %v", data, answer)
			s.Equal("0", s.str(answer, "data", "id"), "id after %q", data)
			status, _ = s.api(fresh, http.MethodGet, "/v1/preferences/"+name, "")
			s.Equal(http.StatusNotFound, status, "the preference after %q", data)
		}
	})

	s.Run("store without data exits 2, names the field and sends nothing", func() {
		name := s.storePreference(fresh, "kept")

		res := s.runWith(fresh, cliInput{stdin: `{"name":"` + name + `"}`}, "preferences", "store")

		s.requireUsage(res, "error: usage error: -: invalid request: "+missingFields("data"))
		s.requireData(fresh, name, "kept")
	})

	s.Run("store --batch sends the valid line and reports the one without data", func() {
		names := []string{s.storePreference(fresh, "kept"), s.storePreference(fresh, "kept")}
		stdin := `{"body":{"name":"` + names[0] + `"}}` + "\n" + `{"body":{"name":"` + names[1] + `","data":"new"}}` + "\n"

		res := s.runWith(fresh, cliInput{stdin: stdin}, "preferences", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2, res.stdout)
		s.Equal("invalid", lines[0].Result)
		s.Equal("invalid-request", lines[0].Kind)
		s.Equal(missingFields("data"), lines[0].Error)
		s.Equal("ok", lines[1].Result)
		s.requireData(fresh, names[0], "kept")
		s.requireData(fresh, names[1], "new")
	})

	s.Run("store with null data deletes the preference on 6.7.23", func() {
		name := s.storePreference(fresh, "kept")

		s.requireJSON(s.runWith(fresh, cliInput{stdin: `{"name":"` + name + `","data":null}`}, "preferences", "store"))

		status, _ := s.api(fresh, http.MethodGet, "/v1/preferences/"+name, "")
		s.Equal(http.StatusNotFound, status)
	})

	// The value of language is English too, because the errors of the server follow it.
	for name, value := range map[string]string{seededPreference: "en_GB", "locale": "de_DE"} {
		s.Run("store with null data fails for "+name+" and keeps its value on 6.7.23", func() {
			status, body := s.api(fresh, http.MethodPut, "/v1/preferences/"+name, `{"data":"`+value+`"}`)
			s.Require().Equal(http.StatusOK, status, "update preference: %v", body)

			res := s.runWith(fresh, cliInput{stdin: `{"name":"` + name + `","data":null}`}, "preferences", "store")

			s.requireFailure(res, 1, `(?m)^error: firefly api: server error: `)
			s.requireData(fresh, name, value)
		})
	}

	// The server checks an update itself, so ff3 does not require the field there.
	s.Run("update without data is rejected by the server and changes nothing", func() {
		name := s.storePreference(fresh, "kept")
		for _, body := range []string{`{}`, `{"data":null}`, `{"data":""}`} {
			res := s.runWith(fresh, cliInput{stdin: body}, "preferences", "update", name)

			s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The data field is required\.$`)
			s.requireData(fresh, name, "kept")
		}
	})
}

func (s *PreferencesSuite) TestHelp() {
	s.Run("help preferences store prints the body fields, with the reason at the required one", func() {
		s.requireOperationHelp(s.run(s.env.shared, "help", "preferences", "store"), operationHelp{
			usage: "Usage: ff3 [global flags] preferences store [flags] [input...]",
			flags: []helpFlag{batchFlag()},
			body:  []string{"created_at", "data" + helpRequired, "name", "updated_at"},
		})
	})
}

// requireData requires that the preference name on f, read through the API, has the string data.
func (s *PreferencesSuite) requireData(f *firefly, name, data string) {
	s.T().Helper()

	status, body := s.api(f, http.MethodGet, "/v1/preferences/"+name, "")
	s.Require().Equal(http.StatusOK, status, "get preference: %v", body)
	s.Equal(data, s.str(body, "data", "attributes", "data"))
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
