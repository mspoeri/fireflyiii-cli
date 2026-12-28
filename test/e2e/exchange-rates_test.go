//go:build e2e

package e2e_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// ExchangeRatesSuite covers the exchange-rates group. Every write runs on the shared instance between two currencies
// the test created itself (its own pair), so no other test sees the rates; reads look only at rates of the own pair.
type ExchangeRatesSuite struct {
	groupSuite
}

// pair creates two currencies with unique codes on f through the API, not the CLI, and returns their codes.
func (s *ExchangeRatesSuite) pair(f *firefly) (string, string) {
	s.T().Helper()

	codes := make([]string, 2)
	for i := range codes {
		var body string
		body, codes[i] = newCurrency()
		status, res := s.api(f, http.MethodPost, "/v1/currencies", body)
		s.Require().Equal(http.StatusOK, status, "store currency: %v", res)
	}

	return codes[0], codes[1]
}

// storeRate creates the rate from→to on date on f through the API and returns its id.
func (s *ExchangeRatesSuite) storeRate(f *firefly, from, to, date, rate string) string {
	s.T().Helper()

	status, res := s.api(f, http.MethodPost, "/v1/exchange-rates",
		`{"from":"`+from+`","to":"`+to+`","date":"`+date+`","rate":"`+rate+`"}`)
	s.Require().Equal(http.StatusOK, status, "store exchange rate: %v", res)

	return s.str(res, "data", "id")
}

// rate returns the attributes of the rate id on f, read through the API, or nil if it does not exist.
func (s *ExchangeRatesSuite) rate(f *firefly, id string) any {
	s.T().Helper()

	status, res := s.api(f, http.MethodGet, "/v1/exchange-rates/"+id, "")
	if status == http.StatusNotFound {
		return nil
	}
	s.Require().Equal(http.StatusOK, status, "get exchange rate: %v", res)

	return s.field(res, "data", "attributes")
}

// pairRates returns the rates from→to on f, read through the API, by id.
func (s *ExchangeRatesSuite) pairRates(f *firefly, from, to string) map[string]any {
	s.T().Helper()

	status, res := s.api(f, http.MethodGet, "/v1/exchange-rates/"+from+"/"+to+"?limit=100", "")
	s.Require().Equal(http.StatusOK, status, "list exchange rates: %v", res)
	rates := map[string]any{}
	for _, rate := range s.items(res, "data") {
		rates[s.str(rate, "id")] = s.field(rate, "attributes")
	}

	return rates
}

