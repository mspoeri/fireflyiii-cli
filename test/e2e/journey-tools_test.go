//go:build e2e

package e2e_test

import (
	"maps"
	"slices"
)

// ToolsJourneySuite covers one run of each command of the tools group that changes something, with its second run, and
// a dry run.
type ToolsJourneySuite struct {
	toolsBase
}

func (s *ToolsJourneySuite) TestEdit() {
	shared := s.env.shared

	s.Run("one run changes tags, category and note, and prints the old and the new values", func() {
		marker := newSearchMarker()
		keep, drop, add := marker+" keep", marker+" drop", marker+" add"
		category := "e2e category " + marker
		categoryID := s.str(s.apiStore(shared, "/v1/categories", s.jsonBody(map[string]string{"name": category})), "id")
		split := s.bookOne(shared, "2026-12-07", map[string]any{
			"description": `"quoted" <ü> & ` + marker, "tags": []string{keep, drop},
			"category_name": category + " old", "notes": "first\nsecond",
		})
		before := s.snapshot(shared, split.id)
		want := edits{
			keyTags:     {Old: texts(keep, drop), New: texts(keep, add)},
			keyCategory: {Old: category + " old", New: category},
			keyNotes:    {Old: "first\nsecond", New: "first\nsecond\n\nchecked"},
		}

		res := s.edit(shared, marker, "--add-tag", add, "--remove-tag", drop, "--category", category, "--append-note",
			"checked")

		s.requireEditLines(res, s.editLine("ok", split, want))
		s.requireEdited(shared, split.id, before, map[string]edits{split.journal: want})
		stored := s.items(s.apiData(shared, "/v1/transactions/"+split.id), "attributes", "transactions")[0]
		s.Equal(categoryID, s.str(stored, "category_id"), "the category that is there must be used")
	})
}

func (s *ToolsJourneySuite) TestEditDryRun() {
	shared := s.env.shared

	s.Run("a dry run prints the changes of the real run and changes nothing, and a second run is silent", func() {
		marker := newSearchMarker()
		tag, category := marker+" tag", marker+" category"
		flags := []string{"--add-tag", tag, "--category", category}
		oldest := s.bookOne(shared, "2026-12-05", map[string]any{"description": marker + " oldest"})
		done := s.bookOne(shared, "2026-12-06", map[string]any{
			"description": marker + " done", "tags": []string{tag}, "category_name": category + " old",
		})
		newest := s.bookGroup(shared, "2026-12-07", map[string]any{"description": marker + " one"},
			map[string]any{"description": "e2e other " + randomSuffix()}, map[string]any{"description": marker + " two"})
		added := edits{keyTags: {Old: texts(), New: texts(tag)}, keyCategory: {Old: nil, New: category}}
		changed := map[string]edits{
			oldest.journal: added, newest[0].journal: added, newest[2].journal: added,
			done.journal: {keyCategory: {Old: category + " old", New: category}},
		}
		splits := s.inSearchOrder(shared, marker, oldest, done, newest[0], newest[2])
		lines := func(result string) []string {
			out := make([]string, 0, len(splits))
			for _, split := range splits {
				out = append(out, s.editLine(result, split, changed[split.journal]))
			}

			return out
		}
		before := map[string]map[string]any{}
		for _, id := range []string{oldest.id, done.id, newest[0].id} {
			before[id] = s.snapshot(shared, id)
		}

		planned := s.requestsDuring(shared, func() {
			s.requireEditLines(s.edit(shared, marker, append([]string{dryRun}, flags...)...), lines("planned")...)
		})

		s.NotEmpty(planned, "the dry run reads")
		s.Empty(changing(planned), "the dry run must send no change")
		for id, snapshot := range before {
			s.Equal(snapshot, s.snapshot(shared, id), "transaction %s after the dry run", id)
		}
		s.NotContains(s.categories(shared), category)

		sent := s.requestsDuring(shared, func() {
			s.requireEditLines(s.edit(shared, marker, flags...), lines("ok")...)
		})

		s.ElementsMatch([]string{
			"PUT /api/v1/transactions/" + oldest.id, "PUT /api/v1/transactions/" + done.id,
			"PUT /api/v1/transactions/" + newest[0].id,
		}, changing(sent), "one request for each transaction")
		for id, snapshot := range before {
			want := maps.Clone(changed)
			maps.DeleteFunc(want, func(journal string, _ edits) bool {
				return !slices.ContainsFunc(splits, func(split ownTransaction) bool {
					return split.id == id && split.journal == journal
				})
			})
			s.requireEdited(shared, id, snapshot, want)
		}
		s.requireSilent(shared, marker, flags...)
	})
}

func (s *ToolsJourneySuite) TestLink() {
	shared := s.env.shared

	s.Run("the first transaction is the subject, in the output, in the link and in the web interface", func() {
		from, to := s.newPair(shared)

		s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)

		s.Equal([]string{refunds + " " + to.id}, s.shownLinks(shared, from.id))
		s.Equal([]string{"is (partially) refunded by " + from.id}, s.shownLinks(shared, to.id))
	})

	s.Run("a second run reports the link of the first one and creates nothing", func() {
		from, to := s.newPair(shared)
		id := s.requireLinked(shared, s.link(shared, refund, from.id, to.id), refund, refunds, from, to)

		res := s.link(shared, refund, from.id, to.id)

		s.requireLine(res, s.linkLine("unchanged", refund, refunds, from, to, id))
		s.Equal([]string{id}, s.journalLinks(shared, from.journal))
		s.Equal([]string{id}, s.journalLinks(shared, to.journal))
	})
}
