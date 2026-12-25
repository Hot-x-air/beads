package dolt

import (
	"fmt"
	"slices"
	"testing"

	"github.com/steveyegge/beads/internal/storage/domain"
	"github.com/steveyegge/beads/internal/storage/issueops"
	"github.com/steveyegge/beads/internal/storage/sqlbuild"
	"github.com/steveyegge/beads/internal/types"
)

// TestDepTargetReadsMatchCoalesceAndUseTheIndexes pins the two reads that ask
// for the edges pointing at one id: the dependent count and the parent filter.
// Each must answer what the DepTargetExpr form answers, and must seek the target
// indexes. The DepTargetExpr form scans the whole table: at 24k edges
// the two took a fifth of a busy Gas City server.
func TestDepTargetReadsMatchCoalesceAndUseTheIndexes(t *testing.T) {
	store, cleanup := setupTestStore(t)
	defer cleanup()
	ctx, cancel := testContext(t)
	defer cancel()

	for _, id := range []string{"dt-p", "dt-c1", "dt-c2", "dt-p.1", "dt-p.2", "dt-pw", "dt-w1", "dt-w2", "dt-p.w3"} {
		iss := &types.Issue{ID: id, Title: id, Status: types.StatusOpen, Priority: 2, IssueType: types.TypeTask,
			Ephemeral: slices.Contains([]string{"dt-pw", "dt-w1", "dt-w2", "dt-p.w3"}, id)}
		if err := store.CreateIssue(ctx, iss, "tester"); err != nil {
			t.Fatalf("CreateIssue %s: %v", id, err)
		}
	}
	const external = "external:other:cap"
	for _, d := range []*types.Dependency{
		{IssueID: "dt-c1", DependsOnID: "dt-p", Type: types.DepParentChild},
		{IssueID: "dt-c2", DependsOnID: "dt-pw", Type: types.DepParentChild},
		{IssueID: "dt-p.2", DependsOnID: "dt-c1", Type: types.DepParentChild}, // dotted under dt-p, child of dt-c1
		{IssueID: "dt-c2", DependsOnID: "dt-p", Type: types.DepBlocks},
		{IssueID: "dt-c1", DependsOnID: external, Type: types.DepBlocks},
		{IssueID: "dt-w1", DependsOnID: "dt-p", Type: types.DepParentChild},
		{IssueID: "dt-w2", DependsOnID: "dt-pw", Type: types.DepParentChild},
		{IssueID: "dt-w2", DependsOnID: external, Type: types.DepBlocks},
	} {
		if err := store.AddDependency(ctx, d, "tester"); err != nil {
			t.Fatalf("AddDependency %s->%s: %v", d.IssueID, d.DependsOnID, err)
		}
	}

	// ids runs a one-column query and returns its values in order.
	ids := func(query string, args ...any) []string {
		t.Helper()
		rows, err := store.db.QueryContext(ctx, query, args...)
		if err != nil {
			t.Fatalf("query: %v\n%s", err, query)
		}
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				t.Fatalf("scan: %v", err)
			}
			out = append(out, id)
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("rows: %v", err)
		}
		return out
	}
	checkPlan := func(table, query string, args []any, unindexed string) {
		t.Helper()
		lits := make([]string, len(args))
		for i, a := range args {
			lits[i] = "'" + a.(string) + "'"
		}
		plan := explainPlan(t, ctx, store.db, literalizeParams(query, lits...))
		if !looksLikeDoltPlan(plan) {
			t.Skipf("EXPLAIN output not in a recognized Dolt plan format; plan=\n%s", plan)
		}
		for _, col := range []string{"depends_on_issue_id", "depends_on_wisp_id", "depends_on_external"} {
			if col != unindexed && !indexedAccessOn(plan, table, col) {
				t.Errorf("no IndexedTableAccess on %s.%s\nplan:\n%s", table, col, plan)
			}
		}
	}

	targets := []string{"dt-p", "dt-pw", "dt-c1", external, "dt-none"}
	for _, tables := range []sqlbuild.FilterTables{sqlbuild.IssuesFilterTables, sqlbuild.WispsFilterTables} {
		matched := 0
		for _, target := range targets {
			rowsSQL := fmt.Sprintf("SELECT issue_id FROM (%s) edges ORDER BY issue_id", sqlbuild.DepTargetRowsSQL("issue_id", tables.Dependencies, ""))
			got := ids(rowsSQL, sqlbuild.DepTargetRowsArgs(target)...)
			want := ids(fmt.Sprintf("SELECT issue_id FROM %s WHERE %s = ? ORDER BY issue_id", tables.Dependencies, sqlbuild.DepTargetExpr), target)
			if !slices.Equal(got, want) {
				t.Errorf("%s rows for %s = %v, want %v", tables.Dependencies, target, got, want)
			}

			clauses, args, err := sqlbuild.BuildIssueFilterClauses("", types.IssueFilter{ParentID: &target}, tables)
			if err != nil {
				t.Fatalf("BuildIssueFilterClauses: %v", err)
			}
			childSQL := fmt.Sprintf("SELECT id FROM %s WHERE %s ORDER BY id", tables.Main, clauses[0])
			got = ids(childSQL, args...)
			want = ids(fmt.Sprintf("SELECT id FROM %[1]s WHERE (id IN (SELECT issue_id FROM %[2]s WHERE type = 'parent-child' AND %[3]s = ?) OR (id LIKE CONCAT(?, '.%%') AND id NOT IN (SELECT issue_id FROM %[2]s WHERE type = 'parent-child'))) ORDER BY id",
				tables.Main, tables.Dependencies, sqlbuild.DepTargetExpr), target, target)
			if !slices.Equal(got, want) {
				t.Errorf("%s children of %s = %v, want %v", tables.Main, target, got, want)
			}
			matched += len(got)
			if target == "dt-p" {
				// wisp_dependencies indexes external targets only behind type, so
				// the untyped read scans it for that one branch.
				unindexed := ""
				if tables == sqlbuild.WispsFilterTables {
					unindexed = "depends_on_external"
				}
				checkPlan(tables.Dependencies, rowsSQL, sqlbuild.DepTargetRowsArgs(target), unindexed)
				checkPlan(tables.Dependencies, childSQL, args, "")
			}
		}
		if matched == 0 {
			t.Errorf("no %s matched any parent: the comparison proves nothing", tables.Main)
		}
	}

	tx, err := store.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, tc := range []struct {
		target string
		types  []types.DependencyType
		want   int64
	}{
		{"dt-p", nil, 3}, // dt-c1, dt-c2 and the wisp dt-w1
		{"dt-p", []types.DependencyType{types.DepParentChild}, 2},
		{"dt-p", []types.DependencyType{types.DepBlocks, types.DepRelated}, 1},
		{"dt-pw", nil, 2},
		{external, nil, 2},
		{"dt-none", nil, 0},
	} {
		got, err := issueops.CountDependencyEdgesInTx(ctx, tx, tc.target, domain.DepDirectionIn, tc.types)
		if err != nil {
			t.Fatalf("CountDependencyEdgesInTx(%s): %v", tc.target, err)
		}
		if got != tc.want {
			t.Errorf("dependents of %s (types %v) = %d, want %d", tc.target, tc.types, got, tc.want)
		}
	}
}
