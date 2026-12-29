//go:build e2e

package e2e_test

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
)

const (
	// defaultPage is the number of entries on a page of Firefly III without `--limit`.
	defaultPage = 50
	// manyEntries is the number of entries of the long lists of [AllPagesSuite]: more than one page of [defaultPage].
	manyEntries = 55
	// manySplits is the number of splits of the manyEntries transactions of [allPagesBase.storeSplit], whose sizes
	// repeat 1, 2 and 3.
	manySplits = 18*(1+2+3) + 1
	// singleTags is the number of tags of every transaction of [allPagesBase.storeSingle].
	singleTags = 3
	// smallSplits is the number of splits of the account small. Each has smallTags tags and smallAttachments attachments.
	smallSplits, smallTags, smallAttachments = 5, 2, 3
	// pageDay is the date of most transactions of the suite, so that their order does not follow from the date. Only
	// the transactions of [allPagesBase.storeSingle] after the first defaultPage are on nextDay.
	pageDay = "2026-03-01"
	nextDay = "2026-03-02"
	// splitList is the name of the list of [allPagesBase.longLists] whose transactions have several splits.
	splitList = "transactions with splits"
)

// AllPagesSuite covers `--all`, which reads all pages of a list. It uses an instance of its own, because it checks
// totals and lists of more than one page. [AllPagesSuite.SetupSuite] creates all objects; the tests only read them.
type AllPagesSuite struct {
	allPagesBase
}

// allPagesBase has the lists of more than one page, the functions that create their objects, and the checks.
type allPagesBase struct {
	groupSuite

	// own is the instance that has the lists.
	own *firefly
	// single is the account of manyEntries transactions of one split with singleTags tags each, split the account of
	// manyEntries transactions with manySplits splits, small the account of three transactions, the first with three
	// splits, all with smallTags tags and smallAttachments attachments.
	single, split, small string
	// marker is in every account name of the suite. singleMarker, splitMarker and smallMarker are in the descriptions of
	// the transactions of these accounts, and splitTag is the tag of those of split.
	marker, singleMarker, splitMarker, smallMarker, splitTag string
}

// prepare sets the instance f that gets the lists, and the unique texts in their entries.
func (s *allPagesBase) prepare(f *firefly) {
	s.own = f
	s.marker = "e2eall" + randomSuffix()
	s.singleMarker, s.splitMarker, s.smallMarker = "single"+s.marker, "split"+s.marker, "small"+s.marker
	s.splitTag = "tag" + s.splitMarker
}

func (s *AllPagesSuite) SetupSuite() {
	s.groupSuite.SetupSuite()
	s.prepare(s.env.fresh(s.T()))

	categories := make([]any, 0, manyEntries)
	for range manyEntries {
		categories = append(categories, map[string]string{"name": newCategoryName()})
	}
	s.storeBatch("categories", categories)
	s.single, s.split, s.small = s.storeNamed(s.singleMarker), s.storeNamed(s.splitMarker), s.storeNamed(s.smallMarker)
	s.storeSingle()
	s.storeSplit()
	s.storeBatch("transactions", []any{
		s.withdrawals(s.small, s.smallMarker, pageDay, 3, "a"+s.marker, "b"+s.marker),
		s.withdrawals(s.small, s.smallMarker, pageDay, 1, "a"+s.marker, "b"+s.marker),
		s.withdrawals(s.small, s.smallMarker, pageDay, 1, "a"+s.marker, "b"+s.marker),
	})
	s.storeAttachments()
}

// storeBatch creates bodies with one run of `ff3 group store --batch`, which is much faster than one run or request for
// each, and requires that every line is ok.
func (s *allPagesBase) storeBatch(group string, bodies []any) {
	s.T().Helper()

	var stdin strings.Builder
	for _, body := range bodies {
		stdin.WriteString(s.jsonBody(map[string]any{"body": body}) + "\n")
	}
	res := s.runWith(s.own, cliInput{stdin: stdin.String()}, group, "store", "--batch")
	s.Require().Zero(res.exitCode, "%s store --batch:\n%s\nstderr:\n%s", group, res.stdout, res.stderr)
	s.Require().Len(s.batch(res), len(bodies))
}

// storeNamed creates an asset account with name in its name and returns its id.
func (s *allPagesBase) storeNamed(name string) string {
	s.T().Helper()

	return s.str(s.apiStore(s.own, "/v1/accounts", assetAccount("e2e "+name)), "id")
}

