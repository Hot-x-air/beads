package issueops

import (
	"context"
	"fmt"
	"strings"

	"github.com/steveyegge/beads/internal/storage/dberrors"
	"github.com/steveyegge/beads/internal/storage/domain"
	"github.com/steveyegge/beads/internal/storage/sqlbuild"
	"github.com/steveyegge/beads/internal/types"
)

// CountDependencyEdgesInTx counts sourceID's edges in direction dir: one per
// distinct far end, the same entries the dependency listings return
// (anchorEdgesInTx). An edge stored in both `dependencies` and
// `wisp_dependencies` counts once, and a database with no `wisp_dependencies`
// (a dolt-ignored table a working-set reset can drop) counts the durable plane
// alone. A count above the listing makes `bd show` warn about edges "whose far
// end has no row" and publish an inflated dependent_count (bd-cif6y4).
//
// typeFilter narrows the counted rows only. The wisp leg's NOT IN subquery is
// unfiltered, so a far end the durable plane owns under another type is not
// counted again under the wisp row's type: the durable row is the edge.
func CountDependencyEdgesInTx(ctx context.Context, tx DBTX, sourceID string, dir domain.DepDirection, typeFilter []types.DependencyType) (int64, error) {
	typeClause, typeArgs := buildDepTypeClause(typeFilter)

	var total int64
	if dir == domain.DepDirectionOut || dir == domain.DepDirectionBoth {
		n, err := countOutgoingEdges(ctx, tx, typeClause, sourceID, typeArgs)
		if err != nil {
			return 0, err
		}
		total += n
	}
	if dir == domain.DepDirectionIn || dir == domain.DepDirectionBoth {
		n, err := countIncomingEdges(ctx, tx, typeClause, sourceID, typeArgs)
		if err != nil {
			return 0, err
		}
		total += n
	}
	return total, nil
}

// countOutgoingEdges counts sourceID's durable rows, plus its wisp rows whose
// target the durable plane does not already hold. The IS NOT NULL keeps NULL
// targets out of the NOT IN list, where a single NULL would make every
// comparison unknown.
func countOutgoingEdges(ctx context.Context, tx DBTX, typeClause, sourceID string, typeArgs []any) (int64, error) {
	durable, err := countDepWhere(ctx, tx, "dependencies", "issue_id = ?", typeClause, []any{sourceID}, typeArgs)
	if err != nil {
		return 0, err
	}
	wispWhere := fmt.Sprintf("issue_id = ? AND %[1]s NOT IN (SELECT %[1]s FROM dependencies WHERE issue_id = ? AND %[1]s IS NOT NULL)", DepTargetExpr)
	wisp, err := countDepWhere(ctx, tx, "wisp_dependencies", wispWhere, typeClause, []any{sourceID, sourceID}, typeArgs)
	if err != nil {
		if optionalBlockedTable("wisp_dependencies") && dberrors.IsMissingTable(err, "wisp_dependencies") {
			return durable, nil
		}
		return 0, err
	}
	return durable + wisp, nil
}

// countIncomingEdges is the same count for the edges that point at targetID,
// one per source. It reads them through sqlbuild.DepTargetRowsSQL, because a match on
// DepTargetExpr scans the whole table for every count.
func countIncomingEdges(ctx context.Context, tx DBTX, typeClause, targetID string, typeArgs []any) (int64, error) {
	args := sqlbuild.DepTargetRowsArgs(targetID, typeArgs...)
	var durable int64
	if err := tx.QueryRowContext(ctx, fmt.Sprintf("SELECT count(*) FROM (%s) edges", //nolint:gosec // fixed fragments
		sqlbuild.DepTargetRowsSQL("issue_id", "dependencies", typeClause)), args...).Scan(&durable); err != nil {
		return 0, fmt.Errorf("count dependents in dependencies: %w", err)
	}
	var wisp int64
	err := tx.QueryRowContext(ctx, fmt.Sprintf("SELECT count(*) FROM (%s) edges WHERE issue_id NOT IN (SELECT issue_id FROM (%s) durable)", //nolint:gosec // fixed fragments
		sqlbuild.DepTargetRowsSQL("issue_id", "wisp_dependencies", typeClause),
		sqlbuild.DepTargetRowsSQL("issue_id", "dependencies", "")),
		append(args, sqlbuild.DepTargetRowsArgs(targetID)...)...).Scan(&wisp)
	if err != nil {
		if optionalBlockedTable("wisp_dependencies") && dberrors.IsMissingTable(err, "wisp_dependencies") {
			return durable, nil
		}
		return 0, fmt.Errorf("count dependents in wisp_dependencies: %w", err)
	}
	return durable + wisp, nil
}

func countDepWhere(ctx context.Context, tx DBTX, table, whereExpr, typeClause string, whereArgs, typeArgs []any) (int64, error) {
	q := fmt.Sprintf("SELECT count(*) FROM %s WHERE %s", table, whereExpr) //nolint:gosec
	if typeClause != "" {
		q += " AND " + typeClause
	}
	args := append(append([]any{}, whereArgs...), typeArgs...)
	var n int64
	if err := tx.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("count %s: %w", table, err)
	}
	return n, nil
}

func buildDepTypeClause(filter []types.DependencyType) (string, []any) {
	if len(filter) == 0 {
		return "", nil
	}
	placeholders := make([]string, len(filter))
	args := make([]any, len(filter))
	for i, t := range filter {
		placeholders[i] = "?"
		args[i] = string(t)
	}
	return "type IN (" + strings.Join(placeholders, ",") + ")", args
}
