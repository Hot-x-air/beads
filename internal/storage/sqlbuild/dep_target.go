package sqlbuild

import (
	"fmt"
	"strings"
)

// DepTargetRowsSQL selects cols from the rows of one dependency table whose
// target is a single id, and DepTargetRowsArgs binds it.
//
// It returns the rows of `WHERE DepTargetExpr = ?`, restated so an index can
// serve it. Nothing indexes the COALESCE expression, so matching on it reads
// the whole table for every id. Here each target column gets its own branch.
// The IS NULL guards keep the two forms equal for a row with two targets, which
// COALESCE files under the first one only (see reverseBlockersByIDs).
//
// Read it from a derived table, `FROM (...) edges`: Dolt plans a top-level
// UNION ALL without the indexes.
//
// where, when set, narrows every branch.
func DepTargetRowsSQL(cols, table, where string) string {
	if where != "" {
		where += " AND "
	}
	branches := make([]string, len(descendantWalkTargetCols))
	for i, col := range descendantWalkTargetCols {
		branches[i] = fmt.Sprintf("SELECT %s FROM %s WHERE %s%s = ?%s",
			cols, table, where, col, nullGuards("", descendantWalkTargetCols[:i]))
	}
	return strings.Join(branches, " UNION ALL ")
}

// DepTargetRowsArgs returns the bind arguments of DepTargetRowsSQL: per branch,
// those of its where clause and then the target id.
func DepTargetRowsArgs(targetID string, whereArgs ...any) []any {
	var args []any
	for range descendantWalkTargetCols {
		args = append(append(args, whereArgs...), targetID)
	}
	return args
}

// childOfClause matches the direct children of parentID: a parent-child edge to
// it, or a dotted id under it that has no parent-child edge at all.
//
// The UNION sits in a derived table, and the dotted ids are a member of it
// instead of an OR beside it, because Dolt otherwise scans the main table and
// tests every row.
func childOfClause(parentID string, tables FilterTables) (string, []any) {
	clause := fmt.Sprintf("id IN (SELECT id FROM (%s UNION ALL SELECT id FROM %s WHERE id LIKE CONCAT(?, '.%%') AND id NOT IN (SELECT issue_id FROM %s WHERE type = 'parent-child')) children)",
		DepTargetRowsSQL("issue_id AS id", tables.Dependencies, "type = 'parent-child'"), tables.Main, tables.Dependencies)
	return clause, append(DepTargetRowsArgs(parentID), parentID)
}
