package main

import "sort"

// Change is one step on the Partitions page. Start and Size are in bytes.
type Change struct {
	Op     string // table, add, format, delete
	Table  string
	Num    int
	Start  int64
	Size   int64
	Format string
	Label  string
}

const mib = 1 << 20

type gap struct {
	Start int64 `json:"start"`
	Size  int64 `json:"size"`
}

// gaps: the free places, on whole megabytes, leaving room for the table at both ends.
func gaps(d Drive) []gap {
	p := append([]Part{}, d.Parts...)
	sort.Slice(p, func(i, j int) bool { return p[i].Start < p[j].Start })
	at, end := int64(mib), d.Size/mib*mib-mib
	var r []gap
	for _, x := range append(p, Part{Start: end}) {
		if x.Start/mib*mib-at >= 8*mib {
			r = append(r, gap{at, x.Start/mib*mib - at})
		}
		at = max(at, (x.Start+x.Size+mib-1)/mib*mib)
	}
	return r
}

// checkChange refuses what does not fit what is on the drive right now.
func checkChange(d Drive, c Change) error {
	if c.Op == "table" {
		if c.Table != "gpt" && c.Table != "dos" {
			return fail("usage", c.Table)
		}
		if c.Table == "dos" && d.Size >= 2<<40 {
			return fail("large", "")
		}
		return nil
	}
	if d.Whole || (d.Table != "gpt" && d.Table != "dos") {
		return fail("notable", "")
	}
	for _, p := range d.Parts {
		if d.Table == "dos" && p.Num > 4 { // partitions inside a partition: leave those to GParted
			return fail("logical", "")
		}
	}
	switch c.Op {
	case "add":
		if d.Table == "dos" && len(d.Parts) >= 4 {
			return fail("four", "")
		}
		for _, g := range gaps(d) {
			if c.Start == g.Start && c.Size >= 8*mib && c.Size <= g.Size && c.Size%mib == 0 {
				return nil
			}
		}
		return fail("changed", "")
	case "format", "delete":
		for _, p := range d.Parts {
			if p.Num == c.Num && p.Start == c.Start && p.Size == c.Size {
				return nil
			}
		}
		return fail("changed", "") // it is not the partition that was on the screen
	}
	return fail("usage", c.Op)
}