// storeSingle creates the transactions of the account single: the first defaultPage on pageDay, the others on nextDay.
func (s *allPagesBase) storeSingle() {
	s.T().Helper()

	tags := make([]string, 0, singleTags)
	for i := range singleTags {
		tags = append(tags, "tag"+strconv.Itoa(i)+s.singleMarker)
	}
	bodies := make([]any, 0, manyEntries)
	for i := range manyEntries {
		date := pageDay
		if i >= defaultPage {
			date = nextDay
		}
		bodies = append(bodies, s.withdrawals(s.single, s.singleMarker, date, 1, tags...))
	}
	s.storeBatch("transactions", bodies)
}

// storeSplit creates the transactions of the account split with 1, 2, 3, 1, ... splits.
func (s *allPagesBase) storeSplit() {
	s.T().Helper()

	bodies := make([]any, 0, manyEntries)
	for i := range manyEntries {
		bodies = append(bodies, s.withdrawals(s.split, s.splitMarker, pageDay, 1+i%3, s.splitTag))
	}
	s.storeBatch("transactions", bodies)
}

// storeAttachments creates smallAttachments attachments without content for every split of the account small.
func (s *allPagesBase) storeAttachments() {
	s.T().Helper()

	splits := s.splitIDs(s.items(s.requireJSON(s.run(s.own, "accounts", "list-transaction", s.small)), "data"))
	s.requireUnique(splits, smallSplits)
	bodies := make([]any, 0, smallSplits*smallAttachments)
	for _, id := range splits {
		for i := range smallAttachments {
			bodies = append(bodies, map[string]string{
				"filename": "e2e-" + strconv.Itoa(i) + ".txt", "attachable_type": "TransactionJournal", "attachable_id": id,
			})
		}
	}
	s.storeBatch("attachments", bodies)
}

// withdrawals returns the body of a transaction of splits withdrawals of 1 on date from the account source, whose
// descriptions contain marker, each with tags.
func (s *allPagesBase) withdrawals(source, marker, date string, splits int, tags ...string) map[string]any {
	s.T().Helper()

	list := make([]any, 0, splits)
	for i := range splits {
		list = append(list, map[string]any{
			"type": "withdrawal", "description": "e2e " + marker + " " + strconv.Itoa(i), "date": date, "amount": "1",
			"source_id": source, "destination_name": "e2e shop", "tags": tags,
		})
	}
	body := map[string]any{"transactions": list}
	if splits > 1 {
		body["group_title"] = "e2e " + marker
	}

	return body
}

// pagedList is a list of the instance of the suite.
type pagedList struct {
	// args are the arguments of the command.
	args []string
	// entries is the number of entries, splits the number of their splits, zero if they are no transactions.
	entries, splits int
	// total is the number that the server gives as the total.
	total int
}

// with returns the arguments of the command, followed by flags.
func (l *pagedList) with(flags ...string) []string {
	return append(slices.Clone(l.args), flags...)
}

// accountList is the list of the transactions of the account id.
func accountList(id string, entries, splits int) pagedList {
	return pagedList{args: []string{"accounts", "list-transaction", id}, entries: entries, splits: splits, total: splits}
}

// searchList is the result of the search for query.
func searchList(query string, entries, splits, total int) pagedList {
	return pagedList{
		args: []string{"search", "transactions", "--query", query}, entries: entries, splits: splits, total: total,
	}
}

// longLists are the lists of the suite that have more than one page. The server counts their entries in different ways:
//   - Transactions are counted and divided into pages by split, so the parts of one can be on two pages.
//   - A search with an operator such as tag_is counts and divides whole transactions.
//   - A search with has_any_tag counts every tag of a split, so the same split can be on two pages. has_attachments
//     counts the attachments in the same way, see [AllPagesSuite.TestRows].
func (s *allPagesBase) longLists() map[string]pagedList {
	return map[string]pagedList{
		"categories":                  {args: []string{"categories", "list"}, entries: manyEntries, total: manyEntries},
		"transactions without splits": accountList(s.single, manyEntries, manyEntries),
		splitList:                     accountList(s.split, manyEntries, manySplits),
		"transactions of a period": {
			args:    []string{"transactions", "list", "--start", pageDay, "--end", pageDay},
			entries: defaultPage + manyEntries + 3, splits: defaultPage + manySplits + 5, total: defaultPage + manySplits + 5,
		},
		"a search that counts splits": searchList(s.splitMarker, manyEntries, manySplits, manySplits),
		"a search that counts transactions": searchList("tag_is:"+s.splitTag, manyEntries, manySplits,
			manyEntries),
		"a search that counts tags": searchList(s.singleMarker+" has_any_tag:true", manyEntries, manyEntries,
			manyEntries*singleTags),
	}
}

