//go:build e2e

package e2e_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

const (
	envFireflyImage  = "E2E_FIREFLY_IMAGE"
	envPostgresImage = "E2E_POSTGRES_IMAGE"

	// fireflyScript starts, bootstraps and removes an instance. `make firefly-up` runs the same script, so local
	// instances and the ones of the tests are set up alike.
	fireflyScript = "firefly/firefly.sh"

	// fireflyStartTimeout covers pulling both images on a fresh runner, the start-up of PostgreSQL and Firefly III,
	// and the bootstrap. A local start with the images present takes about 9 seconds.
	fireflyStartTimeout = 5 * time.Minute

	// fireflyDBSuffix makes the name of the PostgreSQL container of an instance from the instance name, as
	// fireflyScript does.
	fireflyDBSuffix = "-db"

	// fireflyLogLines is the number of lines of the Firefly III and the PostgreSQL log printed for a failed test.
	fireflyLogLines = "200"

	fireflyMediaType = "application/vnd.api+json"
	httpTimeout      = 30 * time.Second

	// specOperations is the number of operations in the Firefly III API spec 6.7.8; the server serves all of them
	// but those in [notServed].
	specOperations = 244
)

// firefly is a running Firefly III instance with an owner account and its personal access token.
type firefly struct {
	// name is the container name, also the host name on the test network.
	name string
	// networkURL is the base URL for containers on the test network, such as that of [imageProgram].
	networkURL string
	// hostURL is the base URL for the test process and [binaryProgram], on a port published on 127.0.0.1.
	hostURL string
	// token is a personal access token of the owner.
	token string
	// cronToken is the STATIC_CRON_TOKEN of the instance, the path parameter of GET /api/v1/cron/{cliToken}.
	cronToken string
}

// cliEnv returns the environment variables that point ff3 at the instance under url, one of its two base URLs.
func (f *firefly) cliEnv(url string) map[string]string {
	return map[string]string{"FIREFLY_URL": url, "FIREFLY_TOKEN": f.token}
}

// routes returns the API routes the instance serves, one "METHOD /v1/path" per route, sorted in byte order and with
// the parameter names of the server, as printed by `firefly.sh routes`.
func (f *firefly) routes(t *testing.T) []string {
	t.Helper()

	res, err := execute(t.Context(), dockerTimeout, "", "bash", fireflyScript, "routes", "--name", f.name)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "list the routes of Firefly III %s:\n%s", f.name, res.stderr)

	var routes []string
	for line := range strings.Lines(res.stdout) {
		routes = append(routes, strings.TrimSuffix(line, "\n"))
	}

	return routes
}

// routeParams are the parameters of one API route, as the server's code reads them.
type routeParams struct {
	// Method and Path are the route, the path as /v1/path with the parameter names of the server.
	Method string `json:"method"`
	Path   string `json:"path"`
	// Action is the controller method, as <controller>@<method>.
	Action string `json:"action"`
	// Keys are the sorted query and body keys that the action and its request classes read.
	Keys []string `json:"keys"`
}

// params returns the parameters of every API route of the instance whose controller method exists, as printed by
// `firefly.sh params`.
func (f *firefly) params(t *testing.T) []routeParams {
	t.Helper()

	res, err := execute(t.Context(), dockerTimeout, "", "bash", fireflyScript, "params", "--name", f.name)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "list the route parameters of Firefly III %s:\n%s", f.name, res.stderr)

	var params []routeParams
	for line := range strings.Lines(res.stdout) {
		var route routeParams
		require.NoError(t, json.Unmarshal([]byte(line), &route), "decode %s", line)
		params = append(params, route)
	}

	return params
}

// operators returns the names of the search operators the instance knows, aliases included, sorted in byte order, as
// printed by `firefly.sh operators`.
func (f *firefly) operators(t *testing.T) []string {
	t.Helper()

	res, err := execute(t.Context(), dockerTimeout, "", "bash", fireflyScript, "operators", "--name", f.name)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "list the search operators of Firefly III %s:\n%s", f.name, res.stderr)

	return strings.Fields(res.stdout)
}

// page returns the HTML of the page path of the web interface as the owner sees it, as printed by `firefly.sh page`.
func (f *firefly) page(t *testing.T, path string) string {
	t.Helper()

	res, err := execute(t.Context(), dockerTimeout, "", "bash", fireflyScript, "page", "--name", f.name, "--path", path)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "read the page %s of Firefly III %s:\n%s", path, f.name, res.stderr)

	return res.stdout
}