func (s *ExchangeRatesSuite) TestStore() {
	shared := s.env.shared

	s.Run("store takes the JSON body from stdin", func() {
		from, to := s.pair(shared)
		body := `{"from":"` + from + `","to":"` + to + `","date":"2026-03-01","rate":"1.5"}`

		stored := s.requireJSON(s.runWith(shared, cliInput{stdin: body}, "exchange-rates", "store"))

		s.Equal(from, s.str(stored, "data", "attributes", "from_currency_code"))
		s.Equal(to, s.str(stored, "data", "attributes", "to_currency_code"))
		s.equalDecimal("1.5", s.str(stored, "data", "attributes", "rate"))
		s.NotNil(s.rate(shared, s.str(stored, "data", "id")), "the rate must exist")
	})

	// The spec lists rates as required for CurrencyExchangeRateStore without defining it; the server needs rate.
	s.Run("store rejects the undefined field rates with exit code 2 and sends nothing", func() {
		from, to := s.pair(shared)
		body := `{"from":"` + from + `","to":"` + to + `","date":"2026-03-01","rates":{"` + to + `":"1.5"}}`

		res := s.runWith(shared, cliInput{stdin: body}, "exchange-rates", "store")

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: rates$`)
		s.Empty(s.pairRates(shared, from, to), "no rate must exist for the pair")
	})

	s.Run("store --batch sends the valid lines and reports the invalid one", func() {
		from, to := s.pair(shared)
		line := func(date, extra string) string {
			return `{"body":{"from":"` + from + `","to":"` + to + `","date":"` + date + `","rate":"2"` + extra + "}}\n"
		}
		stdin := line("2026-03-01", "") + line("2026-03-02", `,"bogus":1`) + line("2026-03-03", "")

		res := s.runWith(shared, cliInput{stdin: stdin}, "exchange-rates", "store", "--batch")

		s.Equal(1, res.exitCode, "exit code; stderr:\n%s", res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 3, res.stdout)
		ids := make([]string, 0, 2)
		for _, i := range []int{0, 2} {
			s.Equal("ok", lines[i].Result)
			s.Equal("json", lines[i].Kind)
			ids = append(ids, s.str(s.decodeJSON(lines[i].Body), "data", "id"))
		}
		s.Equal("invalid", lines[1].Result)
		s.Equal("invalid-request", lines[1].Kind)
		s.Equal("unknown fields: bogus", lines[1].Error)
		s.ElementsMatch(ids, slices.Collect(maps.Keys(s.pairRates(shared, from, to))), "rates of the pair")
	})
}

func (s *ExchangeRatesSuite) TestStoreByDate() {
	s.Run("store-by-date stores the rates of one date from one currency", func() {
		from, to := s.pair(s.env.shared)
		body := `{"from":"` + from + `","rates":{"` + to + `":"3.25"}}`

		res := s.runWith(s.env.shared, cliInput{stdin: body}, "exchange-rates", "store-by-date", "2026-05-01")

		rates := s.items(s.requireJSON(res), "data")
		s.Require().Len(rates, 1)
		s.Equal(to, s.str(rates[0], "attributes", "to_currency_code"))
		s.equalDecimal("3.25", s.str(rates[0], "attributes", "rate"))
		s.True(strings.HasPrefix(s.str(rates[0], "attributes", "date"), "2026-05-01"))
	})

	// rates is a map from currency codes to rates, so the path of a value is the field and the key, joined by a dot.
	s.Run("store-by-date rejects a rate that is not a string with its map path and sends nothing", func() {
		from, to := s.pair(s.env.shared)

		res := s.runWith(s.env.shared, cliInput{stdin: `{"from":"` + from + `","rates":{"` + to + `":3.25}}`},
			"exchange-rates", "store-by-date", "2026-05-02")

		s.requireUsage(res, "error: usage error: -: invalid request: rates."+to+": expected string, got number")
		s.Empty(s.pairRates(s.env.shared, from, to), "no rate must exist for the pair")
	})
}

func (s *ExchangeRatesSuite) TestStoreByPair() {
	shared := s.env.shared

	s.Run("store-by-pair stores one rate per date of the pair", func() {
		from, to := s.pair(shared)

		res := s.runWith(shared, cliInput{stdin: `{"2026-04-01":"2.5","2026-04-02":"2.75"}`},
			"exchange-rates", "store-by-pair", from, to)

		byDate := map[string]string{}
		for _, rate := range s.items(s.requireJSON(res), "data") {
			date, _, _ := strings.Cut(s.str(rate, "attributes", "date"), "T")
			byDate[date] = s.str(rate, "attributes", "rate")
		}
		s.Require().Len(byDate, 2, "rates by date: %v", byDate)
		s.equalDecimal("2.5", byDate["2026-04-01"])
		s.equalDecimal("2.75", byDate["2026-04-02"])
	})

	s.Run("store-by-pair rejects a rate that is not a string with exit code 2 and sends nothing", func() {
		from, to := s.pair(shared)

		res := s.runWith(shared, cliInput{stdin: `{"2026-04-01":2.5}`}, "exchange-rates", "store-by-pair", from, to)

		// The body is a map of dates to rates, so the path of the value is its key.
		s.requireUsage(res, "error: usage error: -: invalid request: 2026-04-01: expected string, got number")
		s.Empty(s.pairRates(shared, from, to), "no rate must exist for the pair")
	})

	s.Run("store-by-pair rejects a date given twice with exit code 2 and sends nothing", func() {
		from, to := s.pair(shared)

		res := s.runWith(shared, cliInput{stdin: `{"2026-04-01":"2.5","2026-04-01":"2.75"}`},
			"exchange-rates", "store-by-pair", from, to)

		s.requireUsage(res, "error: usage error: -: invalid request: duplicate fields: 2026-04-01")
		s.Empty(s.pairRates(shared, from, to), "no rate must exist for the pair")
	})

	s.Run("store-by-pair rejects a day that does not exist with exit code 2 and sends nothing", func() {
		from, to := s.pair(shared)

		res := s.runWith(shared, cliInput{stdin: `{"2026-02-28":"2.5","2026-02-30":"2.75"}`},
			"exchange-rates", "store-by-pair", from, to)

		s.requireUsage(res,
			`error: usage error: -: invalid request: 2026-02-30: invalid value "2026-02-30", this day does not exist`)
		s.Empty(s.pairRates(shared, from, to), "no rate must exist for the pair")
	})

	s.Run("store-by-pair rejects two JSON values in one input with exit code 2 and sends nothing", func() {
		from, to := s.pair(shared)
		stdin := `{"2026-04-01":"2.5"}` + "\n" + `{"2026-04-02":"2.75"}`

		res := s.runWith(shared, cliInput{stdin: stdin}, "exchange-rates", "store-by-pair", from, to)

		s.requireUsage(res, "error: usage error: -: invalid request: more than one JSON value")
		s.Empty(s.pairRates(shared, from, to), "no rate must exist for the pair")
	})
}

func (s *ExchangeRatesSuite) TestGet() {
	shared := s.env.shared

	s.Run("get prints the rate by id", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.25")

		rate := s.requireJSON(s.run(shared, "exchange-rates", "get", id))

		s.Equal(id, s.str(rate, "data", "id"))
		s.equalDecimal("1.25", s.str(rate, "data", "attributes", "rate"))
	})

	s.Run("get of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "exchange-rates", "get", unknownID), 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *ExchangeRatesSuite) TestList() {
	s.Run("list contains the own rate", func() {
		from, to := s.pair(s.env.shared)
		id := s.storeRate(s.env.shared, from, to, "2026-03-01", "1.5")

		s.Contains(s.ids(s.allPages(s.env.shared, "exchange-rates", "list")), id)
	})
}

func (s *ExchangeRatesSuite) TestListPair() {
	s.Run("list-pair lists the rates of the own pair", func() {
		from, to := s.pair(s.env.shared)
		ids := []string{
			s.storeRate(s.env.shared, from, to, "2026-03-01", "1.5"),
			s.storeRate(s.env.shared, from, to, "2026-03-02", "1.6"),
		}

		s.ElementsMatch(ids, s.ids(s.allPages(s.env.shared, "exchange-rates", "list-pair", from, to)))
	})
}

func (s *ExchangeRatesSuite) TestUpdate() {
	shared := s.env.shared

	s.Run("update takes the JSON body from stdin and the change is visible", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")

		res := s.runWith(shared, cliInput{stdin: `{"rate":"1.75"}`}, "exchange-rates", "update", id)

		s.equalDecimal("1.75", s.str(s.requireJSON(res), "data", "attributes", "rate"))
		s.equalDecimal("1.75", s.str(s.rate(shared, id), "rate"))
	})

	s.Run("update of a get response needs stripping to the update schema", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")
		got := s.requireJSON(s.run(shared, "exchange-rates", "get", id))

		attributes, err := json.Marshal(s.field(got, "data", "attributes"))
		s.Require().NoError(err)

		res := s.runWith(shared, cliInput{stdin: string(attributes)}, "exchange-rates", "update", id)

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: created_at, `+
			`from_currency_code, from_currency_decimal_places, from_currency_id, from_currency_name, from_currency_symbol, `+
			`to_currency_code, to_currency_decimal_places, to_currency_id, to_currency_name, to_currency_symbol, `+
			`updated_at$`)
		s.equalDecimal("1.5", s.str(s.rate(shared, id), "rate"), "the rate must be unchanged")
	})

	s.Run("update of an unknown id is not found", func() {
		res := s.runWith(shared, cliInput{stdin: `{"rate":"1"}`}, "exchange-rates", "update", unknownID)

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: `)
	})
}

func (s *ExchangeRatesSuite) TestDelete() {
	shared := s.env.shared

	s.Run("delete removes the rate by id and prints nothing", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")

		res := s.run(shared, "exchange-rates", "delete", id)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.rate(shared, id), "the rate must be deleted")
	})

	s.Run("delete of an unknown id is not found", func() {
		s.requireFailure(s.run(shared, "exchange-rates", "delete", unknownID), 1,
			`(?m)^error: firefly api: not found: `)
	})
}

func (s *ExchangeRatesSuite) TestDeletePair() {
	s.Run("delete-pair removes every rate of the own pair and prints nothing", func() {
		from, to := s.pair(s.env.shared)
		s.storeRate(s.env.shared, from, to, "2026-03-01", "1.5")
		s.storeRate(s.env.shared, from, to, "2026-03-02", "1.6")

		res := s.run(s.env.shared, "exchange-rates", "delete-pair", from, to)

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Empty(s.pairRates(s.env.shared, from, to), "no rate must remain for the pair")
	})
}

// TestOnDate covers the three operations on {from}/{to}/{date}. They find the rate of the pair on that date only on
// PostgreSQL: Firefly III 6.7.23 looks it up with `where('date', 'Y-m-d')`, which never matches the 'Y-m-d H:i:s' text
// that SQLite stores. The harness runs PostgreSQL for this reason.
func (s *ExchangeRatesSuite) TestOnDate() {
	shared := s.env.shared

	s.Run("get-on-date prints the rate of the pair on the date", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")
		s.storeRate(shared, from, to, "2026-03-02", "1.6")

		rate := s.requireJSON(s.run(shared, "exchange-rates", "get-on-date", from, to, "2026-03-01"))

		s.Equal(id, s.str(rate, "data", "id"))
		s.Equal(from, s.str(rate, "data", "attributes", "from_currency_code"))
		s.Equal(to, s.str(rate, "data", "attributes", "to_currency_code"))
		s.True(strings.HasPrefix(s.str(rate, "data", "attributes", "date"), "2026-03-01"))
		s.equalDecimal("1.5", s.str(rate, "data", "attributes", "rate"))
	})

	s.Run("get-on-date of a date without a rate is not found", func() {
		from, to := s.pair(shared)
		s.storeRate(shared, from, to, "2026-03-01", "1.5")

		res := s.run(shared, "exchange-rates", "get-on-date", from, to, "2026-03-05")

		s.requireFailure(res, 1, `(?m)^error: firefly api: not found: Resource not found$`)
	})

	s.Run("update-on-date takes the JSON body from stdin and the change is visible", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")

		res := s.runWith(shared, cliInput{stdin: `{"rate":"1.75"}`}, "exchange-rates", "update-on-date", from, to,
			"2026-03-01")

		updated := s.requireJSON(res)
		s.Equal(id, s.str(updated, "data", "id"))
		s.equalDecimal("1.75", s.str(updated, "data", "attributes", "rate"))
		s.equalDecimal("1.75", s.str(s.rate(shared, id), "rate"))
	})

	s.Run("update-on-date rejects an unknown body field with exit code 2", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")

		res := s.runWith(shared, cliInput{stdin: `{"rate":"1.75","date":"2026-03-02"}`}, "exchange-rates",
			"update-on-date", from, to, "2026-03-01")

		s.requireFailure(res, 2, `(?m)^error: usage error: -: invalid request: unknown fields: date$`)
		s.equalDecimal("1.5", s.str(s.rate(shared, id), "rate"), "the rate must be unchanged")
	})

	s.Run("delete-on-date removes the rate of the pair on the date and prints nothing", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")
		kept := s.storeRate(shared, from, to, "2026-03-02", "1.6")

		res := s.run(shared, "exchange-rates", "delete-on-date", from, to, "2026-03-01")

		s.Require().Zero(res.exitCode, res.stderr)
		s.Empty(res.stdout)
		s.Nil(s.rate(shared, id), "the rate on the date must be deleted")
		s.NotNil(s.rate(shared, kept), "the rate on another date must remain")
	})

	// The server would read February 30 as March 2 and change the rate of that day.
	s.Run("a day that does not exist is a usage error and changes no rate", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-02", "1.5")

		for verb, in := range map[string]struct {
			args []string
			body string
		}{
			"get-on-date":    {[]string{from, to, "2026-02-30"}, ""},
			"delete-on-date": {[]string{from, to, "2026-02-30"}, ""},
			"update-on-date": {[]string{from, to, "2026-02-30"}, `{"rate":"9"}`},
			"store-by-date":  {[]string{"2026-02-30"}, `{"from":"` + from + `","rates":{"` + to + `":"9"}}`},
		} {
			res := s.runWith(shared, cliInput{stdin: in.body}, append([]string{"exchange-rates", verb}, in.args...)...)

			s.requireUsage(res, "error: usage error: exchange-rates "+verb+
				`: <date>: invalid value "2026-02-30", this day does not exist`)
		}

		for _, date := range []string{" 2026-02-30", "2026-02-30T10:00:00+01:00", "2026-02-30Z"} {
			res := s.run(shared, "exchange-rates", "delete-on-date", from, to, date)

			s.requireUsage(res, `error: usage error: exchange-rates delete-on-date: <date>: invalid value "`+date+
				`", this day does not exist`)
		}

		s.equalDecimal("1.5", s.str(s.rate(shared, id), "rate"), "the rate of 2026-03-02 must be unchanged")
	})

	s.Run("delete-on-date --batch reports a day that does not exist as invalid and sends the other lines", func() {
		from, to := s.pair(shared)
		id := s.storeRate(shared, from, to, "2026-03-01", "1.5")
		kept := s.storeRate(shared, from, to, "2026-03-02", "1.6")
		line := func(date string) string {
			return s.jsonBody(map[string]any{"path": map[string]string{"from": from, "to": to, "date": date}}) + "\n"
		}

		res := s.runWith(shared, cliInput{stdin: line("2026-02-30") + line("2026-03-01")}, "exchange-rates",
			"delete-on-date", "--batch")

		s.Require().Equal(1, res.exitCode, res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2)
		s.Equal("invalid", lines[0].Result)
		s.Equal(`path date: invalid value "2026-02-30", this day does not exist`, lines[0].Error)
		s.Equal("ok", lines[1].Result)
		s.Nil(s.rate(shared, id), "the rate of the valid line must be deleted")
		s.NotNil(s.rate(shared, kept), "the rate of 2026-03-02 must remain")
	})
}