// page returns page number of list in the default size, read with `--page`.
func (s *allPagesBase) page(list pagedList, number int) any {
	s.T().Helper()

	return s.requireJSON(s.run(s.own, list.with("--page", strconv.Itoa(number))...))
}

// number returns the number name of meta.pagination in doc.
func (s *allPagesBase) number(doc any, name string) int {
	s.T().Helper()

	value, ok := s.field(doc, "meta", "pagination", name).(json.Number)
	s.Require().True(ok, "%s is not a number: %v", name, s.field(doc, "meta"))
	number, err := strconv.Atoi(value.String())
	s.Require().NoError(err)

	return number
}

// splitIDs returns the journal ids of the splits of the transactions items.
func (s *allPagesBase) splitIDs(items []any) []string {
	s.T().Helper()

	var ids []string
	for _, item := range items {
		for _, split := range s.items(item, "attributes", "transactions") {
			ids = append(ids, s.str(split, "transaction_journal_id"))
		}
	}

	return ids
}

// requireUnique requires that ids has count elements, each once.
func (s *allPagesBase) requireUnique(ids []string, count int) {
	s.T().Helper()

	s.Require().Len(slices.Compact(slices.Sorted(slices.Values(ids))), len(ids), "an id is there twice: %v", ids)
	s.Require().Len(ids, count, "ids: %v", ids)
}

// requireWhole requires that the run printed the whole list and nothing on stderr. The document must be the one that
// the server gives for a page that is large enough for the list, apart from per_page and the links.
func (s *allPagesBase) requireWhole(res dockerResult, list pagedList) {
	s.T().Helper()

	doc := s.requireJSON(res)
	s.Empty(res.stderr)
	items := s.items(doc, "data")
	s.requireUnique(s.ids(items), list.entries)
	if list.splits > 0 {
		s.requireUnique(s.splitIDs(items), list.splits)
	}

	want := s.requireJSON(s.run(s.own, list.with("--limit", "1000")...))
	s.Equal(s.items(want, "data"), items, "the entries must be those of one large page, in its order")
	s.Equal(list.total, s.number(doc, "total"))
	s.Equal(list.entries, s.number(doc, "count"), "count is the number of entries in data")
	s.Equal(1, s.number(doc, "current_page"))
	s.Equal(1, s.number(doc, "total_pages"))
	s.GreaterOrEqual(s.number(doc, "per_page"), list.total, "everything must fit on the only page")
	s.NotContains(res.stdout, "page=2", "there is no link to another page")
}

// TestLists first checks that the server cuts the list off, so that a run without `--all` could not pass. The list
// splitList is left out, because [ListsSuite.TestAll] reads it.
func (s *AllPagesSuite) TestLists() {
	lists := s.longLists()
	delete(lists, splitList)
	for name, list := range lists {
		s.Run(name, func() {
			first := s.page(list, 1)
			s.Require().Equal(defaultPage, s.number(first, "per_page"))
			s.Require().Equal(list.total, s.number(first, "total"))
			s.Require().Greater(s.number(first, "total_pages"), 1)
			s.Require().Less(len(s.items(first, "data")), list.entries)

			s.requireWhole(s.run(s.own, list.with(allFlag)...), list)
		})
	}
}