// fireflyEnv is the Firefly III setup of one test run: a docker network, the instance that the suites share, and the
// form of ff3 that they run.
type fireflyEnv struct {
	network string
	shared  *firefly
	program program
}

// newFireflyEnv creates the test network and starts the shared instance on it; both are removed when t ends. The suites
// run ff3 as prog. It fails before the start if there is no ff3 to test.
func newFireflyEnv(t *testing.T, prog program) *fireflyEnv {
	t.Helper()

	prog.requireThere(t)
	env := &fireflyEnv{network: "fireflyiii-cli-e2e-" + randomSuffix(), program: prog}
	mustDocker(t, "network", "create", "--label", e2eLabel, env.network)
	t.Cleanup(func() {
		res, err := docker(context.WithoutCancel(t.Context()), "network", "rm", env.network)
		if err != nil || res.exitCode != 0 {
			t.Errorf("remove network %s: %v %s", env.network, err, res.stderr)
		}
	})
	env.shared = env.start(t)

	return env
}

// fresh starts an instance of its own for t, for tests that change global state such as users or a data purge.
// The instance is removed when t ends.
func (e *fireflyEnv) fresh(t *testing.T) *firefly {
	t.Helper()

	return e.start(t)
}

// start starts and bootstraps an instance with its PostgreSQL container on the test network through fireflyScript.
// When t ends, the end of both container logs is printed if t failed, and both containers are removed.
func (e *fireflyEnv) start(t *testing.T) *firefly {
	t.Helper()

	name := e.network + "-" + randomSuffix()
	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		if t.Failed() {
			for _, container := range []string{name, name + fireflyDBSuffix} {
				logs, err := docker(ctx, "logs", "--tail", fireflyLogLines, container)
				t.Logf("container %s log (%v):\n%s%s", container, err, logs.stdout, logs.stderr)
			}
		}
		res, err := execute(ctx, dockerTimeout, "", "bash", fireflyScript, "down", "--name", name)
		if err != nil || res.exitCode != 0 {
			t.Errorf("remove Firefly III %s: %v %s", name, err, res.stderr)
		}
	})

	started := time.Now()
	res, err := execute(t.Context(), fireflyStartTimeout, "", "bash", fireflyScript, "up",
		"--image", setting(t, envFireflyImage), "--postgres-image", setting(t, envPostgresImage),
		"--name", name, "--network", e.network, "--label", e2eLabel)
	require.NoError(t, err)
	require.Zero(t, res.exitCode, "start Firefly III %s:\n%s", name, res.stderr)

	exports := map[string]string{}
	for line := range strings.Lines(res.stdout) {
		key, value, _ := strings.Cut(strings.TrimSpace(strings.TrimPrefix(line, "export ")), "=")
		exports[key] = value
	}
	ff := &firefly{
		name:       name,
		networkURL: "http://" + name + ":8080",
		hostURL:    exports["FIREFLY_URL"],
		token:      exports["FIREFLY_TOKEN"],
		cronToken:  exports["FIREFLY_CRON_TOKEN"],
	}
	require.NotEmpty(t, ff.hostURL, "no FIREFLY_URL in the output of %s: %s", fireflyScript, res.stdout)
	require.NotEmpty(t, ff.token, "no FIREFLY_TOKEN in the output of %s", fireflyScript)
	require.NotEmpty(t, ff.cronToken, "no FIREFLY_CRON_TOKEN in the output of %s", fireflyScript)
	// `make e2e-test` and `make contract-test` print this line from the test events also for a passing run; keep
	// "Firefly III ... ready at".
	t.Logf("Firefly III %s for %s ready at %s after %s", name, t.Name(), ff.hostURL,
		time.Since(started).Round(time.Millisecond))

	return ff
}

// randomSuffix returns a short random lower-case string for unique container and network names.
func randomSuffix() string {
	return strings.ToLower(rand.Text()[:10])
}

// FireflySuite checks the Firefly III setup itself; the command suites rely on it.
type FireflySuite struct {
	suite.Suite

	env    *fireflyEnv
	client *http.Client
}

func (s *FireflySuite) SetupSuite() {
	s.client = &http.Client{Timeout: httpTimeout}
}

