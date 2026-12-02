package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// personCopyText lists the open MRs the "By person" view shows for one reviewer, as plain text
// grouped by status in the dashboard's action order (actionOrder). Only statuses that have MRs get a heading.
// MRs the person was removed from are left out: they no longer review them.
func personCopyText(s *Snapshot, user string) (string, error) {
	var p *PersonView
	for i := range s.Views.People {
		if s.Views.People[i].User == user {
			p = &s.Views.People[i]
		}
	}
	if p == nil {
		return "", fmt.Errorf("no person %q in By person (reviews no open MR of yours)", user)
	}
	var refs []string
	for _, x := range p.MRs { // already sorted in status order
		if x.State != "REMOVED" {
			refs = append(refs, x.Ref)
		}
	}
	return mrsCopyText(s, refs)
}

// mrsCopyText lists the given MRs as plain text: a heading per status, in the order of Status.Sort,
// then "- <url> - <title>" lines, newest first within a status. An unknown ref is an error.
func mrsCopyText(s *Snapshot, refs []string) (string, error) {
	var mrs []*MR
	var unknown []string
	for _, ref := range refs {
		m, err := resolve(s, ref)
		if err != nil {
			unknown = append(unknown, ref)
			continue
		}
		if !slices.Contains(mrs, m) {
			mrs = append(mrs, m)
		}
	}
	if len(unknown) > 0 {
		return "", fmt.Errorf("unknown MRs: %s", strings.Join(unknown, ", "))
	}
	slices.SortStableFunc(mrs, func(a, b *MR) int {
		return cmp.Or(cmp.Compare(a.Status.Sort, b.Status.Sort), strings.Compare(b.UpdatedAt, a.UpdatedAt))
	})
	var b strings.Builder
	last := ""
	for _, m := range mrs {
		if m.Status.Key != last {
			if last != "" {
				b.WriteString("\n")
			}
			last = m.Status.Key
			b.WriteString(m.Status.Label + "\n")
		}
		fmt.Fprintf(&b, "- %s - %s\n", m.URL, m.Title)
	}
	return b.String(), nil
}