// TestPageBoundary checks what the server does with a transaction that does not fit on a page, and that `--all` puts it
// together. If Firefly III changes that, the first requirements fail.
func (s *AllPagesSuite) TestPageBoundary() {
	s.Run("the parts of a transaction on two pages become one entry", func() {
		list := accountList(s.split, manyEntries, manySplits)
		first, second := s.items(s.page(list, 1), "data"), s.items(s.page(list, 2), "data")
		last := first[len(first)-1]
		id := s.str(last, "id")
		s.Require().Equal(id, s.str(second[0], "id"), "a transaction must be on both pages")
		parts := append(s.splitIDs([]any{last}), s.splitIDs(second[:1])...)
		s.requireUnique(parts, 3)

		items := s.items(s.requireJSON(s.run(s.own, list.with(allFlag)...)), "data")

		at := slices.Index(s.ids(items), id)
		s.Require().NotEqual(-1, at, "transaction %s is missing", id)
		s.Equal(parts, s.splitIDs(items[at:at+1]))
	})

	s.Run("a split that is on two pages is printed once", func() {
		list := searchList(s.singleMarker+" has_any_tag:true", manyEntries, manyEntries, manyEntries*singleTags)
		first, second := s.items(s.page(list, 1), "data"), s.items(s.page(list, 2), "data")
		last := first[len(first)-1:]
		s.Require().Equal(s.splitIDs(last), s.splitIDs(second[:1]), "a split must be on both pages")

		items := s.items(s.requireJSON(s.run(s.own, list.with(allFlag)...)), "data")

		s.requireUnique(s.splitIDs(items), manyEntries)
	})

	s.Run("pages of one split", func() {
		list := accountList(s.small, 3, 5)

		s.requireWhole(s.run(s.own, list.with(allFlag, "--limit", "1")...), list)
	})
}

// TestRows covers the searches that count a split once for each of its tags or attachments. All splits have the same
// date, and each has more rows than some of the pages, so it is on up to six pages.
func (s *AllPagesSuite) TestRows() {
	for name, list := range map[string]pagedList{
		"attachments": searchList(s.smallMarker+" has_attachments:true", 3, smallSplits, smallSplits*smallAttachments),
		"tags and attachments": searchList(s.smallMarker+" has_any_tag:true has_attachments:true", 3, smallSplits,
			smallSplits*smallTags*smallAttachments),
	} {
		s.Run(name, func() {
			first := s.requireJSON(s.run(s.own, list.with("--limit", "2")...))
			second := s.requireJSON(s.run(s.own, list.with("--limit", "2", "--page", "2")...))
			s.Require().Equal(list.total, s.number(first, "total"))
			// Both rows of the first page are of the same split, which has more of them.
			split := s.splitIDs(s.items(first, "data"))
			s.requireUnique(split, 1)
			s.Require().Contains(s.splitIDs(s.items(second, "data")), split[0], "a split must be on both pages")

			for _, limit := range []string{"1", "2", "4", "5", "7"} {
				s.requireWhole(s.run(s.own, list.with(allFlag, "--limit", limit)...), list)
			}
		})
	}
}

func (s *AllPagesSuite) TestFlags() {
	list := accountList(s.split, manyEntries, manySplits)

	for name, args := range map[string][]string{
		"--read-only allows it":                      {readOnlyFlag, "accounts", "list-transaction", s.split, allFlag},
		"a limit that is larger than the list":       {"accounts", "list-transaction", "--limit", "1000", allFlag, s.split},
		"a limit that splits several of the entries": {"accounts", "list-transaction", "--limit", "7", allFlag, s.split},
		"a limit that is the number of all the splits": {
			"accounts", "list-transaction", "--limit", strconv.Itoa(manySplits), allFlag, s.split,
		},
	} {
		s.Run(name, func() {
			s.requireWhole(s.run(s.own, args...), list)
		})
	}

	s.Run("--limit is the size of the pages that are read", func() {
		res := s.run(s.own, "--log-level", "debug", "categories", "list", "--limit", "20", allFlag)

		s.Len(s.items(s.requireJSON(res), "data"), manyEntries)
		s.Equal(3, strings.Count(res.stderr, `msg="firefly api call"`), "requests for %d entries:\n%s", manyEntries,
			res.stderr)
	})

	s.Run("an empty list", func() {
		s.requireWhole(s.run(s.own, "search", "transactions", "--query", "no"+s.marker, allFlag),
			searchList("no"+s.marker, 0, 0, 0))
	})

	// 6.7.23 ignores --page here, but it also ignores --limit and always answers with the whole list as one page. The
	// balances of the entries have the time of the request, so only the ids are compared.
	s.Run("search accounts is complete without --all", func() {
		res := s.run(s.own, "search", "accounts", "--query", s.marker, "--field", "name")

		doc := s.requireJSON(res)
		s.Empty(res.stderr)
		s.ElementsMatch([]string{s.single, s.split, s.small}, s.ids(s.items(doc, "data")))
		s.Equal(3, s.number(doc, "total"))
		s.Equal(1, s.number(doc, "total_pages"))
	})
}

