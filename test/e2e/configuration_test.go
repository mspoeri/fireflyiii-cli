//go:build e2e

package e2e_test

const (
	// configDemoSite is false on a new instance; the tests read it and, on a fresh instance, try to change it.
	configDemoSite = "configuration.is_demo_site"
	// configSingleUser is true on a new instance; TestSet turns it off.
	configSingleUser = "configuration.single_user_mode"
	// configExchangeRates is served by Firefly III 6.7.23 but missing from the enum ConfigValueFilter of the spec.
	configExchangeRates = "configuration.enable_exchange_rates"
)

// ConfigurationSuite covers the configuration group. The configuration is global, so `configuration set` runs only
// on a fresh instance; the reads run on the shared one, which no test reconfigures.
type ConfigurationSuite struct {
	groupSuite
}

func (s *ConfigurationSuite) TestGet() {
	s.Run("get lists the configuration values with their titles", func() {
		values := s.items(s.requireJSON(s.run(s.env.shared, "configuration", "get")))

		titles := make([]string, 0, len(values))
		for _, value := range values {
			titles = append(titles, s.str(value, "title"))
		}
		s.Contains(titles, configDemoSite)
		s.Contains(titles, configSingleUser)
	})
}

func (s *ConfigurationSuite) TestGetSingle() {
	s.Run("get-single prints one configuration value", func() {
		value := s.requireJSON(s.run(s.env.shared, "configuration", "get-single", configDemoSite))

		s.Equal(configDemoSite, s.str(value, "data", "title"))
		s.Equal(false, s.field(value, "data", "value"))
	})

	// The spec's enum of names lacks this one; path arguments are not checked against enums, so it reaches the
	// server, which serves it (docs/architecture.md, "Checks before sending").
	s.Run("get-single prints a value whose name the spec's enum lacks", func() {
		value := s.requireJSON(s.run(s.env.shared, "configuration", "get-single", configExchangeRates))

		s.Equal(configExchangeRates, s.str(value, "data", "title"))
	})

	s.Run("get-single of an unknown name is not found", func() {
		res := s.run(s.env.shared, "configuration", "get-single", "configuration.bogus_"+randomSuffix())

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: Resource not found$`)
	})

	s.Run("get-single without the name is a usage error", func() {
		s.requireUsage(s.run(s.env.shared, "configuration", "get-single"),
			"error: usage error: configuration get-single: missing argument <name>, "+
				"see 'ff3 help configuration get-single'")
	})

	s.Run("get-single with an extra argument is a usage error", func() {
		s.requireUsage(s.run(s.env.shared, "configuration", "get-single", configDemoSite, "x"),
			`error: usage error: configuration get-single: unexpected argument "x", `+
				`see 'ff3 help configuration get-single'`)
	})
}

// TestSet uses a fresh instance, because the configuration is global.
func (s *ConfigurationSuite) TestSet() {
	fresh := s.env.fresh(s.T())

	// ff3 takes any value, because the type depends on the name, so only the server can refuse the one of the example. It
	// would read a text as false.
	s.Run("set with the value of the example line for --batch changes nothing", func() {
		body := `{"value":null}`
		s.Contains(s.run(fresh, "help", "configuration", "set").stdout, `"body":`+body+"}")

		res := s.runWith(fresh, cliInput{stdin: body}, "configuration", "set", configSingleUser)

		s.requireFailure(res, 1, `(?m)^error: firefly api: rejected: The value field is required`)
		got := s.requireJSON(s.run(fresh, "configuration", "get-single", configSingleUser))
		s.Equal(true, s.field(got, "data", "value"))
	})

	s.Run("set takes the JSON body from stdin and the change is visible in get-single", func() {
		res := s.runWith(fresh, cliInput{stdin: `{"value":false}`}, "configuration", "set", configSingleUser)

		set := s.requireJSON(res)
		s.Equal(configSingleUser, s.str(set, "data", "title"))
		s.Equal(false, s.field(set, "data", "value"))
		got := s.requireJSON(s.run(fresh, "configuration", "get-single", configSingleUser))
		s.Equal(false, s.field(got, "data", "value"))
	})

	s.Run("set rejects an unknown body field with exit code 2 and sends nothing", func() {
		res := s.runWith(fresh, cliInput{stdin: `{"value":true,"bogus":1}`}, "configuration", "set", configDemoSite)

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: bogus$`)
		got := s.requireJSON(s.run(fresh, "configuration", "get-single", configDemoSite))
		s.Equal(false, s.field(got, "data", "value"))
	})

	s.Run("set rejects two JSON values in one input with exit code 2 and sends nothing", func() {
		res := s.runWith(fresh, cliInput{stdin: `{"value":true} {"value":true}`}, "configuration", "set",
			configDemoSite)

		s.requireUsage(res, "error: usage error: -: invalid request: more than one JSON value")
		got := s.requireJSON(s.run(fresh, "configuration", "get-single", configDemoSite))
		s.Equal(false, s.field(got, "data", "value"))
	})

	s.Run("set with an empty body is an invalid request with exit code 2", func() {
		res := s.run(fresh, "configuration", "set", configDemoSite)

		s.requireUsage(res, "error: usage error: -: invalid request: no JSON value")
	})
}