// get sends GET baseURL+path from the test process with the token, empty for none, and returns the status code
// and body.
func (s *FireflySuite) get(baseURL, path, token string) (int, []byte) {
	s.T().Helper()

	req, err := http.NewRequestWithContext(s.T().Context(), http.MethodGet, baseURL+path, http.NoBody)
	s.Require().NoError(err)
	req.Header.Set("Accept", fireflyMediaType)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := s.client.Do(req)
	s.Require().NoError(err)
	body, err := io.ReadAll(resp.Body)
	s.Require().NoError(err)
	s.Require().NoError(resp.Body.Close())

	return resp.StatusCode, body
}

func (s *FireflySuite) TestAbout() {
	s.Run("the token authenticates against the host URL", func() {
		status, body := s.get(s.env.shared.hostURL, "/api/v1/about", s.env.shared.token)

		s.Require().Equal(http.StatusOK, status, string(body))
		var about struct {
			Data struct {
				Version string `json:"version"`
				Driver  string `json:"driver"`
			} `json:"data"`
		}
		s.Require().NoError(json.Unmarshal(body, &about))
		s.NotEmpty(about.Data.Version)
		s.Equal("pgsql", about.Data.Driver)
	})

	s.Run("a request without token is rejected", func() {
		status, body := s.get(s.env.shared.hostURL, "/api/v1/about", "")

		s.Equal(http.StatusUnauthorized, status, string(body))
	})
}

func (s *FireflySuite) TestRoutes() {
	s.Run("the shared instance lists its API routes, at least the spec operations", func() {
		routes := s.env.shared.routes(s.T())

		s.GreaterOrEqual(len(routes), specOperations-len(notServed()))
		s.True(slices.IsSorted(routes), "routes not sorted")
		s.Len(slices.Compact(slices.Clone(routes)), len(routes), "duplicate routes")
		for _, route := range routes {
			s.Regexp(`^(GET|POST|PUT|PATCH|DELETE) /v1/\S+$`, route)
		}
		s.Subset(routes, []string{
			"GET /v1/about",
			"GET /v1/accounts/{account}",
			"POST /v1/transactions",
			"GET /v1/cron/{cliToken}",
			"DELETE /v1/data/destroy",
		})
	})
}

func (s *FireflySuite) TestParams() {
	s.Run("the shared instance lists the parameters of its API routes", func() {
		params := s.env.shared.params(s.T())

		routes := make([]string, 0, len(params))
		keys := map[string][]string{}
		for _, route := range params {
			name := route.Method + " " + route.Path
			routes = append(routes, name)
			keys[name] = route.Keys
			s.NotEmpty(route.Action, "action of %s", name)
			for _, key := range route.Keys {
				s.Regexp(`^[a-z][a-z0-9_]*$`, key, "key of %s", name)
			}
		}
		s.Subset(s.env.shared.routes(s.T()), routes)
		s.Subset(keys["GET /v1/accounts/{account}/transactions"], []string{"start", "end", "types", "limit", "page"})
		s.NotContains(keys["GET /v1/accounts/{account}/transactions"], "type", "the server ignores type")
		s.Contains(keys["GET /v1/chart/account/overview"], "accounts", "a validation rule accounts.* is listed as accounts")
	})
}

func (s *FireflySuite) TestOperators() {
	s.Run("the shared instance lists its search operators with their aliases", func() {
		operators := s.env.shared.operators(s.T())

		s.True(slices.IsSorted(operators), "operators not sorted")
		for _, operator := range operators {
			s.Regexp(`^[a-z][a-z0-9_]*$`, operator)
		}
		s.Subset(operators, []string{"tag", "tag_is", "has_no_category", "destination_balance_is"})
	})
}

