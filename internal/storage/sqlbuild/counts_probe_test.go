package sqlbuild

import (
	"strings"
	"testing"
)

// TestCountsTablesProbeSQLNamesEveryJoinedTable pins that the probe of an empty
// page names every table SearchCountsSQL reads besides the main one.
func TestCountsTablesProbeSQLNamesEveryJoinedTable(t *testing.T) {
	for _, tables := range []FilterTables{IssuesFilterTables, WispsFilterTables} {
		for _, hyd := range []CountsHydration{{}, {SkipLabels: true}, {SkipCounts: true}, {Lite: true}} {
			for _, wispDeps := range []bool{false, true} {
				full, _ := SearchCountsSQL(tables, []string{"a"}, "", "", "", wispDeps, hyd)
				probe := CountsTablesProbeSQL(tables, wispDeps, hyd)
				for _, name := range []string{"leases", "labels", "wisp_labels", "comments", "wisp_comments", "dependencies", "wisp_dependencies"} {
					want := false
					for _, verb := range []string{"FROM ", "JOIN "} {
						for _, f := range strings.Split(full, verb)[1:] {
							if fields := strings.Fields(f); len(fields) > 0 && fields[0] == name {
								want = true
							}
						}
					}
					if got := strings.Contains(probe, "FROM "+name+")"); got != want {
						t.Errorf("%s hyd=%+v wispDeps=%v: probe names %s = %v, statement reads it = %v\n%s", tables.Main, hyd, wispDeps, name, got, want, probe)
					}
				}
			}
		}
	}
}