// cutOff is the message of the warning about a list that has more entries than the answer.
const cutOff = "list is cut off"

// requireCutOff requires that res has one warning about a cut-off list on stderr and nothing else there. shown is a
// regular expression.
func (s *allPagesBase) requireCutOff(res dockerResult, shown string, total int) {
	s.T().Helper()

	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	s.Require().Equal(1, strings.Count(res.stderr, "\n"), "one line on stderr:\n%s", res.stderr)
	s.Regexp(` level=WARN msg="`+cutOff+`" .*\bshown=`+shown+` total=`+strconv.Itoa(total)+`\b`, res.stderr)
	s.Contains(res.stderr, allFlag, "the warning must name the way out")
}

func (s *AllPagesSuite) TestWarning() {
	for name, list := range s.longLists() {
		s.Run("a list that is cut off: "+name, func() {
			// shown has the unit of total, otherwise it can be larger than total. For the search that counts tags the
			// server does not tell how many of them are in the answer.
			shown := strconv.Itoa(defaultPage)
			if list.total > list.splits && list.splits > 0 {
				shown = `\d+`
			}

			res := s.run(s.own, list.args...)

			s.requireCutOff(res, shown, list.total)
			page := s.run(s.own, list.with("--page", "1")...)
			s.Require().Zero(page.exitCode, page.stderr)
			s.Equal(page.stdout, res.stdout, "stdout must stay as the server has sent it")
		})
	}

	for name, list := range map[string]pagedList{
		"categories": {args: []string{"categories", "list"}, total: manyEntries},
		"splits":     accountList(s.split, manyEntries, manySplits),
	} {
		s.Run("a list that is cut off by --limit: "+name, func() {
			res := s.run(s.own, list.with("--limit", "10")...)

			s.requireCutOff(res, "10", list.total)
			page := s.run(s.own, list.with("--limit", "10", "--page", "1")...)
			s.Require().Zero(page.exitCode, page.stderr)
			s.Equal(page.stdout, res.stdout, "stdout must stay as the server has sent it")
		})
	}
}

func (s *AllPagesSuite) TestNoWarning() {
	period := []string{"accounts", "list-transaction", s.single, "--start", "2026-02-01", "--end", pageDay}

	s.Run("a list that fills one page exactly is complete", func() {
		res := s.run(s.own, period...)

		doc := s.requireJSON(res)
		s.Empty(res.stderr)
		s.Equal(defaultPage, s.number(doc, "total"))
		s.Equal(1, s.number(doc, "total_pages"))
		s.Len(s.items(doc, "data"), defaultPage)
	})

	for name, args := range map[string][]string{
		"with --limit of exactly all splits": {
			"accounts", "list-transaction", s.small, "--limit", strconv.Itoa(smallSplits),
		},
		"a complete list with splits":        {"accounts", "list-transaction", s.small},
		"a complete search":                  {"search", "transactions", "--query", s.smallMarker},
		"a complete search that counts tags": {"search", "transactions", "--query", s.smallMarker + " has_any_tag:true"},
		"a complete search for a tag":        {"search", "transactions", "--query", "tag_is:a" + s.marker},
		"an empty search":                    {"search", "transactions", "--query", "no" + s.marker},
		"a list without pages":               {"search", "accounts", "--query", s.marker, "--field", "name"},
	} {
		s.Run(name, func() {
			res := s.run(s.own, args...)

			s.requireJSON(res)
			s.Empty(res.stderr)
		})
	}

	s.Run("with --batch", func() {
		res := s.runWith(s.own, cliInput{stdin: "{}\n" + `{"query":{"limit":10}}` + "\n"}, "categories", "list", "--batch")

		s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
		s.Empty(res.stderr)
		lines := s.batch(res)
		s.Require().Len(lines, 2)
		for i, size := range []int{defaultPage, 10} {
			body := s.decodeJSON(lines[i].Body)
			s.Len(s.items(body, "data"), size)
			s.Equal(size, s.number(body, "count"))
			s.Equal(manyEntries, s.number(body, "total"))
			s.Greater(s.number(body, "total_pages"), 1)
		}
	})
}