// TestFresh uses a fresh instance of its own, because the cron jobs change global state.
func (s *FireflySuite) TestFresh() {
	fresh := s.env.fresh(s.T())

	s.Run("a fresh instance is independent of the shared one", func() {
		status, body := s.get(fresh.hostURL, "/api/v1/about/user", fresh.token)
		s.Require().Equal(http.StatusOK, status, string(body))

		status, body = s.get(fresh.hostURL, "/api/v1/about/user", s.env.shared.token)
		s.Equal(http.StatusUnauthorized, status, string(body))
	})

	s.Run("the static cron token runs the cron jobs", func() {
		status, body := s.get(fresh.hostURL, "/api/v1/cron/"+fresh.cronToken, fresh.token)

		s.Require().Equal(http.StatusOK, status, string(body))
		// The body maps each job group to one result per user; the keys are snake case.
		var jobs map[string][]map[string]any
		s.Require().NoError(json.Unmarshal(body, &jobs))
		s.Contains(jobs, "recurring_transactions")
		for group, results := range jobs {
			for _, result := range results {
				s.Equal(false, result["job_errored"], "cron job group %s: %s", group, body)
			}
		}
	})

	s.Run("another cron token is rejected", func() {
		status, body := s.get(fresh.hostURL, "/api/v1/cron/"+strings.Repeat("x", len(fresh.cronToken)), fresh.token)

		s.Equal(http.StatusUnauthorized, status, string(body))
	})
}

// TestFirefly runs the end-to-end tests: the main journeys, with the container image as ff3. Each has a file of its
// own, journey-<name>_test.go.
func TestFirefly(t *testing.T) {
	env := newFireflyEnv(t, imageProgram{})

	t.Run("image", func(t *testing.T) {
		suite.Run(t, &ImageSuite{env: env})
	})
	t.Run("bookings", func(t *testing.T) {
		suite.Run(t, &BookingsSuite{env: env})
	})
	t.Run("entries", func(t *testing.T) {
		suite.Run(t, &EntriesSuite{env: env})
	})
	t.Run("planning", func(t *testing.T) {
		suite.Run(t, &PlanningSuite{env: env})
	})
	t.Run("lists", func(t *testing.T) {
		suite.Run(t, &ListsSuite{env: env})
	})
	t.Run("reports", func(t *testing.T) {
		suite.Run(t, &ReportsSuite{env: env})
	})
	t.Run("automation", func(t *testing.T) {
		suite.Run(t, &AutomationSuite{env: env})
	})
	t.Run("tools", func(t *testing.T) {
		suite.Run(t, &ToolsJourneySuite{env: env})
	})
	t.Run("config-file", func(t *testing.T) {
		suite.Run(t, &ConfigFileSuite{env: env})
	})
	t.Run("init", func(t *testing.T) {
		suite.Run(t, &InitSuite{env: env})
	})
}

