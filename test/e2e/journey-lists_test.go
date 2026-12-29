//go:build e2e

package e2e_test

// ListsSuite reads lists: one that is longer than a page, and the result of a search.
type ListsSuite struct {
	allPagesBase
}

func (s *ListsSuite) SetupSuite() {
	s.groupSuite.SetupSuite()
	s.prepare(s.env.shared)
	s.split = s.storeNamed(s.splitMarker)
	s.storeSplit()
}

// TestAll first checks that the server cuts the list off, so that a run without `--all` could not pass.
func (s *ListsSuite) TestAll() {
	list := s.longLists()[splitList]

	s.Run(splitList, func() {
		first := s.page(list, 1)
		s.Require().Equal(defaultPage, s.number(first, "per_page"))
		s.Require().Equal(list.total, s.number(first, "total"))
		s.Require().Greater(s.number(first, "total_pages"), 1)
		s.Require().Less(len(s.items(first, "data")), list.entries)

		s.requireWhole(s.run(s.own, list.with(allFlag)...), list)
	})
}

func (s *ListsSuite) TestSearch() {
	shared := s.env.shared
	marker := newSearchMarker()
	account := s.storeAccount(shared)
	first, _ := s.storeMarkedTransaction(shared, account, marker, nil)
	second, _ := s.storeMarkedTransaction(shared, account, marker, nil)
	other, _ := s.storeMarkedTransaction(shared, account, newSearchMarker(), nil)

	s.Run("search transactions finds the own transactions by the marker in their descriptions", func() {
		found := s.ids(s.allPages(shared, "search", "transactions", "--query", marker))

		s.Subset(found, []string{first, second})
		s.NotContains(found, other, "a transaction without the marker must not be found")
	})
}
