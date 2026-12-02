package main

import (
	"cmp"
	"slices"
	"strings"
)

// Views holds MR refs (or groupings of refs) per tab. The MR data itself is in Snapshot.MRs.
type Views struct {
	Mine      []string     `json:"mine"`
	Review    []string     `json:"review"`
	People    []PersonView `json:"people"`
	Topics    []TopicView  `json:"topics"`
	Claimable []string     `json:"claimable"`
}

type PersonMR struct {
	Ref      string `json:"ref"`
	State    string `json:"state"` // reviewState, or "REMOVED" when no longer reviewer
	Approved bool   `json:"approved"`
}

type PersonEvent struct {
	Event
	Ref string `json:"ref"`
}

type PersonView struct {
	User   string        `json:"user"`
	MRs    []PersonMR    `json:"mrs"`
	Events []PersonEvent `json:"events"`
}

type TopicView struct {
	Name   string         `json:"name"`
	Counts map[string]int `json:"counts"` // status key -> count
	MRs    []string       `json:"mrs"`
}

// actionOrder sorts MRs by what the owner can do next: ready first, drafts and merged last.
// It is separate from statusOrder (which decides the status of one MR).
var actionOrder = []string{"ready", "pipeline_failed", "conflict", "threads", "approval", "running", "unknown", "train", "draft", "merged"}

func sortOf(key string) int { return slices.Index(actionOrder, key) }

func byStatus(s *Snapshot) func(a, b string) int {
	return func(a, b string) int {
		ma, mb := s.MRs[a], s.MRs[b]
		return cmp.Or(cmp.Compare(ma.Status.Sort, mb.Status.Sort), strings.Compare(mb.UpdatedAt, ma.UpdatedAt))
	}
}

func buildViews(s *Snapshot) Views {
	v := Views{Mine: []string{}, Review: []string{}, People: []PersonView{}, Topics: []TopicView{}, Claimable: []string{}}
	people := map[string]*PersonView{}
	person := func(u string) *PersonView {
		if people[u] == nil {
			people[u] = &PersonView{User: u, MRs: []PersonMR{}, Events: []PersonEvent{}}
		}
		return people[u]
	}
	topics := map[string]*TopicView{}

	for ref, m := range s.MRs {
		open := m.MergedAt == ""
		if m.Topic != "" {
			t := topics[m.Topic]
			if t == nil {
				t = &TopicView{Name: m.Topic, Counts: map[string]int{}}
				topics[m.Topic] = t
			}
			t.Counts[m.Status.Key]++
			t.MRs = append(t.MRs, ref)
		}
		if !open {
			continue
		}
		if m.Author == s.Me {
			v.Mine = append(v.Mine, ref)
			seen := map[string]bool{}
			for _, r := range m.Reviewers {
				seen[r.Username] = true
				p := person(r.Username)
				p.MRs = append(p.MRs, PersonMR{ref, r.State, r.Approved})
			}
			for _, e := range m.History {
				// A reviewer event belongs to the people added or removed; an approval to its actor.
				involved := slices.Concat(e.Added, e.Removed)
				if e.Kind != "reviewer" {
					involved = []string{e.Actor}
				}
				for _, u := range involved {
					p := person(u)
					if !seen[u] && e.Kind == "reviewer" {
						seen[u] = true
						p.MRs = append(p.MRs, PersonMR{Ref: ref, State: "REMOVED"})
					}
					p.Events = append(p.Events, PersonEvent{e, ref})
				}
			}
		} else if slices.ContainsFunc(m.Reviewers, func(r Reviewer) bool { return r.Username == s.Me }) {
			v.Review = append(v.Review, ref)
		}
		if m.Author != s.Me && !m.Draft && slices.ContainsFunc(m.Groups, func(g Group) bool { return g.NeedsPickup }) {
			v.Claimable = append(v.Claimable, ref)
		}
	}

	order := byStatus(s)
	slices.SortFunc(v.Mine, order)
	slices.SortFunc(v.Review, order)
	slices.SortFunc(v.Claimable, func(a, b string) int { return strings.Compare(s.MRs[b].UpdatedAt, s.MRs[a].UpdatedAt) })
	for _, p := range people {
		if p.User == s.Me {
			continue
		}
		slices.SortFunc(p.MRs, func(a, b PersonMR) int { return order(a.Ref, b.Ref) })
		slices.SortFunc(p.Events, func(a, b PersonEvent) int { return strings.Compare(b.At, a.At) })
		v.People = append(v.People, *p)
	}
	slices.SortFunc(v.People, func(a, b PersonView) int {
		return cmp.Or(cmp.Compare(len(b.MRs), len(a.MRs)), strings.Compare(a.User, b.User))
	})
	for _, t := range topics {
		slices.SortFunc(t.MRs, order)
		v.Topics = append(v.Topics, *t)
	}
	slices.SortFunc(v.Topics, func(a, b TopicView) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return v
}