// TestContract runs the contract tests, with ff3 as a program of this machine. It starts one Firefly III instance for
// the whole run and runs every suite that needs one against it. A suite that needs Firefly III gets the environment
// here.
func TestContract(t *testing.T) {
	env := newFireflyEnv(t, binaryProgram{})

	t.Run("Setup", func(t *testing.T) {
		suite.Run(t, &FireflySuite{env: env})
	})
	// The checks of the server against the contract are leaves of their own, which a run selects by name
	// (docs/firefly-iii-api.md, "Which check reports what").
	t.Run("spec-routes", func(t *testing.T) {
		drift := &DriftSuite{env: env}
		drift.SetT(t)
		drift.specRoutes()
	})
	t.Run("spec-params", func(t *testing.T) {
		drift := &DriftSuite{env: env}
		drift.SetT(t)
		drift.specParams()
	})
	t.Run("search-operators", func(t *testing.T) {
		drift := &DriftSuite{env: env}
		drift.SetT(t)
		drift.searchOperators()
	})
	// The flag belongs to operations of many groups, so it has a subtest of its own.
	t.Run("print-fields", func(t *testing.T) {
		suite.Run(t, &PrintFieldsSuite{env: env})
	})
	// So do the fields and flags that ff3 leaves out because the server ignores them.
	t.Run("no-effect", func(t *testing.T) {
		suite.Run(t, &NoEffectSuite{env: env})
	})
	t.Run("batch-example", func(t *testing.T) {
		suite.Run(t, &BatchExampleSuite{env: env})
	})
	// The dates in flags and arguments have one rule for all groups.
	t.Run("dates", func(t *testing.T) {
		suite.Run(t, &DatesSuite{env: env})
	})
	t.Run("all-pages", func(t *testing.T) {
		suite.Run(t, &AllPagesSuite{env: env})
	})
	// One subtest per command group, named exactly like the group (docs/development.md, "Writing contract tests").
	t.Run("about", func(t *testing.T) {
		suite.Run(t, &AboutSuite{env: env})
	})
	t.Run("configuration", func(t *testing.T) {
		suite.Run(t, &ConfigurationSuite{env: env})
	})
	t.Run("preferences", func(t *testing.T) {
		suite.Run(t, &PreferencesSuite{env: env})
	})
	t.Run("preferences-list", func(t *testing.T) {
		suite.Run(t, &PreferencesListSuite{env: env})
	})
	t.Run("notifications", func(t *testing.T) {
		suite.Run(t, &NotificationsSuite{env: env})
	})
	t.Run("currencies", func(t *testing.T) {
		suite.Run(t, &CurrenciesSuite{env: env})
	})
	t.Run("exchange-rates", func(t *testing.T) {
		suite.Run(t, &ExchangeRatesSuite{env: env})
	})
	t.Run("accounts", func(t *testing.T) {
		suite.Run(t, &AccountsSuite{env: env})
	})
	t.Run("transactions", func(t *testing.T) {
		suite.Run(t, &TransactionsSuite{env: env})
	})
	t.Run("transaction-journals", func(t *testing.T) {
		suite.Run(t, &TransactionJournalsSuite{env: env})
	})
	t.Run("batch", func(t *testing.T) {
		suite.Run(t, &BatchSuite{env: env})
	})
	t.Run("attachments", func(t *testing.T) {
		suite.Run(t, &AttachmentsSuite{env: env})
	})
	t.Run("categories", func(t *testing.T) {
		suite.Run(t, &CategoriesSuite{env: env})
	})
	t.Run("budgets", func(t *testing.T) {
		suite.Run(t, &BudgetsSuite{env: env})
	})
	t.Run("budget-limits", func(t *testing.T) {
		suite.Run(t, &BudgetLimitsSuite{env: env})
	})
	t.Run("available-budgets", func(t *testing.T) {
		suite.Run(t, &AvailableBudgetsSuite{env: env})
	})
	t.Run("bills", func(t *testing.T) {
		suite.Run(t, newBillsSuite(env))
	})
	t.Run("subscriptions", func(t *testing.T) {
		suite.Run(t, newSubscriptionsSuite(env))
	})
	t.Run("piggy-banks", func(t *testing.T) {
		suite.Run(t, &PiggyBanksSuite{env: env})
	})
	t.Run("object-groups", func(t *testing.T) {
		suite.Run(t, &ObjectGroupsSuite{env: env})
	})
	t.Run("recurrences", func(t *testing.T) {
		suite.Run(t, &RecurrencesSuite{env: env})
	})
	t.Run("rules", func(t *testing.T) {
		suite.Run(t, &RulesSuite{env: env})
	})
	t.Run("rule-groups", func(t *testing.T) {
		suite.Run(t, &RuleGroupsSuite{env: env})
	})
	t.Run("link-types", func(t *testing.T) {
		suite.Run(t, &LinkTypesSuite{env: env})
	})
	t.Run("transaction-links", func(t *testing.T) {
		suite.Run(t, &TransactionLinksSuite{env: env})
	})
	t.Run("tools", func(t *testing.T) {
		suite.Run(t, &ToolsSuite{env: env})
	})
	t.Run("search", func(t *testing.T) {
		suite.Run(t, &SearchSuite{env: env})
	})
	t.Run("autocomplete", func(t *testing.T) {
		suite.Run(t, &AutocompleteSuite{env: env})
	})
	t.Run("webhooks", func(t *testing.T) {
		suite.Run(t, &WebhooksSuite{env: env})
	})
	t.Run("tags", func(t *testing.T) {
		suite.Run(t, &TagsSuite{env: env})
	})
	t.Run("chart", func(t *testing.T) {
		suite.Run(t, &ChartSuite{env: env})
	})
	t.Run("insight", func(t *testing.T) {
		suite.Run(t, &InsightSuite{env: env})
	})
	t.Run("summary", func(t *testing.T) {
		suite.Run(t, &SummarySuite{env: env})
	})
	t.Run("user-groups", func(t *testing.T) {
		suite.Run(t, &UserGroupsSuite{env: env})
	})
	t.Run("users", func(t *testing.T) {
		suite.Run(t, &UsersSuite{env: env})
	})
	t.Run("cron", func(t *testing.T) {
		suite.Run(t, &CronSuite{env: env})
	})
	t.Run("release-notes", func(t *testing.T) {
		suite.Run(t, &ReleaseNotesSuite{env: env})
	})
	t.Run("data", func(t *testing.T) {
		suite.Run(t, &DataSuite{env: env})
	})
}
